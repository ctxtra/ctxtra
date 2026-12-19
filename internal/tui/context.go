package tui

import (
	"context"
	"fmt"
	"image/color"
	"slices"
	"strings"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// ContextBackend is what Context asks the backend for and does through it.
type ContextBackend interface {
	// Context is what a session in the folder gets as agent, "" for none,
	// with exactly profiles active, none included. It stores nothing.
	Context(ctx context.Context, agent string, profiles []string) (*ContextView, error)
	// ContextFile reads the file identified by the resolved entry.
	ContextFile(ctx context.Context, entry ContextEntry) (FilePreview, error)
}

// FilePreview is a resolved file's text and its full size before the preview cap.
type FilePreview struct {
	Text  Text
	Bytes int64
}

// ContextData is Context's part of the snapshot.
type ContextData struct {
	// Agents are the agents a session can be previewed as.
	Agents []Line
	// Profiles are the profiles it can be previewed with: those the
	// bindings name, then active ones that no binding names.
	Profiles []Line
	// View is a session of the snapshot's agent with the active profiles.
	View ContextView
}

// EntryKind is what an entry of a session, or an item of a source, is.
type EntryKind int

// The kinds of entries. Collections and repo sets are only items of
// sources, on Browse.
const (
	Instruction EntryKind = iota
	Skill
	Server
	Collection
	RepoSet
)

// ContextView is what a session in the folder gets, as one agent with some
// profiles.
type ContextView struct {
	// Agent is empty for no agent.
	Agent    Line
	Profiles []Line
	// Entries are everything the bindings add here, also what a limit
	// leaves out: instructions, then skills, then MCP servers.
	Entries []ContextEntry
	// Total is the characters of the text before any limit leaves
	// anything out, headers included, as max-ctx-chars counts them.
	Total int
	// Limit is max-ctx-chars; 0 for no limit.
	Limit int
	// LimitDrops are the files that max-ctx-chars leaves out. LimitStill
	// names the bindings of the skills when they alone are over it.
	LimitDrops []Line
	LimitStill Line
	// Capacity is set when the agent's own limit leaves out more.
	Capacity *Capacity
	// Problems are the session's errors and the sources its bindings name
	// that this machine can't use: what they would add is missing.
	Problems []Line
	// NotHere are the bindings that don't apply here.
	NotHere []NotHere
}

// ContextEntry is an instruction file, a skill or an MCP server of a
// session.
type ContextEntry struct {
	Kind EntryKind
	// File is the backend's resolved file path, used only for preview reads.
	File string
	// Name is the file, the skill's name or the server.
	Name Line
	// Source is the source it comes from, or where else: local, config,
	// ctxtra.
	Source Line
	// Binding is the binding that adds it.
	Binding Line
	// Chars is what it adds to the text, in characters; 0 for servers.
	Chars int
	// Left is the limit the session leaves it out for; empty when the
	// session gets it.
	Left Line
	// Note is a server's state, such as "not approved".
	Note Line
}

// Capacity is how the agent's own limit leaves out more than max-ctx-chars.
type Capacity struct {
	// Limit names it: "Copilot's limit of 140,000 bytes".
	Limit Line
	// Agent is the agent's name in messages.
	Agent Line
	// Size is the text after max-ctx-chars, in Unit.
	Size int
	Unit Line
	// Dropped are the files the agent's sessions don't get. Still names the
	// bindings of the skills when they alone are over the limit.
	Dropped []Line
	Still   Line
}

// NotHere is a binding that doesn't apply in the folder.
type NotHere struct {
	Binding Line
	// Why are the conditions that fail.
	Why []Line
	// Entries are what it would add, as the config writes them.
	Entries []Line
}

// newContext is Context: what a session in this folder gets.
func newContext(a *app) Screen { return &contextScreen{app: a} }

// contextAttention is what needs the user on Context.
func contextAttention(*Snapshot) []Item { return nil }

var (
	keyScroll   = key.NewBinding(key.WithKeys("up", "down", "k", "j", "pgup", "pgdown"), key.WithHelp("↑↓", "move"))
	keyAgent    = key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "as agent"))
	keyProfiles = key.NewBinding(key.WithKeys("p"), key.WithHelp("p", "with profiles"))
	keyPageUp   = key.NewBinding(key.WithKeys("pgup"))
	keyPageDown = key.NewBinding(key.WithKeys("pgdown"))
)

