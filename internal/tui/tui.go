// Package tui is ctxtra's full-screen terminal app, which bare ctxtra opens
// in a terminal. It shows what a Backend gives it and imports nothing that
// reads config, git or agent files.
package tui

import (
	"context"
	"io"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Options are how the TUI runs.
type Options struct {
	// In and Out are the terminal, as the process got it: Bubble Tea writes
	// its own escape sequences there.
	In  io.Reader
	Out io.Writer
	// NoColor draws without colors, for NO_COLOR.
	NoColor bool
	// Width and Height are the size to draw at until the terminal reports
	// one; 0 waits for the terminal.
	Width, Height int
}

// Run runs the TUI until the user quits or ctx ends.
func Run(ctx context.Context, b Backend, o Options) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	m := newModel(&app{backend: b, ctx: ctx, now: time.Now}, o.NoColor)
	opts := []tea.ProgramOption{
		tea.WithContext(ctx), tea.WithInput(o.In), tea.WithOutput(o.Out), tea.WithFilter(ignoreInterrupt),
	}
	if o.Width > 0 && o.Height > 0 {
		opts = append(opts, tea.WithWindowSize(o.Width, o.Height))
	}
	p := tea.NewProgram(m, opts...)
	_, err := p.Run()
	return err
}

// ignoreInterrupt drops the interrupt that Bubble Tea makes of SIGINT. In
// the app ctrl+c is a key; SIGINT comes from ctrl+c in a program that runs
// in the terminal, such as a sign-in, which shares the app's process group.
// Bubble Tea ignores SIGINT only while that program runs, and its handler
// can see the signal after the program ended, which would end the app.
func ignoreInterrupt(_ tea.Model, msg tea.Msg) tea.Msg {
	if _, ok := msg.(tea.InterruptMsg); ok {
		return nil
	}
	return msg
}

// app is what screens share: the backend, the clock and the writes in
// flight.
type app struct {
	backend Backend
	ctx     context.Context
	now     func() time.Time
	// writes are the writes that run, by their number, with what each does:
	// quitting waits for them. Only the shell's Update changes them.
	writes    map[int]string
	lastWrite int
}

// writeDoneMsg is the result msg of the write id.
type writeDoneMsg struct {
	id  int
	msg tea.Msg
}

// write runs fn in the background as a write that quitting waits for; what
// says what it does, as "setting up cursor". Screens start every write that
// changes files through it, in Update.
func (a *app) write(what string, fn func() tea.Msg) tea.Cmd {
	if a.writes == nil {
		a.writes = map[int]string{}
	}
	a.lastWrite++
	id := a.lastWrite
	a.writes[id] = what
	return func() tea.Msg { return writeDoneMsg{id, fn()} }
}

// snapshotMsg is a snapshot that the backend read, or why it couldn't.
type snapshotMsg struct {
	snap *Snapshot
	err  error
}

// load reads a snapshot in the background.
func (a *app) load() tea.Cmd {
	return func() tea.Msg {
		s, err := a.backend.Snapshot(a.ctx)
		return snapshotMsg{s, err}
	}
}

// updatesMsg is new update check results, which the app reads into a new
// snapshot before it waits for the next ones.
type updatesMsg struct{ seen UpdatesSeen }

// checkUpdates starts the update checks that are due and waits for results
// newer than seen, while the app runs.
func (a *app) checkUpdates(seen UpdatesSeen) tea.Cmd {
	return func() tea.Msg {
		if seen, ok := a.backend.CheckUpdates(a.ctx, seen); ok {
			return updatesMsg{seen}
		}
		return nil
	}
}

// reloadMsg asks for a new snapshot: on ctrl+r and after each action.
type reloadMsg struct{}

// reload is the command that reads a new snapshot.
func reload() tea.Msg { return reloadMsg{} }
