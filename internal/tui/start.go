package tui

import (
	"fmt"
	"image/color"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// StartBackend is what Get started asks the backend for and does through
// it: it sets up agents and enables skills as Settings does.
type StartBackend interface{}

// StartData is Get started's part of the snapshot.
type StartData struct {
	// Notes say what the user does in an agent after its setup, by the
	// agent's ID, such as trusting Codex's hook once.
	Notes map[string]Line
}

// startSkillsAbout says in a few words what each of ctxtra's skills does.
var startSkillsAbout = map[string]string{
	"ctxtra":        "manage ctxtra from your agents",
	"ctxtra-follow": "get your instructions when work moves to another folder",
}

// newStart is Get started: the agents to set up and ctxtra's skills to
// enable, in one screen with one button.
func newStart(a *app) Screen { return &start{app: a} }

// startAttention is what needs the user on Get started: nothing, as it is
// first in the menu while it shows.
func startAttention(*Snapshot) []Item { return nil }

var (
	keyStartCheck = key.NewBinding(key.WithKeys("space"), key.WithHelp("space", "check"))
	keyStartRun   = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "set up"))
	keyStartDone  = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "Sources"))
	keyStartMore  = key.NewBinding(key.WithKeys("up", "down"), key.WithHelp("↑↓", "more"))
)

// startRow is an agent to set up or a skill to enable.
type startRow struct {
	skill bool
	id    string
	name  Line
	note  string
	on    bool
	// ran is set once its setup ended, with err its error.
	ran bool
	err error
}

// start is Get started. Until enter it follows the snapshot; from then on
// it keeps its rows, to show what each did.
type start struct {
	app  *app
	rows []startRow
	sel  int
	// notSetUp is set while the snapshot has no agent set up; found while it
	// has agents found on this machine.
	notSetUp, found bool
	// cur is the row being set up while running is set; done is set once
	// every checked row ran.
	running bool
	cur     int
	done    bool
	// top is the first line shown once done, and maxTop the last top that
	// the screen's height allows, from the last View.
	top, maxTop int
}

// startStepMsg is the end of row i's setup.
type startStepMsg struct {
	i   int
	err error
}

func (s *start) Load(snap *Snapshot) {
	s.notSetUp = snap.NoAgentSetUp
	if s.running || s.done {
		return
	}
	s.found = len(snap.Agents.Agents) > 0
	was := map[string]bool{}
	for _, r := range s.rows {
		was[rowKey(r)] = r.on
	}
	var rows []startRow
	for _, a := range snap.Agents.Agents {
		// An agent whose setup record can't be read is offered too: setup
		// writes the record again.
		if a.State == AgentNotSetUp || a.State == AgentUnknown {
			rows = append(rows, startRow{id: a.ID, name: a.Name, note: snap.Start.Notes[a.ID].String(), on: true})
		}
	}
	for _, sk := range snap.Settings.Skills {
		if !sk.Enabled || !sk.Installed {
			rows = append(rows, startRow{skill: true, id: sk.Name, name: NewLine(sk.Name), note: startSkillsAbout[sk.Name], on: true})
		}
	}
	for i := range rows {
		if on, ok := was[rowKey(rows[i])]; ok {
			rows[i].on = on
		}
	}
	s.rows = rows
	s.sel = max(min(s.sel, len(rows)-1), 0)
}

func rowKey(r startRow) string { return fmt.Sprint(r.skill, r.id) }

// checked counts the checked agents and skills.
func (s *start) checked() (agents, skills int) {
	for _, r := range s.rows {
		switch {
		case !r.on:
		case r.skill:
			skills++
		default:
			agents++
		}
	}
	return agents, skills
}

// label is the button's label: what enter does.
func (s *start) label() string {
	plural := func(n int, one string) string {
		if n == 1 {
			return "1 " + one
		}
		return fmt.Sprintf("%d %ss", n, one)
	}
	switch a, k := s.checked(); {
	case s.running:
		return "Setting up…"
	case len(s.rows) == 0:
		return "Nothing to set up"
	case a > 0 && k > 0:
		return "Set up " + plural(a, "agent") + " and " + plural(k, "skill")
	case a > 0:
		return "Set up " + plural(a, "agent")
	case k > 0:
		return "Enable " + plural(k, "skill")
	}
	return "Nothing checked"
}

func (s *start) Keys() []key.Binding {
	switch {
	case s.done && s.maxTop > 0:
		return []key.Binding{keyStartMore, keyStartDone}
	case s.done:
		return []key.Binding{keyStartDone}
	case s.running || len(s.rows) == 0:
		return nil
	}
	return []key.Binding{keyMove, keyStartCheck, keyStartRun}
}

func (s *start) Status(p theme.Palette) (string, string) {
	if !s.notSetUp {
		return "", ""
	}
	return "", theme.Paint("ctxtra isn't set up yet", p.Dim, p.Bg, false)
}