// contextScreen shows a session as the default agent with the active
// profiles, or as the agent and profiles the user picks. A pick changes
// only this screen and stores nothing.
type contextScreen struct {
	app    *app
	data   ContextData
	folder Line
	// agent and profiles are what the screen shows; picked is set while
	// they aren't the snapshot's.
	agent    string
	profiles []string
	picked   bool
	view     ContextView
	err      error
	// seq numbers the reads, so that only the latest one is shown.
	seq     int
	loading bool
	// sel is the selected entry, shown in full below the table; follow
	// brings it into view at the next View, after it moved.
	sel    int
	follow bool
	// top is the first line in view; h and bottom, the height and the
	// last top of the latest View.
	top, h, bottom int
	// w is the width of the latest View, which the title row shares.
	w int
}

// contextPickMsg is the agent and profiles the user picked.
type contextPickMsg struct {
	agent    string
	profiles []string
}

// contextViewMsg is a read of Context, or why it failed.
type contextViewMsg struct {
	seq  int
	view *ContextView
	err  error
}

func (s *contextScreen) Load(snap *Snapshot) {
	s.data = snap.Context
	s.folder = snap.Header.Folder
	if !s.picked {
		s.agent, s.profiles = s.data.View.Agent.String(), strs(s.data.View.Profiles)
		s.view, s.err = s.data.View, nil
	}
}

// Refresh reads the picked session again after a snapshot.
func (s *contextScreen) Refresh() tea.Cmd {
	if !s.picked {
		return nil
	}
	return s.read()
}

// read shows the session of s.agent and s.profiles: the snapshot's view
// when they are its own, else a read of the backend.
func (s *contextScreen) read() tea.Cmd {
	s.seq++
	def := s.data.View
	s.picked = s.agent != def.Agent.String() || !sameSet(s.profiles, strs(def.Profiles))
	if !s.picked {
		s.view, s.err, s.loading = def, nil, false
		return nil
	}
	s.loading = true
	seq, agent, profiles := s.seq, s.agent, slices.Clone(s.profiles)
	return func() tea.Msg {
		v, err := s.app.backend.Context(s.app.ctx, agent, profiles)
		return contextViewMsg{seq, v, err}
	}
}

func (s *contextScreen) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case contextPickMsg:
		s.agent, s.profiles, s.top, s.sel = msg.agent, msg.profiles, 0, 0
		return s.read(), true
	case contextViewMsg:
		if msg.seq == s.seq {
			s.loading = false
			if s.err = msg.err; msg.view != nil {
				s.view = *msg.view
			}
		}
		return nil, true
	case tea.KeyPressMsg:
		switch {
		// Past the first or the last entry, the arrows scroll the rest of
		// the screen into view.
		case key.Matches(msg, keyUp) && s.sel > 0:
			s.sel, s.follow = s.sel-1, true
		case key.Matches(msg, keyUp):
			s.top = max(s.top-1, 0)
		case key.Matches(msg, keyDown) && s.sel < len(s.view.Entries)-1:
			s.sel, s.follow = s.sel+1, true
		case key.Matches(msg, keyDown):
			s.top = min(s.top+1, s.bottom)
		case key.Matches(msg, keyPageUp):
			s.top = max(s.top-max(s.h-1, 1), 0)
		case key.Matches(msg, keyPageDown):
			s.top = min(s.top+max(s.h-1, 1), s.bottom)
		case key.Matches(msg, keyOpen) && !s.loading && s.sel < len(s.view.Entries):
			e := s.view.Entries[s.sel]
			if e.Kind == Server {
				return nil, true
			}
			d := &contextFileDialog{entry: e, loading: true}
			return openDialogThen(d, func() tea.Msg {
				file, err := s.app.backend.ContextFile(s.app.ctx, e)
				return contextFileMsg{d, file, err}
			}), true
		case key.Matches(msg, keyAgent):
			names := append(strs(s.data.Agents), "")
			return openDialog(&agentPicker{names: names, sel: max(slices.Index(names, s.agent), 0), profiles: s.profiles}), true
		case key.Matches(msg, keyProfiles):
			names := strs(s.data.Profiles)
			for _, n := range s.profiles {
				if !slices.Contains(names, n) {
					names = append(names, n)
				}
			}
			on := map[string]bool{}
			for _, n := range s.profiles {
				on[n] = true
			}
			return openDialog(&profilePicker{names: names, on: on, agent: s.agent}), true
		default:
			return nil, false
		}
		return nil, true
	}
	return nil, false
}

