package tui

import (
	"context"
	"image/color"
	"slices"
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
// in, and the hook runs that failed elsewhere.
type DoctorData struct {
	Issues []Issue
	// Failed are the latest hook runs in other folders that failed, the
	// latest first: one for each agent and folder, when it was the latest
	// run there.
	Failed []HookRun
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
	// Errors are every error of the run.
	Errors []Line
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

// problem is a row of Doctor: an issue of doctor's, or a failed hook run.
type problem struct {
	issue Issue
	// run is set for a failed hook run.
	run *HookRun
}

// problems are Doctor's rows: doctor's issues, errors first, but those that
// another screen counts with its own way to fix them; then the hook runs
// that failed in other folders.
func problems(s *Snapshot) []problem {
	var out []problem
	for _, is := range s.Doctor.Issues {
		if !handledElsewhere(s, is.Fix) {
			out = append(out, problem{issue: is})
		}
	}
	slices.SortStableFunc(out, func(a, b problem) int { return boolInt(b.issue.Error) - boolInt(a.issue.Error) })
	for i := range s.Doctor.Failed {
		r := &s.Doctor.Failed[i]
		out = append(out, problem{run: r, issue: Issue{Error: true, Message: NewLine("Hook run failed · " + r.Agent.String() + " in " + r.Folder.String())}})
	}
	return out
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// handledElsewhere reports whether another screen counts what f fixes as
// its own item: a dir source to trust, an accepted commit to download, an
// MCP server to approve or sign in to.
func handledElsewhere(s *Snapshot, f Fix) bool {
	switch f.Action {
	case FixTrust:
		return slices.ContainsFunc(s.Sources.Sources, func(r Source) bool { return r.Name == f.Name && r.canTrust() })
	case FixApprove:
		return slices.ContainsFunc(s.MCP.Servers, func(r MCPServer) bool { return r.Ref == f.Name && r.Approval.toApprove() })
	case FixSignIn:
		return slices.ContainsFunc(s.MCP.Servers, func(r MCPServer) bool { return r.Ref == f.Name && r.SignIn == SignInNeeded })
	case FixRun:
		// The download fix downloads every accepted commit.
		return f.Kind == "source-download" && slices.ContainsFunc(s.Sources.Sources, func(r Source) bool { return r.Missing })
	}
	return false
}

// newDoctor is Doctor: the problems, each with its fix on enter.
func newDoctor(a *app) Screen { return &doctor{app: a} }

func doctorAttention(s *Snapshot) []Item {
	var out []Item
	for _, pr := range problems(s) {
		out = append(out, Item{Screen: Doctor, Title: pr.issue.Message})
	}
	return out
}

// fixDoneMsg is the result of a fix that ran.
type fixDoneMsg struct {
	out Text
	err error
}

type doctor struct {
	app  *app
	rows []problem
	sel  int
	// running is set from the start of a fix until Doctor has a snapshot
	// read after the fix ended, at fixed: one runs at a time, each on the
	// state the last one left.
	running bool
	fixed   time.Time
	// label is the fix that runs or ran; out and err are its result.
	label string
	done  bool
	out   Text
	err   error
	// cut is set when the last view cut the selected problem or the fix's
	// result: e then shows all of it.
	cut bool
}

func (d *doctor) Load(snap *Snapshot) {
	if d.running && !d.fixed.IsZero() && !snap.Taken.Before(d.fixed) {
		d.running, d.fixed = false, time.Time{}
	}
	title := ""
	if pr := d.row(); pr != nil {
		title = pr.issue.Message.String()
	}
	d.rows = problems(snap)
	// The selection stays on its problem while the problem is there.
	d.sel = max(min(d.sel, len(d.rows)-1), 0)
	for i, pr := range d.rows {
		if pr.issue.Message.String() == title {
			d.sel = i
		}
	}
}

// row is the selected problem, nil for none.
func (d *doctor) row() *problem {
	if d.sel < 0 || d.sel >= len(d.rows) {
		return nil
	}
	return &d.rows[d.sel]
}

// fix is the fix that enter runs or opens on the selected problem, nil for
// none.
func (d *doctor) fix() *Fix {
	pr := d.row()
	if pr == nil || pr.issue.Fix.Action == FixNone || pr.issue.Fix.Action == FixRun && d.running {
		return nil
	}
	return &pr.issue.Fix
}

var keyDoctorAll = key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "the whole text"))

func (d *doctor) Keys() []key.Binding {
	var ks []key.Binding
	if len(d.rows) > 0 {
		ks = append(ks, keyMove)
		if f := d.fix(); f != nil {
			ks = append(ks, key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", f.Label.String())))
		}
	}
	if d.cut {
		ks = append(ks, keyDoctorAll)
	}
	return ks
}

func (d *doctor) Status(p theme.Palette) (string, string) {
	if d.running {
		return "", theme.Paint("fixing…", p.Dim, p.Bg, false)
	}
	return "", ""
}

func (d *doctor) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case fixDoneMsg:
		d.fixed, d.done, d.out, d.err = d.app.now(), true, msg.out, msg.err
		return reload, true
	case tea.KeyPressMsg:
		if key.Matches(msg, keyDoctorAll) && d.cut {
			return openDialog(&textDialog{title: "Doctor", lines: d.all()}), true
		}
		if len(d.rows) == 0 {
			return nil, false
		}
		switch {
		case key.Matches(msg, keyDown):
			d.sel = min(d.sel+1, len(d.rows)-1)
		case key.Matches(msg, keyUp):
			d.sel = max(d.sel-1, 0)
		case key.Matches(msg, keyOpen):
			if f := d.fix(); f != nil {
				return d.open(*f), true
			}
		default:
			return nil, false
		}
		return nil, true
	}
	return nil, false
}

