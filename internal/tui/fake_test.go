package tui

import (
	"context"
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
	// calls are the About actions run, in order: star, later, never,
	// feedback.
	calls []string
	// starRes and starErr are what Star returns.
	starRes Starred
	starErr error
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
		Agent: NewLine("claude-code"),
		Taken: now,
		About: fakeAbout(),
	}}
}

// fakeAbout is the previews' About.
func fakeAbout() AboutData {
	return AboutData{
		Version: NewLine("v0.7.0"),
		Install: NewLine("Homebrew"),
		Path:    NewLine("/opt/homebrew/bin/ctxtra"),
		Release: &NewRelease{
			Version: NewLine("v0.7.1"),
			Notes:   NewText("## What's changed\n- source update lists renamed files once\n- doctor names each dropped file's binding\n- fixes for Windows paths in import\n"),
			URL:     NewLine("https://github.com/ctxtra/ctxtra/releases/tag/v0.7.1"),
			Command: NewLine("brew upgrade atelpis/tap/ctxtra"),
		},
		Checked: now.Add(-2 * time.Hour),
	}
}

func (f *fake) call(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, name)
}

func (f *fake) callList() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.calls...)
}

func (f *fake) Star(context.Context) (Starred, error) {
	f.call("star")
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.starErr == nil && f.starRes != StarOpened {
		f.snap.About.Star = StarData{Starred: true}
	}
	return f.starRes, f.starErr
}

func (f *fake) StarLater(context.Context) error {
	f.call("later")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snap.About.Star.Ask = false
	return nil
}

func (f *fake) StarNever(context.Context) error {
	f.call("never")
	f.mu.Lock()
	defer f.mu.Unlock()
	f.snap.About.Star.Ask = false
	return nil
}

func (f *fake) Feedback(context.Context) error {
	f.call("feedback")
	return nil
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
)
