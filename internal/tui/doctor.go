package tui

import (
	"context"
	"fmt"
	"image/color"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// DoctorBackend is what Doctor asks the backend for and does through it.
type DoctorBackend interface {
	// RunFix runs a fix whose Action is FixRun, and returns what it says.
	// The backend runs only the kinds it allows, chosen by Kind.
	RunFix(ctx context.Context, f Fix) (Text, error)
}

// DoctorData is Doctor's part of the snapshot: what ctxtra doctor reports
// for the folder ctxtra started in.
type DoctorData struct {
	Issues []Issue
	// Runs are the latest hook runs in any folder, the latest first.
	Runs []HookRun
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
	// FixReview, FixTrust, FixApprove and FixSignIn are decisions: they open
	// the review, trust or approve dialog, or the sign-in, of Name.
	FixReview
	FixTrust
	FixApprove
	FixSignIn
	// FixCommand: the user runs Command in a terminal.
	FixCommand
)

// Fix is how to fix an issue.
type Fix struct {
	Action FixAction
	// Kind is the report's kind of fix, which the backend runs by.
	Kind string
	// Name is the agent, skill, source or server the fix is for, as the
	// backend takes it; not for display.
	Name string
	// Command is the command line, for display.
	Command Line
}

// HookRun is a hook run of the log.
type HookRun struct {
	When                 time.Time
	Agent, Event, Folder Line
	// Result is what the session got, or its error when Failed.
	Result Line
	Failed bool
}

// Folder is one of ctxtra's folders.
type Folder struct {
	Name string
	Path Line
}

// errorCount is the number of errors in d.
func (d DoctorData) errorCount() int {
	n := 0
	for _, it := range d.Issues {
		if it.Error {
			n++
		}
	}
	return n
}

// newDoctor is Doctor: issues and their fixes, recent hook runs and ctxtra's folders.
func newDoctor(a *app) Screen { return &doctor{app: a} }

// doctorAttention is the one Home item for doctor's errors, with their
// count.
func doctorAttention(s *Snapshot) []Item {
	switch n := s.Doctor.errorCount(); n {
	case 0:
		return nil
	case 1:
		return []Item{{Doctor, NewLine("Doctor finds 1 error")}}
	default:
		return []Item{{Doctor, NewLine(fmt.Sprintf("Doctor finds %d errors", n))}}
	}
}

var keyDetails = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "details"))

type doctor struct {
	app  *app
	data DoctorData
	sel  int
	// running is set while a fix runs, also after its dialog closed: one
	// runs at a time.
	running bool
	// loads counts the snapshots Doctor got: a dialog opened before the
	// last one shows an issue that may be fixed already.
	loads int
}

func (d *doctor) Load(s *Snapshot) {
	d.loads++
	d.running = false
	d.data = s.Doctor
	d.sel = max(min(d.sel, len(d.data.Issues)-1), 0)
}

func (d *doctor) Keys() []key.Binding {
	if len(d.data.Issues) == 0 {
		return nil
	}
	return []key.Binding{keyMove, keyDetails}
}