func (s *contextScreen) Status(p theme.Palette) (string, string) {
	bg := p.Bg
	agent, profiles := s.agent, strings.Join(s.profiles, ", ")
	if agent == "" {
		agent = "no agent"
	}
	if profiles == "" {
		profiles = "none"
	}
	right := ""
	if s.loading {
		right = theme.Paint("reading…  ", p.Dim, bg, false)
	}
	right += chip(p, "agent", agent) + theme.Space(1, bg)
	// The profiles are cut to the room the title row leaves, so that both
	// chips show; the picker lists every profile.
	if s.w > 0 {
		room := s.w - theme.Width("Context") - 4 - theme.Width(right) - theme.Width(chip(p, "profiles", ""))
		profiles = ansi.Truncate(profiles, max(room, 1), "…")
	}
	right += chip(p, "profiles", profiles)
	// The pickers' values need the room more than a subtitle.
	return "", right
}

// chip is a picker's label and value.
func chip(p theme.Palette, label, value string) string {
	s := " " + label + "  " + value + " ▾ "
	if p.Plain {
		return "[" + strings.TrimSpace(s) + "]"
	}
	return theme.Paint(s, p.Sub, p.Chip, false)
}

func (s *contextScreen) Keys() []key.Binding {
	return []key.Binding{keyScroll, key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "preview")), keyAgent, keyProfiles}
}

func (s *contextScreen) View(p theme.Palette, w, h int) []string {
	s.sel = min(s.sel, max(len(s.view.Entries)-1, 0))
	lines, selLine := s.body(p, w)
	if s.follow && selLine >= 0 {
		s.follow = false
		// The row and the line below it, which shows it in full.
		s.top = min(s.top, selLine)
		if selLine+1 >= s.top+h {
			s.top = selLine + 2 - h
		}
	}
	s.h, s.w, s.bottom = h, w, max(len(lines)-h, 0)
	s.top = min(s.top, s.bottom)
	return theme.Block(lines[s.top:], w, h, p.Bg)
}