// next starts the setup of the first checked row from i on, or ends the
// run.
func (s *start) next(i int) tea.Cmd {
	for ; i < len(s.rows); i++ {
		if !s.rows[i].on {
			continue
		}
		s.cur = i
		r := s.rows[i]
		b, ctx := s.app.backend, s.app.ctx
		if r.skill {
			return s.app.write("enabling "+r.id, func() tea.Msg { return startStepMsg{i, b.InstallSkill(ctx, r.id)} })
		}
		return s.app.write("setting up "+r.name.String(), func() tea.Msg {
			_, err := b.SetupAgent(ctx, r.id)
			return startStepMsg{i, err}
		})
	}
	s.running, s.done = false, true
	return reload
}

func (s *start) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case startStepMsg:
		if !s.running || msg.i != s.cur {
			return nil, false
		}
		s.rows[msg.i].ran, s.rows[msg.i].err = true, msg.err
		return s.next(msg.i + 1), true
	case tea.KeyPressMsg:
		switch {
		case s.running:
			// Keys wait for the setup; the shell's keys still work.
			return nil, !key.Matches(msg, keyBack, keySwitch, keyQuit, keyHelp, keyReload)
		case s.done:
			switch {
			case key.Matches(msg, keyStartDone):
				return goTo(Sources, FixNone, ""), true
			case key.Matches(msg, keyUp):
				s.top = max(min(s.top, s.maxTop)-1, 0)
			case key.Matches(msg, keyDown):
				s.top = min(s.top+1, s.maxTop)
			}
			return nil, key.Matches(msg, keyUp, keyDown, keyStartCheck)
		case len(s.rows) == 0:
			return nil, key.Matches(msg, keyStartRun)
		case key.Matches(msg, keyDown):
			s.sel = min(s.sel+1, len(s.rows)-1)
		case key.Matches(msg, keyUp):
			s.sel = max(s.sel-1, 0)
		case key.Matches(msg, keyStartCheck):
			s.rows[s.sel].on = !s.rows[s.sel].on
		case key.Matches(msg, keyStartRun):
			if a, k := s.checked(); a+k == 0 {
				return nil, true
			}
			s.running = true
			return s.next(0), true
		default:
			return nil, false
		}
		return nil, true
	}
	return nil, false
}

func (s *start) View(p theme.Palette, w, h int) []string {
	bg := p.Bg
	head := func(t string) string { return theme.Row(w, bg, theme.Space(1, bg), theme.Paint(t, p.Text, bg, true)) }
	about := []string{"ctxtra adds a session-start hook to each.", "Nothing is written into your repositories."}
	aboutW := 0
	for _, a := range about {
		aboutW = max(aboutW, theme.Width(a))
	}
	// The explanation sits at the right of the heading and the first agent
	// when they fit beside it, else under the heading. Rows are then
	// marked up to it.
	leftW := w - aboutW - 2
	first := slices.IndexFunc(s.rows, func(r startRow) bool { return !r.skill })
	right := false
	if first >= 0 {
		head, tail := s.parts(p, first, false)
		width := theme.Width(head)
		for _, t := range tail {
			width += theme.Width(t.s)
		}
		right = width <= leftW
	}
	if !right {
		leftW = w
	}
	// selAt is the selected row's line in agents or skills.
	var agents, skills []string
	selAt := 0
	for i, r := range s.rows {
		ls := s.row(p, w, leftW, i)
		if r.skill {
			if i == s.sel {
				selAt = len(skills)
			}
			skills = append(skills, ls...)
		} else {
			if i == s.sel {
				selAt = len(agents)
			}
			agents = append(agents, ls...)
		}
	}
	out := []string{head("Agents")}
	if right {
		out[0] = theme.Split(theme.Row(leftW, bg, theme.Space(1, bg), theme.Paint("Agents", p.Text, bg, true)), theme.Paint(about[0], p.Sub, bg, false), w, bg)
		agents[0] = theme.Split(ansi.Truncate(agents[0], leftW, ""), theme.Paint(about[1], p.Sub, bg, false), w, bg)
	} else {
		for _, a := range about {
			out = append(out, theme.Row(w, bg, theme.Space(3, bg), theme.Paint(a, p.Sub, bg, false)))
		}
		if len(agents) == 0 {
			none := "ctxtra finds no agents on this machine."
			if s.found {
				none = "Every agent found here is set up."
			}
			agents = []string{theme.Row(w, bg, theme.Space(3, bg), theme.Paint(none, p.Dim, bg, false))}
		}
	}
	if len(s.rows) > 0 && !s.rows[s.sel].skill {
		selAt += len(out)
	}
	out = append(out, agents...)
	if len(skills) > 0 {
		out = append(out, theme.Space(w, bg), head("ctxtra's skills"))
		if len(s.rows) > 0 && s.rows[s.sel].skill {
			selAt += len(out)
		}
		out = append(out, skills...)
	}
	a, k := s.checked()
	active := !s.running && !s.done && a+k > 0
	button := startButton(p, s.label(), active)
	var bottom []string
	if s.done {
		msg := "Done. Change agents and skills in Settings."
		for _, r := range s.rows {
			if r.err != nil {
				msg = "Some steps failed. Try again in Settings."
				break
			}
		}
		bottom = append(bottom, theme.Space(w, bg),
			theme.Row(w, bg, theme.Space(3, bg), theme.Paint(msg, p.Sub, bg, false)),
			theme.Row(w, bg, theme.Space(3, bg), theme.Paint("enter", p.Detail, bg, true), theme.Paint(" opens Sources", p.Sub, bg, false)))
	}
	// The button and what follows it always show: the rows above them
	// scroll, with the selection, or with ↑↓ once done.
	avail := max(h-len(bottom)-2, 1)
	s.maxTop = max(len(out)-avail, 0)
	top := 0
	switch {
	case s.maxTop == 0:
	case s.done:
		top = min(s.top, s.maxTop)
	default:
		top = min(max(selAt-avail+2, 0), s.maxTop)
	}
	if s.maxTop > 0 {
		button += theme.Space(3, bg) + theme.Paint("↑↓ more", p.Dim, bg, false)
		out = out[top:min(top+avail, len(out))]
	}
	out = append(out, theme.Space(w, bg), theme.Row(w, bg, theme.Space(3, bg), button))
	return theme.Block(append(out, bottom...), w, h, bg)
}

