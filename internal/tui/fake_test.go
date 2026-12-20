package tui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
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
	mcp   mcpFake
	// fixes and setups are the fixes run and the agents set up, in order.
	fixes  []Fix
	setups []string
	// fixErr and setupErr are what RunFix and SetupAgent return; failSetup
	// fails the setup of the agents it names.
	fixErr, setupErr error
	// fixOut is what a failed RunFix printed.
	fixOut    Text
	failSetup map[string]error

	// contexts are the agent and profiles of each Context read.
	contexts [][]string
	// saved are the selections SetProfiles stored; saveErr fails it.
	saved   [][]string
	saveErr error
	src     sourcesFake
	bind    bindingsFake
	brw     browseFake

	// changes are the Settings changes made, as the CLI would run them;
	// changeErr fails the next one.
	changes   []string
	changeErr error
	// aboutCalls are About's actions run, in order: star, later, never,
	// feedback, website, github, update.
	aboutCalls []string
	// starRes and starErr are what Star returns.
	starRes     Starred
	starErr     error
	starChecks  int
	checkedStar bool
	// recordErr fails RecordStar, and then the snapshot has no star.
	recordErr error
	// updated and updateErr are what SelfUpdate returns.
	updated   Line
	updateErr error
	updating  chan struct{}
	fileText  Text
	fileErr   error
	fileReads []ContextEntry
	// updates are what CheckUpdates returns, in turn; after them it ends
	// the wait at once, as when the app quits. watched are the results it
	// was given to wait from.
	updates, watched []UpdatesSeen
}

func (f *fake) ContextFile(_ context.Context, e ContextEntry) (FilePreview, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fileReads = append(f.fileReads, e)
	return FilePreview{Text: f.fileText, Bytes: int64(len(strings.Join(f.fileText.Lines(), "\n")))}, f.fileErr
}

func (f *fake) CheckStar(context.Context) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.starChecks++
	return f.checkedStar, nil
}

func (f *fake) RecordStar(context.Context) error {
	f.aboutCall("record")
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.recordErr != nil {
		return f.recordErr
	}
	f.snap.About.Star = StarData{Starred: true}
	return nil
}

func newFake() *fake {
	f := &fake{snap: Snapshot{
		Header: Header{
			Folder:   NewLine("~/dev/acme/api"),
			Repo:     NewLine("github.com/acme/api"),
			Profiles: []Line{NewLine("iam")},
			Version:  NewLine("v0.7.0"),
			Release:  NewLine("0.7.1"),
		},
		Agent:    NewLine("claude-code"),
		Taken:    now,
		Doctor:   fakeDoctor(),
		Agents:   fakeAgents(),
		Context:  sampleContext(),
		Profiles: sampleProfiles(),
		Sources:  fakeSources(),
		Bindings: fakeBindings(),
		Settings: sampleSettings(),
		About:    fakeAbout(),
	}}
	f.brw.data = fakeBrowse()
	return f.withMCP()
}

// fakeDoctor is the previews' doctor report and failed hook runs.
func fakeDoctor() DoctorData {
	return DoctorData{
		Issues: []Issue{
			{Error: true, Message: NewLine("~/.config/ctxtra/config.yaml: line 9: source security-kit: the accepted commit 9f8e7d6 is not downloaded on this machine; it is left out"),
				Agents: []Line{NewLine("claude-code"), NewLine("codex")}, Fix: Fix{Action: FixRun, Kind: "source-download", Label: NewLine("download")}},
			{Error: true, Message: NewLine("codex: SessionStart has 3 of the 40 ctxtra hooks (~/.codex/hooks.json)"),
				Details: []Line{NewLine("~/.codex/hooks.json: SessionStart has 3 of the 40 ctxtra hooks")},
				Fix:     Fix{Action: FixRun, Kind: "setup", Name: "codex", Label: NewLine("set up codex")}},
			{Error: true, Message: NewLine("~/.config/ctxtra/config.yaml: binding x: MCP server obs:grafana: it isn't approved on this machine; it is left out"),
				Agents: []Line{NewLine("claude-code")}, Fix: Fix{Action: FixApprove, Kind: "mcp-approve", Name: "obs:grafana", Label: NewLine("approve")}},
			{Message: NewLine("skill ctxtra-follow: its files are missing; sessions don't get it"),
				Fix: Fix{Action: FixRun, Kind: "skill-install", Name: "ctxtra-follow", Label: NewLine("enable skill")}},
		},
		Failed: []HookRun{
			{When: now.Add(-time.Hour), Agent: NewLine("codex"), Event: NewLine("SessionStart"), Folder: NewLine("~/dev/acme/web"),
				Errors: []Line{NewLine("binding infra: security-kit:infra.md not found"), NewLine("binding infra: security-kit:ops.md not found")}},
		},
	}
}