// body is every line of the screen, and the line of the selected entry,
// -1 for none; View shows those that fit.
func (s *contextScreen) body(p theme.Palette, w int) ([]string, int) {
	bg := p.Bg
	v := s.view
	var out []string
	selLine := -1
	para := func(text string, fg color.Color, bold bool) {
		for _, l := range theme.Wrap(text, w-4) {
			out = append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Paint(l, fg, bg, bold)))
		}
	}
	folder := cutStart(s.folder.String(), max(w-4-theme.Width("What a session started in  gets"), 1))
	para("What a session started in "+folder+" gets", p.Sub, false)
	out = append(out, theme.Space(w, bg))
	if s.err != nil {
		para("✕ Can't read this session: "+NewLine(s.err.Error()).String(), p.Err, false)
		out = append(out, theme.Space(w, bg))
	}

	n := map[EntryKind]int{}
	for _, e := range v.Entries {
		n[e.Kind]++
	}
	counts := fmt.Sprintf("  %s · %s · %s     ", plural(n[Instruction], "instruction"), plural(n[Skill], "skill"), plural(n[Server], "MCP server"))
	size := kilo(v.Total) + " chars · no limit"
	if v.Limit > 0 {
		size = kilo(v.Total) + " of " + kilo(v.Limit) + " chars"
		if v.Total > v.Limit {
			size += ", over by " + kilo(v.Total-v.Limit)
		}
	}
	meterColor := p.Detail
	if v.Limit > 0 && v.Total > v.Limit {
		meterColor = p.Warn
	}
	bar := meter(p, v.Total, v.Limit, 20) + theme.Paint("  "+size, meterColor, bg, false)
	if theme.Width(counts)+theme.Width(bar) <= w {
		out = append(out, theme.Row(w, bg, theme.Paint(counts, p.Sub, bg, false), bar))
	} else {
		out = append(out, theme.Row(w, bg, theme.Paint(counts, p.Sub, bg, false)), theme.Row(w, bg, theme.Space(2, bg), bar))
	}

	if len(v.LimitDrops) > 0 {
		para("⚠ Over max-ctx-chars: the session leaves out "+joinLines(v.LimitDrops)+".", p.Warn, false)
	}
	if !v.LimitStill.Empty() {
		para("⚠ Even without instruction files, the skills from "+v.LimitStill.String()+" are over max-ctx-chars.", p.Warn, false)
	}
	if c := v.Capacity; c != nil {
		msg := fmt.Sprintf("⚠ Over %s: after max-ctx-chars the text is %s %s.", c.Limit, commas(c.Size), c.Unit)
		if len(c.Dropped) > 0 {
			msg += fmt.Sprintf(" %s sessions don't get %s.", c.Agent, joinLines(c.Dropped))
		}
		if !c.Still.Empty() {
			msg += fmt.Sprintf(" Even without instruction files, the skills from %s are too long for %s sessions.", c.Still, c.Agent)
		}
		para(msg, p.Warn, false)
	}
	kept := 0
	for _, e := range v.Entries {
		if e.Kind == Instruction && e.Left.Empty() {
			kept++
		}
	}
	if kept < n[Instruction] {
		para(fmt.Sprintf("The session gets %d of %s.", kept, plural(n[Instruction], "instruction")), p.Warn, false)
	}
	for _, pr := range v.Problems {
		para("✕ "+pr.String(), p.Err, false)
	}
	out = append(out, theme.Space(w, bg))

	if len(v.Entries) == 0 {
		para("A session here gets nothing from your bindings.", p.Dim, false)
	} else {
		widths := []int{3, 0, 18, 22, 14}
		if w < 80 {
			widths = []int{3, 0, 13, 15, 10}
		}
		nameW := w - 2
		for _, x := range widths {
			nameW -= x
		}
		var rows [][]theme.Cell
		for _, e := range v.Entries {
			icon, ic := "▤", p.Instruction()
			switch e.Kind {
			case Skill:
				icon, ic = "✦", p.Skill
			case Server:
				icon, ic = "◇", p.Server
			}
			// A long name keeps its end, where paths differ.
			name, size := theme.Cell{S: cutStart(e.Name.String(), nameW-1)}, theme.Cell{S: kilo(e.Chars), C: p.Dim}
			switch {
			case !e.Left.Empty():
				name.C, size = p.Dim, theme.Cell{S: "left out", C: p.Warn}
			case !e.Note.Empty():
				size = theme.Cell{S: e.Note.String(), C: p.Warn}
			case e.Kind == Server:
				size.S = ""
			}
			rows = append(rows, []theme.Cell{{S: icon, C: ic}, name, {S: e.Source.String(), C: p.Sub}, {S: e.Binding.String(), C: p.Sub}, size})
		}
		selLine = len(out) + 2 + s.sel
		out = append(out, p.Table(w, []string{"", "NAME", "FROM", "VIA BINDING", "SIZE"}, widths, rows, s.sel)...)
		e := v.Entries[s.sel]
		full := e.Name.String() + " · from " + e.Source.String() + " · binding " + e.Binding.String()
		switch {
		case !e.Left.Empty():
			full += " · " + commas(e.Chars) + " chars, left out over " + e.Left.String()
		case !e.Note.Empty():
			full += " · " + e.Note.String()
		case e.Kind != Server:
			full += " · " + commas(e.Chars) + " chars"
		}
		para(full, p.Dim, false)
	}

	if len(v.NotHere) > 0 {
		out = append(out, theme.Space(w, bg),
			theme.Row(w, bg, theme.Space(2, bg), theme.Paint("NOT HERE", p.Dim, bg, true), theme.Paint(fmt.Sprintf("  %d", len(v.NotHere)), p.Dim, bg, false)))
		const nameW = 20
		for _, nh := range v.NotHere {
			first := true
			add := func(text string, fg color.Color) {
				for _, l := range theme.Wrap(text, w-5-nameW) {
					name := ""
					if first {
						name, first = nh.Binding.String(), false
					}
					out = append(out, theme.Row(w, bg, theme.Space(5, bg), theme.Fit(theme.Paint(name, p.Text, bg, false), nameW, bg), theme.Paint(l, fg, bg, false)))
				}
			}
			for _, why := range nh.Why {
				add(why.String(), p.Sub)
			}
			for _, e := range nh.Entries {
				add(e.String(), p.Dim)
			}
		}
	}
	return out, selLine
}

