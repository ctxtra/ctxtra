package tui

import (
	"context"
	"image/color"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// DoctorBackend runs the fixes of doctor's issues.
type DoctorBackend interface {
	// RunFix runs a fix whose Action is FixRun, and returns what it says.
	// The backend runs only the kinds it allows, chosen by Kind.
	RunFix(ctx context.Context, f Fix) (Text, error)
}

// DoctorData is what ctxtra doctor reports for the folder ctxtra started
// in, and the hook runs that failed elsewhere: Home lists them as problems,
// and its details dialog shows the files.
type DoctorData struct {
	Issues []Issue
	// Failed are the latest hook runs in other folders that failed, the
	// latest first: one for each agent and folder, when it was the latest
	// run there.
	Failed []HookRun
	// Log is the hook log.
	Log Line
	// Folders are ctxtra's config, data, state and cache folders.
	Folders []Folder
	// Config is the config file; Missing when it doesn't exist.
	Config        Line
	ConfigMissing bool
}

// Issue is an error or notice that doctor reports.
type Issue struct {
	Error   bool
	Message Line
	// Agents are the agents whose sessions have it; none when it isn't
	// about some agents only.
	Agents []Line
	// Details are more lines, such as what is wrong with an agent's setup.
	Details []Line
	Fix     Fix
}

// FixAction is what the app does with a fix.
type FixAction int

const (
	// FixNone: the issue has no fix.
	FixNone FixAction = iota
	// FixRun: the app runs it, as it needs no decision.
	FixRun
	// FixTrust, FixApprove and FixSignIn are decisions: they open the trust
	// or approve dialog, or the sign-in, of Name.
	FixTrust
	FixApprove
	FixSignIn
)

// Fix is how to fix an issue.
type Fix struct {
	Action FixAction
	// Kind is the report's kind of fix, which the backend runs by.
	Kind string
	// Name is the agent, skill, source or server the fix is for, as the
	// backend takes it; not for display.
	Name string
	// Label is what enter does, in a few words: "download", "trust".
	Label Line
}

// HookRun is a hook run of the log that failed.
type HookRun struct {
	When                 time.Time
	Agent, Event, Folder Line
	Error                Line
}

// Folder is one of ctxtra's folders.
type Folder struct {
	Name string
	Path Line
}

// fixDoneMsg is the result of a fix that ran.
type fixDoneMsg struct {
	d   *issueDialog
	out Text
	err error
}

// goToMsg opens screen, with what action needs for name when the screen
// has it: the approve dialog or the sign-in. With FixNone it selects
// name's row, when the screen has rows.
type goToMsg struct {
	screen ScreenID
	action FixAction
	name   string
}

// goTo is the command that sends goToMsg.
func goTo(screen ScreenID, action FixAction, name string) tea.Cmd {
	return func() tea.Msg { return goToMsg{screen, action, name} }
}

// issueDialog is an issue's full text, and its fix that enter runs or
// opens.
type issueDialog struct {
	app    *app
	screen *home
	// loads is the screen's count of snapshots when the dialog opened.
	loads   int
	it      Issue
	running bool
	done    bool
	out     Text
	err     error
	// off is the first line shown, when the text is taller than the
	// dialog.
	off int
}

func (d *issueDialog) Title() string {
	if d.it.Error {
		return "Error"
	}
	return "Notice"
}

func (d *issueDialog) Width(w int) int { return min(w-12, 96) }

// enter is what enter does here, "" for nothing.
func (d *issueDialog) enter() string {
	switch {
	case d.running:
		return ""
	case d.done:
		return "Close"
	}
	f := d.it.Fix
	if f.Action == FixNone || f.Action == FixRun && (d.screen.running || d.stale()) {
		return ""
	}
	l := f.Label.String()
	if l == "" {
		return "Fix"
	}
	return strings.ToUpper(l[:1]) + l[1:]
}

func (d *issueDialog) Keys() []key.Binding {
	ks := []key.Binding{key.NewBinding(key.WithKeys("up", "down"), key.WithHelp("↑↓", "scroll"))}
	if e := d.enter(); e != "" {
		ks = append(ks, key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", strings.ToLower(e))))
	}
	return ks
}

func (d *issueDialog) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case fixDoneMsg:
		if msg.d != d {
			return nil, false
		}
		d.running, d.done, d.out, d.err = false, true, msg.out, msg.err
		return nil, true
	case tea.KeyPressMsg:
		switch {
		case key.Matches(msg, keyDown):
			d.off++
		case key.Matches(msg, keyUp):
			d.off = max(d.off-1, 0)
		case key.Matches(msg, keyOpen) && d.enter() != "":
			return d.open(), true
		default:
			return nil, false
		}
		return nil, true
	}
	return nil, false
}