// fakeAgents is the previews' Agents.
func fakeAgents() AgentsData {
	set := func(name, note string) Agent {
		return Agent{Name: NewLine(name), ID: name, State: AgentSetUp, MCP: NewLine("✓"), MCPOK: true, Note: NewLine(note)}
	}
	return AgentsData{
		Agents: []Agent{
			{Name: NewLine("cursor"), ID: "cursor", MCP: NewLine("—"), Note: NewLine("found since the last setup"), New: true},
			set("claude-code", ""),
			set("codex", "Codex asks to trust the hooks once, in /hooks"),
			{Name: NewLine("opencode"), ID: "opencode", State: AgentBroken, MCP: NewLine("✓"), MCPOK: true,
				Note: NewLine("~/.config/opencode/plugins/ctxtra.js is missing"), Repair: true},
			set("pi", ""),
		},
	}
}

func (f *fake) RunFix(_ context.Context, fx Fix) (Text, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fixes = append(f.fixes, fx)
	if f.fixErr != nil {
		return f.fixOut, f.fixErr
	}
	f.snap.Doctor.Issues = slices.DeleteFunc(slices.Clone(f.snap.Doctor.Issues), func(it Issue) bool { return it.Fix == fx })
	return NewText("ran " + fx.Label.String()), nil
}

func (f *fake) SetupAgent(_ context.Context, name string) (Text, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.setups = append(f.setups, name)
	if f.setupErr != nil {
		return Text{}, f.setupErr
	}
	if err := f.failSetup[name]; err != nil {
		return Text{}, err
	}
	f.snap.NoAgentSetUp = false
	as := slices.Clone(f.snap.Agents.Agents)
	for i := range as {
		if as[i].ID == name {
			as[i].State, as[i].New, as[i].Note = AgentSetUp, false, Line{}
			if name == "codex" {
				as[i].Note = NewLine("Codex asks to trust the hooks once, in /hooks")
			}
		}
	}
	f.snap.Agents.Agents = as
	return NewText("ctxtra is set up for " + name), nil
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
}

// sampleSettings is the previews' Settings: two settings set, two at their
// default, and both skills enabled.
func sampleSettings() SettingsData {
	return SettingsData{
		Settings: []Setting{
			{Key: "check-releases", Kind: SettingBool, Value: NewLine("true"), Default: NewLine("true")},
			{Key: "max-ctx-chars", Value: NewLine("40000"), Default: NewLine("0")},
			{Key: "session-message.max-instructions", Default: NewLine("30")},
			{Key: "session-message.max-skills", Default: NewLine("30")},
		},
		Skills: []OwnSkill{{Name: "ctxtra", Enabled: true, Installed: true}, {Name: "ctxtra-follow", Enabled: true, Installed: true}},
	}
}

// change records a Settings change and makes it in the snapshot.
func (f *fake) change(what string, apply func(d *SettingsData)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.changeErr; err != nil {
		f.changeErr = nil
		return err
	}
	f.changes = append(f.changes, what)
	// Snapshots handed out share the slices: change copies.
	d := &f.snap.Settings
	d.Settings, d.Skills = slices.Clone(d.Settings), slices.Clone(d.Skills)
	apply(d)
	return nil
}

func (f *fake) setting(key string, set func(s *Setting)) func(d *SettingsData) {
	return func(d *SettingsData) {
		for i := range d.Settings {
			if d.Settings[i].Key == key {
				set(&d.Settings[i])
			}
		}
	}
}

func (f *fake) skill(name string, set func(s *OwnSkill)) func(d *SettingsData) {
	return func(d *SettingsData) {
		for i := range d.Skills {
			if d.Skills[i].Name == name {
				set(&d.Skills[i])
			}
		}
	}
}

// SetSetting refuses a count that isn't a whole number of 0 or more, as
// config set does.
func (f *fake) SetSetting(_ context.Context, key, value string) error {
	if n, err := strconv.Atoi(value); key != "check-releases" && (err != nil || n < 0) {
		return fmt.Errorf("line 1: key %s: %s must be a whole number of 0 or more; key %s is left out", key, key, key)
	}
	return f.change("set "+key+" "+value, f.setting(key, func(s *Setting) { s.Value = NewLine(value) }))
}

