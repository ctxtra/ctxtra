package tui

import (
	"context"
	"slices"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
)

// now is the fake clock of the tests.
var now = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

// fake is a Backend with sample data.
type fake struct {
	mu    sync.Mutex
	snap  Snapshot
	err   error
	reads int

	// contexts are the agent and profiles of each Context read.
	contexts [][]string
	// saved are the selections SetProfiles stored; saveErr fails it.
	saved   [][]string
	saveErr error
	src   sourcesFake
}

func newFake() *fake {
	return &fake{snap: Snapshot{
		Header: Header{
			Folder:   NewLine("~/dev/acme/api"),
			Repo:     NewLine("github.com/acme/api"),
			Profiles: []Line{NewLine("iam")},
			Version:  NewLine("v0.7.0"),
			Release:  NewLine("0.7.1"),
		},
		Agent:    NewLine("claude-code"),
		Taken:    now,
		Context:  sampleContext(),
		Profiles: sampleProfiles(),
	}}
}

func lines(ss ...string) []Line {
	out := make([]Line, len(ss))
	for i, s := range ss {
		out[i] = NewLine(s)
	}
	return out
}

// sampleContext is the previews' Context: a claude-code session with iam.
func sampleContext() ContextData {
	return ContextData{
		Agents:   lines("claude-code", "codex", "github-copilot"),
		Profiles: lines("billing", "iam", "oncall"),
		View: ContextView{
			Agent: NewLine("claude-code"), Profiles: lines("iam"),
			Entries: []ContextEntry{
				{Kind: Instruction, Name: NewLine("go/style.md"), Source: NewLine("team-ctx"), Binding: NewLine("go-repos"), Chars: 2100},
				{Kind: Instruction, Name: NewLine("review.md"), Source: NewLine("team-ctx"), Binding: NewLine("go-repos"), Chars: 1400},
				{Kind: Instruction, Name: NewLine("global/english.md"), Source: NewLine("dotfiles"), Binding: NewLine("everywhere"), Chars: 900},
				{Kind: Instruction, Name: NewLine("~/dev/acme/AGENTS.md"), Source: NewLine("local"), Binding: NewLine("acme"), Chars: 3200},
				{Kind: Skill, Name: NewLine("deploy"), Source: NewLine("team-ctx"), Binding: NewLine("go-repos"), Chars: 310},
				{Kind: Skill, Name: NewLine("review"), Source: NewLine("team-ctx"), Binding: NewLine("go-repos"), Chars: 280},
				{Kind: Skill, Name: NewLine("ctxtra"), Source: NewLine("ctxtra"), Binding: NewLine("system-skills"), Chars: 410},
				{Kind: Server, Name: NewLine("linear"), Source: NewLine("config"), Binding: NewLine("acme-linear")},
			},
			Total: 8600, Limit: 40000,
			NotHere: []NotHere{
				{Binding: NewLine("infra"), Why: lines("location: no repos entry matches github.com/acme/api"), Entries: lines("instructions: security-kit:infra.md")},
				{Binding: NewLine("oncall"), Why: lines("profiles: oncall is not active"), Entries: lines("instructions: ~/ctx/oncall.md", "mcp-servers: pagerduty")},
			},
		},
	}
}

// sampleProfiles is the previews' Profiles: iam stored and active.
func sampleProfiles() ProfilesData {
	return ProfilesData{
		Config: NewLine("~/.config/ctxtra/config.yaml"), File: NewLine("~/.local/state/ctxtra/profiles.json"),
		Profiles: []Profile{
			{Name: NewLine("billing"), Bindings: lines("billing-ctx"), Adds: NewLine("collections: billing:base")},
			{Name: NewLine("iam"), Bindings: lines("iam-work", "iam-repos"), Adds: NewLine("instructions: ~/ctx/iam/*.md · mcp-servers: jira_iam")},
			{Name: NewLine("oncall"), Bindings: lines("oncall"), Adds: NewLine("instructions: ~/ctx/oncall.md · mcp-servers: pagerduty")},
		},
		Stored: lines("iam"), Active: lines("iam"), From: FromStored,
	}
}