// open runs the fix, or opens where its decision is made.
func (d *doctor) open(f Fix) tea.Cmd {
	switch f.Action {
	case FixRun:
		d.running, d.fixed, d.label, d.done, d.out, d.err = true, time.Time{}, f.Label.String(), false, Text{}, nil
		b, ctx := d.app.backend, d.app.ctx
		return d.app.write("fixing: "+f.Label.String(), func() tea.Msg {
			out, err := b.RunFix(ctx, f)
			return fixDoneMsg{out, err}
		})
	case FixApprove, FixSignIn:
		return goTo(MCP, f.Action, f.Name)
	}
	// Sources opens the dialog, whichever screen is current.
	return tea.Batch(goTo(Sources, f.Action, f.Name), func() tea.Msg { return openSourceMsg{f.Name, targetTrust} })
}

func (d *doctor) View(p theme.Palette, w, h int) []string {
	bg := p.Bg
	d.cut = false
	rows := func(text string, fg color.Color) []string {
		var out []string
		for _, l := range theme.Wrap(text, w-4) {
			out = append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Paint(l, fg, bg, false)))
		}
		return out
	}
	var out []string
	if len(d.rows) == 0 {
		out = append(out, theme.Row(w, bg, theme.Paint("  ✓ ", p.Ok, bg, true), theme.Paint("Everything looks good.", p.Text, bg, false)))
	} else {
		ew := 4
		for _, pr := range d.rows {
			ew = max(ew, theme.Width(d.end(pr))+2)
		}
		ew = min(ew, w/4)
		var cells [][]theme.Cell
		for _, pr := range d.rows {
			icon, c := "!", p.Warn
			if pr.issue.Error {
				icon, c = "✕", p.Err
			}
			ec := p.Detail
			if pr.run != nil {
				ec = p.Dim
			}
			cells = append(cells, []theme.Cell{{S: icon, C: c, Bold: true}, {S: pr.issue.Message.String()}, {S: d.end(pr), C: ec}})
		}
		table := p.Table(w, nil, []int{3, 0, ew}, cells, d.sel)
		// The list keeps its selected row in view when it doesn't fit.
		if n := max(h/2, 3); len(table) > n {
			first := min(max(d.sel+1-n, 0), len(table)-n)
			table = table[first : first+n]
		}
		out = append(out, table...)
	}

	// The selected problem in full, as a row cuts it, then the last fix's
	// output and its outcome. The outcome always shows; what doesn't fit
	// is cut, and e shows all of it.
	var detail, output, outcome []string
	for _, t := range d.detail() {
		detail = append(detail, rows(t.text, t.fg(p))...)
	}
	if d.label != "" {
		for _, t := range d.result() {
			if t.outcome {
				outcome = append(outcome, rows(t.text, t.fg(p))...)
			} else {
				output = append(output, rows(t.text, t.fg(p))...)
			}
		}
		d.cut = len(outcome) > 2
		outcome = cutLines(p, w, outcome, 2)
	}
	room := h - len(out)
	if len(detail) > 0 {
		room--
	}
	if d.label != "" {
		room -= 1 + len(outcome)
	}
	room = max(room, 0)
	if len(detail)+len(output) > room {
		d.cut = true
		n := min(len(detail), max(room/2, room-len(output)))
		detail, output = cutLines(p, w, detail, n), cutLines(p, w, output, room-n)
	}
	if len(detail) > 0 {
		out = append(append(out, theme.Space(w, bg)), detail...)
	}
	if d.label != "" {
		out = append(append(append(out, theme.Space(w, bg)), output...), outcome...)
	}
	return theme.Block(out, w, h, bg)
}