// nameW is the width of the names' column.
const nameW = 17

// startPart is a piece of a row's text after the name, in its color.
type startPart struct {
	s string
	c color.Color
}

// row draws row i, w cells wide, marked up to leftW when selected. Text
// that doesn't fit after the name wraps under it.
func (s *start) row(p theme.Palette, w, leftW, i int) []string {
	sel := i == s.sel && !s.running && !s.done
	bg := p.Bg
	if sel {
		bg = p.Sel
	}
	head, tail := s.parts(p, i, sel)
	text := ""
	for _, t := range tail {
		text += t.s
	}
	indent := theme.Width(head)
	if indent+theme.Width(text) > w && len(tail) > 0 {
		ws := theme.Wrap(text, max(w-indent, 10))
		out := []string{theme.Row(w, bg, head, theme.Paint(ws[0], tail[0].c, bg, false))}
		for _, l := range ws[1:] {
			out = append(out, theme.Row(w, bg, theme.Space(indent, bg), theme.Paint(l, tail[0].c, bg, false)))
		}
		return s.mark(p, out, sel)
	}
	line := head
	for _, t := range tail {
		line += theme.Paint(t.s, t.c, bg, false)
	}
	return s.mark(p, []string{theme.Row(w, p.Bg, theme.Fit(line, max(leftW, theme.Width(line)), bg))}, sel)
}

// mark is the selected row in reverse video without colors.
func (s *start) mark(p theme.Palette, ls []string, sel bool) []string {
	if p.Plain && sel {
		// The row's first cell is the margin.
		for i, l := range ls {
			t := strings.TrimRight(ansi.Strip(l), " ")
			ls[i] = " " + theme.Reverse(t[1:]) + theme.Space(theme.Width(l)-theme.Width(t), nil)
		}
	}
	return ls
}

// parts are row i's checkbox and name, drawn, and its note or what its
// setup did.
func (s *start) parts(p theme.Palette, i int, sel bool) (string, []startPart) {
	r := s.rows[i]
	bg := p.Bg
	if sel {
		bg = p.Sel
	}
	box, bc := "[ ]", p.Dim
	if r.on {
		box, bc = "[x]", p.Accent
	}
	if s.running || s.done {
		bc = p.Dim
	}
	bar := theme.Space(1, bg)
	if sel && (!p.CursorHidden || p.Plain) {
		bar = theme.Paint("▌", p.Accent, bg, true)
	}
	head := theme.Space(1, p.Bg) + bar + theme.Space(1, bg) + theme.Paint(box, bc, bg, true) + theme.Space(1, bg) +
		theme.Fit(theme.Paint(r.name.String(), p.Text, bg, sel), nameW, bg)
	did, doing := "✓ set up", "setting up…"
	if r.skill {
		did, doing = "✓ enabled", "enabling…"
	}
	switch {
	case s.running && i == s.cur:
		return head, []startPart{{doing, p.Sub}}
	case r.ran && r.err != nil:
		return head, []startPart{{"✕ " + NewLine(r.err.Error()).String(), p.Err}}
	case r.ran && !r.skill && r.note != "":
		return head, []startPart{{did, p.Ok}, {" · " + r.note, p.Dim}}
	case r.ran:
		return head, []startPart{{did, p.Ok}}
	case r.note != "":
		return head, []startPart{{r.note, p.Dim}}
	}
	return head, nil
}

// startButton is the button, dimmed while enter does nothing.
func startButton(p theme.Palette, label string, active bool) string {
	if active {
		return p.Button("enter", label, true, p.Bg)
	}
	if p.Plain {
		return "[enter  " + label + "]"
	}
	return theme.Paint(" enter  "+label+" ", p.Dim, p.Raised, false)
}