// Context is the sample view as agent with profiles: oncall adds its
// file, and no agent loses the skills of bindings with agents.
func (f *fake) Context(_ context.Context, agent string, profiles []string) (*ContextView, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.contexts = append(f.contexts, append([]string{agent}, profiles...))
	v := sampleContext().View
	v.Agent, v.Profiles = NewLine(agent), lines(profiles...)
	if slices.Contains(profiles, "oncall") {
		v.Entries = append(v.Entries, ContextEntry{Kind: Instruction, Name: NewLine("oncall.md"), Source: NewLine("local"), Binding: NewLine("oncall"), Chars: 700})
		v.NotHere = v.NotHere[:1]
		v.Total += 700
	}
	return &v, nil
}

func (f *fake) SetProfiles(_ context.Context, names []string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saveErr != nil {
		return f.saveErr
	}
	f.saved = append(f.saved, names)
	f.snap.Profiles.Stored = lines(names...)
	return nil
		Agent:   NewLine("claude-code"),
		Taken:   now,
		Sources: fakeSources(),
	}}
}

// bare is f without any screen's part: only the header.
func (f *fake) bare() *fake {
	f.snap = Snapshot{Header: f.snap.Header, Agent: f.snap.Agent, Taken: f.snap.Taken}
	return f
}

// notUsed is the fake of a machine where ctxtra isn't used yet.
func (f *fake) notUsed() *fake {
	f.snap.NotUsed = true
	f.snap.Header.Profiles, f.snap.Header.Release, f.snap.Agent = nil, Line{}, Line{}
	return f
}

func (f *fake) Snapshot(context.Context) (*Snapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	if f.err != nil {
		return nil, f.err
	}
	s := f.snap
	return &s, nil
}

func (f *fake) readCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reads
}

// testModel is the shell over f at w×h, after its first snapshot, as
// Bubble Tea would run it.
func testModel(f *fake, w, h int, noColor bool) *model {
	m := newModel(&app{backend: f, ctx: context.Background(), now: func() time.Time { return now }}, noColor)
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	s, err := f.Snapshot(context.Background())
	m.Update(snapshotMsg{s, err})
	return m
}

// press sends keys to m, as Bubble Tea would, and runs the commands that
// open and close dialogs.
func press(m *model, keys ...tea.KeyPressMsg) {
	for _, k := range keys {
		_, cmd := m.Update(k)
		run(m, cmd)
	}
}

// run runs cmd and gives m its message, unless it quits or waits.
func run(m *model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			run(m, c)
		}
	case tea.QuitMsg, nil:
	default:
		_, next := m.Update(msg)
		run(m, next)
	}
}

// Keys as Bubble Tea reports them.
var (
	kUp    = tea.KeyPressMsg{Code: tea.KeyUp}
	kDown  = tea.KeyPressMsg{Code: tea.KeyDown}
	kEnter = tea.KeyPressMsg{Code: tea.KeyEnter}
	kTab   = tea.KeyPressMsg{Code: tea.KeyTab}
	kEsc   = tea.KeyPressMsg{Code: tea.KeyEscape}
	kCtrlC = tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	kCtrlR = tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl}
	kHelp  = tea.KeyPressMsg{Code: '?', Text: "?"}
	kQ     = tea.KeyPressMsg{Code: 'q', Text: "q"}
	kJ     = tea.KeyPressMsg{Code: 'j', Text: "j"}
	kK     = tea.KeyPressMsg{Code: 'k', Text: "k"}
	kSpace = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	kA     = tea.KeyPressMsg{Code: 'a', Text: "a"}
	kP     = tea.KeyPressMsg{Code: 'p', Text: "p"}
	kC     = tea.KeyPressMsg{Code: 'c', Text: "c"}
)