func (f *fake) ResetSetting(_ context.Context, key string) error {
	return f.change("unset "+key, f.setting(key, func(s *Setting) { s.Value = Line{} }))
}

func (f *fake) InstallSkill(_ context.Context, name string) error {
	return f.change("install "+name, f.skill(name, func(s *OwnSkill) { s.Enabled, s.Installed = true, true }))
}

func (f *fake) RemoveSkill(_ context.Context, name string) error {
	return f.change("remove "+name, f.skill(name, func(s *OwnSkill) { s.Enabled = false }))
}

func (f *fake) ShowSkill(_ context.Context, name string) (Text, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "---\nname: %s\ndescription: A sample skill.\n---\n\n# %s\n", name, name)
	for i := 1; i <= 60; i++ {
		fmt.Fprintf(&b, "Line %d of the sample skill, long enough to wrap in a narrow dialog: \x1b[31mred\x1b[0m stays text.\n", i)
	}
	return NewText(b.String()), nil
}

// fakeAbout is the previews' version, release and star.
func fakeAbout() AboutData {
	return AboutData{
		Version: NewLine("v0.7.0"),
		Release: &NewRelease{
			Version: NewLine("v0.7.1"),
			Notes:   NewText("## What's changed\n- source update lists renamed files once\n- doctor names each dropped file's binding\n- fixes for Windows paths in import\n"),
			URL:     NewLine("https://github.com/ctxtra/ctxtra/releases/tag/v0.7.1"),
			Command: NewLine("brew upgrade atelpis/tap/ctxtra"),
		},
		Checked: now.Add(-2 * time.Hour),
	}
}

func (f *fake) aboutCall(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.aboutCalls = append(f.aboutCalls, name)
}

func (f *fake) callList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.aboutCalls...)
}

func (f *fake) Star(context.Context) (Starred, error) {
	f.aboutCall("star")
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.starErr == nil && f.starRes != StarOpened && f.recordErr == nil {
		f.snap.About.Star = StarData{Starred: true}
	}
	return f.starRes, f.starErr
}

func (f *fake) StarLater(context.Context) error {
	f.aboutCall("later")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snap.About.Star.Ask = false
	return nil
}

func (f *fake) StarNever(context.Context) error {
	f.aboutCall("never")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snap.About.Star.Ask = false
	return nil
}

func (f *fake) Feedback(context.Context) error {
	f.aboutCall("feedback")
	return nil
}

func (f *fake) OpenPage(_ context.Context, page Page) error {
	f.aboutCall([]string{"website", "github"}[page])
	return nil
}

// SelfUpdate waits for updating to close when it isn't nil, then returns
// updated and updateErr.
func (f *fake) SelfUpdate(context.Context) (Line, error) {
	f.aboutCall("update")
	if f.updating != nil {
		<-f.updating
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.updated, f.updateErr
}

// bare is f without any screen's part: only the header.
func (f *fake) bare() *fake {
	f.snap = Snapshot{Header: f.snap.Header, Agent: f.snap.Agent, Taken: f.snap.Taken}
	return f
}

// notUsed is the fake of a machine where ctxtra isn't used yet: three
// agents found and none set up, ctxtra's skills not enabled.
func (f *fake) notUsed() *fake {
	f.snap.NoAgentSetUp = true
	f.snap.Header.Profiles, f.snap.Header.Release, f.snap.Agent = nil, Line{}, Line{}
	f.snap.Agents.Agents = []Agent{
		{Name: NewLine("claude-code"), ID: "claude-code"},
		{Name: NewLine("codex"), ID: "codex"},
		{Name: NewLine("cursor"), ID: "cursor"},
	}
	f.snap.Settings.Skills = []OwnSkill{{Name: "ctxtra"}, {Name: "ctxtra-follow"}}
	f.snap.Start.Notes = map[string]Line{"codex": NewLine("trust the hook once in /hooks")}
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

func (f *fake) CheckUpdates(_ context.Context, seen UpdatesSeen) (UpdatesSeen, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.watched = append(f.watched, seen)
	if len(f.updates) == 0 {
		return seen, false
	}
	next := f.updates[0]
	f.updates = f.updates[1:]
	return next, true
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

// open goes from the menu to screen id and gives it the keyboard.
func open(m *model, id ScreenID) {
	for range 20 {
		if m.cur == id {
			break
		}
		press(m, kDown)
	}
	for range 20 {
		if m.cur == id {
			break
		}
		press(m, kUp)
	}
	press(m, kTab)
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
	case tea.QuitMsg, markTickMsg, nil:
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