// cutLines is lines in at most n lines: when they don't fit, the last says
// that e shows all of them.
func cutLines(p theme.Palette, w int, lines []string, n int) []string {
	if len(lines) <= n {
		return lines
	}
	if n <= 0 {
		return nil
	}
	return append(lines[:n-1:n-1], theme.Row(w, p.Bg, theme.Space(2, p.Bg), theme.Paint("… e shows all of it", p.Dim, p.Bg, false)))
}

// doctorText is a paragraph of the selected problem or of a fix's result.
type doctorText struct {
	text string
	kind int
	// outcome is set on the line that says how a fix ended.
	outcome bool
}

// The kinds of doctorText, by color.
const (
	textMain = iota
	textSub
	textErr
	textOk
)

func (t doctorText) fg(p theme.Palette) color.Color {
	switch t.kind {
	case textSub:
		return p.Sub
	case textErr:
		return p.Err
	case textOk:
		return p.Ok
	}
	return p.Text
}

// detail is the selected problem in full.
func (d *doctor) detail() []doctorText {
	if len(d.rows) == 0 {
		return nil
	}
	pr := d.rows[d.sel]
	if pr.run != nil {
		out := []doctorText{
			{text: pr.run.Agent.String() + " " + pr.run.Event.String() + " in " + pr.run.Folder.String() + ", " + ago(max(d.app.now().Sub(pr.run.When), 0)) + " ago:", kind: textSub},
		}
		for _, e := range pr.run.Errors {
			out = append(out, doctorText{text: e.String()})
		}
		return out
	}
	out := []doctorText{{text: pr.issue.Message.String()}}
	if len(pr.issue.Agents) > 0 {
		out = append(out, doctorText{text: "agents: " + joinLines(pr.issue.Agents), kind: textSub})
	}
	for _, l := range pr.issue.Details {
		out = append(out, doctorText{text: l.String(), kind: textSub})
	}
	return out
}

// result is the last fix's output and how it ended, or that it runs.
func (d *doctor) result() []doctorText {
	if !d.done {
		return []doctorText{{text: "Fixing: " + d.label + "…", kind: textSub, outcome: true}}
	}
	var out []doctorText
	for _, l := range d.out.Lines() {
		out = append(out, doctorText{text: l, kind: textSub})
	}
	if d.err != nil {
		return append(out, doctorText{text: "✕ " + NewLine(d.err.Error()).String(), kind: textErr, outcome: true})
	}
	return append(out, doctorText{text: "✓ Done: " + d.label + ".", kind: textOk, outcome: true})
}

// all is the text that e shows: the selected problem and the last fix's
// result, in full.
func (d *doctor) all() []string {
	var out []string
	for _, t := range d.detail() {
		out = append(out, t.text)
	}
	if d.label != "" {
		if len(out) > 0 {
			out = append(out, "")
		}
		for _, t := range d.result() {
			out = append(out, t.text)
		}
	}
	return out
}

// end is what a row shows at its end: the fix of an issue, or the age of a
// failed run.
func (d *doctor) end(pr problem) string {
	if pr.run != nil {
		if pr.run.When.IsZero() {
			return ""
		}
		return ago(max(d.app.now().Sub(pr.run.When), time.Minute))
	}
	return strings.TrimSpace(pr.issue.Fix.Label.String())
}