// stale reports whether Home got a snapshot since the dialog opened, and
// it ran no fix.
func (d *issueDialog) stale() bool { return !d.running && !d.done && d.loads != d.screen.loads }

// open runs the fix, or opens where its decision is made.
func (d *issueDialog) open() tea.Cmd {
	f := d.it.Fix
	switch {
	case d.done:
		return closeDialog(d)
	case f.Action == FixRun:
		d.running, d.screen.running, d.screen.fixed = true, true, time.Time{}
		b, ctx := d.app.backend, d.app.ctx
		return d.app.write("fixing: "+f.Label.String(), func() tea.Msg {
			out, err := b.RunFix(ctx, f)
			return fixDoneMsg{d, out, err}
		})
	case f.Action == FixApprove || f.Action == FixSignIn:
		return tea.Batch(closeDialog(d), func() tea.Msg { return goToMsg{MCP, f.Action, f.Name} })
	}
	// Sources opens the dialog, whichever screen is current.
	return tea.Batch(closeDialog(d),
		func() tea.Msg { return goToMsg{Sources, f.Action, f.Name} },
		func() tea.Msg { return openSourceMsg{f.Name, targetTrust} })
}

func (d *issueDialog) View(p theme.Palette, w, h int) []string {
	bg := p.Panel
	var body []string
	text := func(s string, fg color.Color) {
		for _, l := range theme.Wrap(s, w) {
			body = append(body, theme.Row(w, bg, theme.Paint(l, fg, bg, false)))
		}
	}
	text(d.it.Message.String(), p.Text)
	if len(d.it.Agents) > 0 {
		body = append(body, theme.Space(w, bg))
		text("Agents: "+joinLines(d.it.Agents), p.Sub)
	}
	if len(d.it.Details) > 0 {
		body = append(body, theme.Space(w, bg))
		for _, l := range d.it.Details {
			text(l.String(), p.Sub)
		}
	}
	f := d.it.Fix
	if f.Action != FixNone {
		body = append(body, theme.Space(w, bg))
		body = append(body, theme.Row(w, bg, theme.Paint("Fix: ", p.Dim, bg, true), theme.Paint(f.Label.String(), p.Detail, bg, false)))
	}
	switch {
	case d.running:
		body = append(body, theme.Space(w, bg), theme.Row(w, bg, theme.Paint("Running: "+f.Label.String()+"…", p.Sub, bg, false)))
	case f.Action == FixRun && d.stale():
		body = append(body, theme.Space(w, bg), theme.Row(w, bg, theme.Paint("ctxtra's state was read again: open the problem again to run its fix.", p.Sub, bg, false)))
	case f.Action == FixRun && d.screen.running:
		body = append(body, theme.Space(w, bg), theme.Row(w, bg, theme.Paint("Another fix is running. Wait for it to end.", p.Sub, bg, false)))
	case d.done:
		body = append(body, theme.Space(w, bg))
		for _, l := range d.out.Lines() {
			text(l, p.Sub)
		}
		if d.err != nil {
			text(NewLine(d.err.Error()).String(), p.Err)
		} else {
			body = append(body, theme.Row(w, bg, theme.Paint("✓ Done. The app reads ctxtra's state again.", p.Ok, bg, false)))
		}
	}
	bs := []string{p.Button("esc", "Close", d.enter() == "", bg)}
	if e := d.enter(); e != "" && !d.done {
		bs = append(bs, p.Button("enter", e, true, bg))
	}
	foot := []string{theme.Space(w, bg), buttons(p, w, bs...)}
	room := max(h-len(foot), 1)
	d.off = min(d.off, max(len(body)-room, 0))
	if len(body) > room {
		body = body[d.off : d.off+room]
	}
	return append(body, foot...)
}