func (d *doctor) Status(p theme.Palette) (string, string) {
	errs := d.data.errorCount()
	notes := len(d.data.Issues) - errs
	var parts []string
	if errs > 0 {
		parts = append(parts, plural(errs, "error", "errors"))
	}
	if notes > 0 {
		parts = append(parts, plural(notes, "notice", "notices"))
	}
	sub := "nothing wrong"
	if len(parts) > 0 {
		sub = strings.Join(parts, " · ")
	}
	return theme.Paint(sub, p.Sub, p.Bg, false), theme.Paint("checks every binding, for each agent you set up", p.Dim, p.Bg, false)
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func (d *doctor) Update(msg tea.Msg) (tea.Cmd, bool) {
	if _, ok := msg.(fixDoneMsg); ok {
		// Doctor reads the state again, whether the dialog is still open
		// or not. The next fix waits for that state.
		return reload, false
	}
	k, ok := msg.(tea.KeyPressMsg)
	if !ok || len(d.data.Issues) == 0 {
		return nil, false
	}
	switch {
	case key.Matches(k, keyDown):
		d.sel = min(d.sel+1, len(d.data.Issues)-1)
	case key.Matches(k, keyUp):
		d.sel = max(d.sel-1, 0)
	case key.Matches(k, keyOpen):
		return openDialog(&issueDialog{app: d.app, screen: d, loads: d.loads, it: d.data.Issues[d.sel]}), true
	default:
		return nil, false
	}
	return nil, true
}

// The parts of Doctor below the issues, in lines.
const (
	runsMax     = 6
	foldersPart = 5
)

func (d *doctor) View(p theme.Palette, w, h int) []string {
	bg := p.Bg
	var out []string
	runs := min(len(d.data.Runs), runsMax)
	if len(d.data.Runs) == 0 {
		runs = 1
	}
	if len(d.data.Issues) == 0 {
		out = append(out, theme.Row(w, bg, theme.Paint("  ✓ ", p.Ok, bg, true), theme.Paint("Doctor finds nothing wrong here.", p.Sub, bg, false)))
	} else {
		// The issues get the room that the runs and folders leave, at least
		// three rows; then the runs lose rows.
		rows := max(h-2-4-runs-foldersPart, 3)
		rows = min(rows, len(d.data.Issues))
		runs = max(min(runs, h-2-rows-4-foldersPart), 1)
		first := max(min(d.sel-rows/2, len(d.data.Issues)-rows), 0)
		var cells [][]theme.Cell
		for _, it := range d.data.Issues[first : first+rows] {
			icon, c := "!", p.Warn
			if it.Error {
				icon, c = "✕", p.Err
			}
			fc := p.Accent
			if it.Fix.Action == FixCommand {
				fc = p.Dim
			}
			cells = append(cells, []theme.Cell{{S: icon, C: c, Bold: true}, {S: it.Message.String()}, {S: joinLines(it.Agents), C: p.Sub}, {S: it.Fix.Command.String(), C: fc}})
		}
		agents := 18
		if w < 80 {
			agents = 14
		}
		out = p.Table(w, []string{"", "ISSUE", "AGENTS", "FIX"}, []int{3, 0, agents, w * 3 / 10}, cells, d.sel-first)
	}

	out = append(out, theme.Space(w, bg), theme.Row(w, bg, theme.Space(2, bg), theme.Paint("RECENT HOOK RUNS", p.Dim, bg, true), theme.Paint("  "+d.data.Log.String(), p.Dim, bg, false)))
	if len(d.data.Runs) == 0 {
		out = append(out, theme.Row(w, bg, theme.Paint("  No hook runs yet.", p.Dim, bg, false)))
	} else {
		var cells [][]theme.Cell
		for _, r := range d.data.Runs[:runs] {
			c := p.Ok
			if r.Failed {
				c = p.Err
			}
			cells = append(cells, []theme.Cell{{S: ago(max(d.app.now().Sub(r.When), 0)), C: p.Dim}, {S: r.Agent.String()}, {S: r.Event.String(), C: p.Sub}, {S: r.Folder.String(), C: p.Sub}, {S: r.Result.String(), C: c}})
		}
		out = append(out, p.Table(w, []string{"WHEN", "AGENT", "EVENT", "FOLDER", "RESULT"}, []int{7, 14, 15, w / 4, 0}, cells, -1)...)
	}

	out = append(out, theme.Space(w, bg), theme.Row(w, bg, theme.Space(2, bg), theme.Paint("FOLDERS", p.Dim, bg, true)))
	half := (w - 2) / 2
	folder := func(f Folder) string {
		return theme.Fit(theme.Paint(f.Name, p.Dim, bg, false), 8, bg) + theme.Fit(theme.Paint(f.Path.String(), p.Sub, bg, false), half-8, bg)
	}
	for i := 0; i < len(d.data.Folders); i += 2 {
		l := folder(d.data.Folders[i])
		if i+1 < len(d.data.Folders) {
			l += folder(d.data.Folders[i+1])
		}
		out = append(out, theme.Row(w, bg, theme.Space(2, bg), l))
	}
	cfg := theme.Paint(d.data.Config.String(), p.Sub, bg, false)
	if d.data.ConfigMissing {
		cfg += theme.Paint("  not found: nothing is added", p.Warn, bg, false)
	}
	out = append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Fit(theme.Paint("file", p.Dim, bg, false), 8, bg), cfg))
	return theme.Block(out, w, h, bg)
}

func joinLines(ls []Line) string {
	s := make([]string, len(ls))
	for i, l := range ls {
		s[i] = l.String()
	}
	return strings.Join(s, ", ")
}

// fixDoneMsg is the result of a fix that ran.
type fixDoneMsg struct {
	d   *issueDialog
	out Text
	err error
}

// goToMsg opens screen, with what action needs for name when the screen
// has it: the review, trust or approve dialog, or the sign-in.
type goToMsg struct {
	screen ScreenID
	action FixAction
	name   string
}

// issueDialog is an issue's full text and its fix, which enter runs or
// opens.
type issueDialog struct {
	app    *app
	screen *doctor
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
	switch d.it.Fix.Action {
	case FixRun:
		if d.screen.running || d.stale() {
			return ""
		}
		return "Run the fix"
	case FixReview:
		return "Review it"
	case FixTrust:
		return "Trust it"
	case FixApprove:
		return "Approve it"
	case FixSignIn:
		return "Sign in"
	}
	return ""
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

// stale reports whether Doctor got a snapshot since the dialog opened, and
// it ran no fix.
func (d *issueDialog) stale() bool { return !d.running && !d.done && d.loads != d.screen.loads }

// open runs the fix, or opens where its decision is made.
func (d *issueDialog) open() tea.Cmd {
	f := d.it.Fix
	switch {
	case d.done:
		return closeDialog(d)
	case f.Action == FixRun:
		d.running, d.screen.running = true, true
		b, ctx := d.app.backend, d.app.ctx
		return d.app.write("running "+f.Command.String(), func() tea.Msg {
			out, err := b.RunFix(ctx, f)
			return fixDoneMsg{d, out, err}
		})
	}
	screen := Sources
	if f.Action == FixApprove || f.Action == FixSignIn {
		screen = MCP
	}
	return tea.Batch(closeDialog(d), func() tea.Msg { return goToMsg{screen, f.Action, f.Name} })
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
		label := "Fix: "
		if f.Action == FixCommand {
			label = "Run in a terminal: "
		}
		body = append(body, theme.Row(w, bg, theme.Paint(label, p.Dim, bg, true), theme.Paint(f.Command.String(), p.Accent, bg, false)))
	}
	switch {
	case d.running:
		body = append(body, theme.Space(w, bg), theme.Row(w, bg, theme.Paint("Running "+f.Command.String()+"…", p.Sub, bg, false)))
	case f.Action == FixRun && d.stale():
		body = append(body, theme.Space(w, bg), theme.Row(w, bg, theme.Paint("Doctor read ctxtra's state again: open the issue again to run its fix.", p.Sub, bg, false)))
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
			body = append(body, theme.Row(w, bg, theme.Paint("✓ Done. Doctor reads ctxtra's state again.", p.Ok, bg, false)))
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