// meter is a bar of w cells: n against the limit of, filled; over the
// limit, the part over it in the error color. Without a limit it is full.
func meter(p theme.Palette, n, of, w int) string {
	bg := p.Bg
	switch {
	case of <= 0:
		return theme.Paint(theme.Repeat("█", w), p.Detail, bg, false)
	case n <= of:
		k := w * n / of
		return theme.Paint(theme.Repeat("█", k), p.Detail, bg, false) + theme.Paint(theme.Repeat("░", w-k), p.Faint, bg, false)
	}
	k := w * of / n
	return theme.Paint(theme.Repeat("█", k), p.Detail, bg, false) + theme.Paint(theme.Repeat("█", w-k), p.Err, bg, false)
}

// agentPicker chooses the agent that Context shows a session as.
type agentPicker struct {
	// names are the agents; "" is no agent.
	names    []string
	sel      int
	profiles []string
}

func (*agentPicker) Title() string { return "Preview as agent" }
func (*agentPicker) Width(int) int { return 48 }
func (*agentPicker) Keys() []key.Binding {
	return []key.Binding{keyMove, key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "show"))}
}

func (d *agentPicker) Update(msg tea.Msg) (tea.Cmd, bool) {
	k, ok := msg.(tea.KeyPressMsg)
	switch {
	case !ok:
		return nil, false
	case key.Matches(k, keyUp):
		d.sel = max(d.sel-1, 0)
	case key.Matches(k, keyDown):
		d.sel = min(d.sel+1, len(d.names)-1)
	case key.Matches(k, keyOpen):
		pick := contextPickMsg{d.names[d.sel], d.profiles}
		return tea.Batch(closeDialog(d), func() tea.Msg { return pick }), true
	default:
		return nil, false
	}
	return nil, true
}

func (d *agentPicker) View(p theme.Palette, w, h int) []string {
	rows := make([]string, len(d.names))
	for i, n := range d.names {
		if n == "" {
			n = "no agent: bindings with agents don't apply"
		}
		rows[i] = n
	}
	head := []string{theme.Row(w, p.Panel, theme.Paint("Context shows a session of this agent. Nothing is stored.", p.Sub, p.Panel, false)), theme.Space(w, p.Panel)}
	return append(head, pickList(p, w, h-len(head), rows, d.sel)...)
}

// profilePicker chooses the profiles that Context shows a session with.
type profilePicker struct {
	names []string
	on    map[string]bool
	sel   int
	agent string
}

func (*profilePicker) Title() string { return "Preview with profiles" }
func (*profilePicker) Width(int) int { return 68 }
func (*profilePicker) Keys() []key.Binding {
	return []key.Binding{keyMove, keyToggle, key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "show"))}
}

func (d *profilePicker) Update(msg tea.Msg) (tea.Cmd, bool) {
	k, ok := msg.(tea.KeyPressMsg)
	switch {
	case !ok:
		return nil, false
	case key.Matches(k, keyUp):
		d.sel = max(d.sel-1, 0)
	case key.Matches(k, keyDown):
		d.sel = min(d.sel+1, len(d.names)-1)
	case key.Matches(k, keyToggle) && len(d.names) > 0:
		d.on[d.names[d.sel]] = !d.on[d.names[d.sel]]
	case key.Matches(k, keyOpen):
		pick := contextPickMsg{agent: d.agent, profiles: []string{}}
		for _, n := range d.names {
			if d.on[n] {
				pick.profiles = append(pick.profiles, n)
			}
		}
		return tea.Batch(closeDialog(d), func() tea.Msg { return pick }), true
	default:
		return nil, false
	}
	return nil, true
}

func (d *profilePicker) View(p theme.Palette, w, h int) []string {
	bg := p.Panel
	head := []string{
		theme.Row(w, bg, theme.Paint("Context shows a session with the checked profiles;", p.Sub, bg, false)),
		theme.Row(w, bg, theme.Paint("none checked is a session with no profile. Nothing is stored.", p.Sub, bg, false)),
		theme.Space(w, bg),
	}
	if len(d.names) == 0 {
		return append(head, theme.Row(w, bg, theme.Paint("No binding names a profile.", p.Dim, bg, false)))
	}
	rows := make([]string, len(d.names))
	for i, n := range d.names {
		box := "[ ] "
		if d.on[n] {
			box = "[x] "
		}
		rows[i] = box + n
	}
	return append(head, pickList(p, w, h-len(head), rows, d.sel)...)
}

// pickList is rows of a picker, at most h, with row sel marked and in view.
func pickList(p theme.Palette, w, h int, rows []string, sel int) []string {
	bg := p.Panel
	h = max(h, 1)
	top := max(min(sel-h+1, len(rows)-h), 0)
	if sel < top {
		top = sel
	}
	var out []string
	for i := top; i < len(rows) && i < top+h; i++ {
		if i != sel {
			out = append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Paint(rows[i], p.Text, bg, false)))
			continue
		}
		row := theme.Row(w, p.Sel, theme.Paint("▌ ", p.Accent, p.Sel, true), theme.Paint(rows[i], p.Text, p.Sel, true))
		if p.Plain {
			row = theme.Reverse(row)
		}
		out = append(out, row)
	}
	return out
}

// strs are the texts of ls.
func strs(ls []Line) []string {
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = l.String()
	}
	return out
}

// joinLines joins ls with commas.
func joinLines(ls []Line) string { return strings.Join(strs(ls), ", ") }

// sameSet reports whether a and b have the same names.
func sameSet(a, b []string) bool {
	return slices.Equal(slices.Compact(slices.Sorted(slices.Values(a))), slices.Compact(slices.Sorted(slices.Values(b))))
}

// plural is n and noun, with an s unless n is 1.
func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// kilo is n in thousands with one decimal: 860, 8.6k, 40k.
func kilo(n int) string {
	if n < 1000 {
		return fmt.Sprint(n)
	}
	return strings.Replace(fmt.Sprintf("%.1fk", float64(n)/1000), ".0k", "k", 1)
}

// commas is n with a comma between thousands: 140,000.
func commas(n int) string {
	s := fmt.Sprint(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
