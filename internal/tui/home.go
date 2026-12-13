package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// newHome is Home: one list of what needs the user, from every screen. It has no data of its own.
func newHome(a *app) Screen { return &home{app: a} }

// homeAttention is what needs the user on Home: nothing of its own.
func homeAttention(*Snapshot) []Item { return nil }

// The keys of Home's items.
var (
	keyHomeOpen    = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "open"))
	keyHomeReview  = key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "review"))
	keyHomeDismiss = key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "dismiss"))
)

type home struct {
	app   *app
	items []Item
	sel   int
	// summary says what is fine.
	summary homeSummary
	// ask is set while Home asks for a GitHub star.
	ask      bool
	starring bool
	// dismissing is the source whose shown commit d dismisses now.
	dismissing string
	note       note
}

// homeDismissedMsg is the end of Home's d.
type homeDismissedMsg struct {
	name  string
	shown Line
	newer Line
	err   error
}

func (s *home) Load(snap *Snapshot) {
	s.ask = snap.About.Star.Ask
	title := ""
	if it := s.item(); it != nil {
		title = it.Title.String()
	}
	s.items = s.items[:0]
	for _, it := range attention(snap) {
		if it.Screen != Home {
			s.items = append(s.items, it)
		}
	}
	// The selection stays on its item while the item is there.
	s.sel = min(s.sel, max(len(s.items)-1, 0))
	for i, it := range s.items {
		if it.Title.String() == title {
			s.sel = i
		}
	}
	s.summary = summary(snap)
}

// item is the selected item, nil for none.
func (s *home) item() *Item {
	if s.sel < 0 || s.sel >= len(s.items) {
		return nil
	}
	return &s.items[s.sel]
}

func (s *home) Status(p theme.Palette) (string, string) {
	switch n := len(s.items); n {
	case 0:
		return "", ""
	case 1:
		return theme.Paint("1 thing needs you", p.Sub, p.Bg, false), ""
	default:
		return theme.Paint(fmt.Sprintf("%d things need you", n), p.Sub, p.Bg, false), ""
	}
}

func (s *home) Keys() []key.Binding {
	var ks []key.Binding
	if it := s.item(); it != nil {
		ks = append(ks, keyMove, keyHomeOpen)
		if it.Source != nil {
			ks = append(ks, keyHomeReview)
			if canDismissHead(it) {
				ks = append(ks, keyHomeDismiss)
			}
		}
	}
	if s.ask {
		ks = append(ks, keyStar, keyLater, keyNever)
	}
	return ks
}

// canDismissHead reports whether d dismisses the commit that it shows: a
// commit a check found of a source with an accepted commit of what the
// config says, as the snapshot gives a Head only then.
func canDismissHead(it *Item) bool { return it.Source != nil && !it.Source.Head.Empty() }

func (s *home) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case starDoneMsg:
		if msg.from == Home {
			s.starring, s.note = false, starNote(msg)
			return reload, true
		}
	case starAnsweredMsg:
		if msg.from == Home && msg.err != nil {
			s.note = note{"Can't save the answer: " + NewLine(msg.err.Error()).String(), true}
		}
		return reload, true
	case homeDismissedMsg:
		s.dismissing = ""
		switch {
		case msg.err != nil:
			s.note = note{"Can't dismiss " + msg.shown.String() + " of " + msg.name + ": " + NewLine(msg.err.Error()).String(), true}
		case !msg.newer.Empty():
			s.note = note{"A check found " + msg.newer.String() + " of " + msg.name + " since; nothing is dismissed.", true}
		default:
			s.note = note{"Dismissed " + msg.shown.String() + " of " + msg.name + ".", false}
		}
		return reload, true
	case tea.KeyPressMsg:
		s.note = note{}
		return s.key(msg)
	}
	return nil, false
}

func (s *home) key(k tea.KeyPressMsg) (tea.Cmd, bool) {
	switch {
	case key.Matches(k, keyUp):
		s.sel = max(s.sel-1, 0)
		return nil, true
	case key.Matches(k, keyDown):
		s.sel = min(s.sel+1, max(len(s.items)-1, 0))
		return nil, true
	}
	if it := s.item(); it != nil {
		switch {
		case key.Matches(k, keyHomeOpen):
			if it.Open != nil {
				return it.Open, true
			}
			return goTo(it.Screen, FixNone, ""), true
		case key.Matches(k, keyHomeReview):
			// a opens the review, where accepting is decided.
			if it.Source != nil {
				return it.Open, true
			}
			return nil, true
		case key.Matches(k, keyHomeDismiss):
			if canDismissHead(it) && s.dismissing == "" {
				return s.dismiss(*it.Source), true
			}
			return nil, true
		}
	}
	if !s.ask {
		return nil, false
	}
	b, ctx := s.app.backend, s.app.ctx
	switch {
	case key.Matches(k, keyStar):
		if !s.starring {
			s.starring = true
			return s.app.star(Home), true
		}
		return nil, true
	case key.Matches(k, keyLater):
		return s.app.write("saving star answer", func() tea.Msg { return starAnsweredMsg{Home, b.StarLater(ctx)} }), true
	case key.Matches(k, keyNever):
		return s.app.write("saving star answer", func() tea.Msg { return starAnsweredMsg{Home, b.StarNever(ctx)} }), true
	}
	return nil, false
}

// dismiss dismisses the commit that Home shows for src, unless a check
// found a newer one since.
func (s *home) dismiss(src Source) tea.Cmd {
	s.dismissing = src.Name
	b, ctx := s.app.backend, s.app.ctx
	return s.app.write("dismissing "+src.Head.String()+" of "+src.Name, func() tea.Msg {
		newer, err := b.DismissHead(ctx, &src)
		return homeDismissedMsg{src.Name, src.Head, newer, err}
	})
}

func (s *home) View(p theme.Palette, w, h int) []string {
	bg := p.Bg
	var out []string
	if len(s.items) == 0 {
		out = append(out, theme.Space(w, bg),
			theme.Row(w, bg, theme.Paint("  ✓ ", p.Ok, bg, true), theme.Paint("Nothing needs you.", p.Text, bg, true)))
		if l := s.summary.line(w - 6); l != "" {
			out = append(out, theme.Row(w, bg, theme.Space(4, bg), theme.Paint(l, p.Dim, bg, false)))
		}
	} else {
		out = append(out, theme.Space(w, bg))
		out = append(out, s.list(p, w)...)
		if l := s.summary.line(w - 6); l != "" {
			out = append(out, theme.Space(w, bg), theme.Row(w, bg, theme.Paint("  ✓ ", p.Ok, bg, true), theme.Paint(l, p.Dim, bg, false)))
		}
	}
	var bottom []string
	if s.ask {
		star := theme.Paint(" star   ", p.Dim, bg, false)
		if s.starring {
			star = theme.Paint(" starring…   ", p.Sub, bg, false)
		}
		for i, l := range theme.Wrap("Is ctxtra useful to you? A star on GitHub helps others find it.", w-4) {
			lead := theme.Space(4, bg)
			if i == 0 {
				lead = theme.Paint("  ☆ ", p.Skill, bg, true)
			}
			bottom = append(bottom, theme.Row(w, bg, lead, theme.Paint(l, p.Sub, bg, false)))
		}
		bottom = append(bottom,
			theme.Row(w, bg, theme.Space(4, bg), theme.Paint("s", p.Detail, bg, true), star,
				theme.Paint("n", p.Detail, bg, true), theme.Paint(" not now   ", p.Dim, bg, false),
				theme.Paint("x", p.Detail, bg, true), theme.Paint(" don't ask again", p.Dim, bg, false)))
	}
	if s.dismissing != "" {
		bottom = append(bottom, theme.Row(w, bg, theme.Space(2, bg), theme.Paint("dismissing…", p.Sub, bg, false)))
	} else if s.note.text != "" {
		c := p.Ok
		if s.note.err {
			c = p.Err
		}
		for _, l := range theme.Wrap(s.note.text, w-4) {
			bottom = append(bottom, theme.Row(w, bg, theme.Space(2, bg), theme.Paint(l, c, bg, false)))
		}
	}
	if len(bottom) > 0 {
		bottom = append([]string{theme.Space(w, bg)}, bottom...)
	}
	// The star request and the note follow the summary when they fit;
	// otherwise they stay at the bottom, and the list keeps its selected
	// row in view above them.
	if len(out)+len(bottom) <= h {
		return theme.Block(append(out, bottom...), w, h, bg)
	}
	room := max(h-len(bottom), 1)
	if len(out) > room {
		// The selected row is out[s.sel+1], below the blank line.
		first := min(max(s.sel+2-room, 0), len(out)-room)
		out = out[first : first+room]
	}
	out = theme.Block(out, w, h-len(bottom), bg)
	return append(out, bottom...)
}

// list is the items, one row each: an icon when it needs attention, the
// title, what it is about and its age.
func (s *home) list(p theme.Palette, w int) []string {
	tw := 0
	for _, it := range s.items {
		tw = max(tw, theme.Width(it.Title.String()))
	}
	// The title gets the width it needs, and the detail at least 18 cells.
	tw = min(tw+2, max(w-2-3-5-18, 24))
	var rows [][]theme.Cell
	for _, it := range s.items {
		c := p.Warn
		if it.Err {
			c = p.Err
		}
		age := ""
		if !it.At.IsZero() {
			age = fmt.Sprintf("%4s", homeAge(s.app.now().Sub(it.At)))
		}
		rows = append(rows, []theme.Cell{{S: it.Icon, C: c, Bold: true}, {S: it.Title.String()}, {S: it.Detail.String(), C: p.Sub}, {S: age, C: p.Dim}})
	}
	return p.Table(w, nil, []int{3, tw, 0, 5}, rows, s.sel)
}

// homeAge is an item's age: now, 4m, 3h, 2d.
func homeAge(d time.Duration) string {
	if d < time.Minute {
		return "now"
	}
	return ago(d)
}

// homeSummary is what is fine: the sources without anything to do, what a
// session here gets, and the agents set up.
type homeSummary struct {
	// fine are the names of the sources without anything to do.
	fine         []string
	here, agents string
}

// line is the summary in one line of at most w cells, in the order
// sources, here, agents. What a session here gets comes first, then the
// sources, by name or else by count, then the agents, each when it fits.
func (h homeSummary) line(w int) string {
	var src, here, agents string
	join := func() string {
		var parts []string
		for _, p := range []string{src, here, agents} {
			if p != "" {
				parts = append(parts, p)
			}
		}
		return strings.Join(parts, " · ")
	}
	fits := func() bool { return theme.Width(join()) <= w }
	if here = h.here; !fits() {
		return ansi.Truncate(here, w, "…")
	}
	var forms []string
	switch n := len(h.fine); {
	case n == 1:
		forms = []string{h.fine[0] + " fine"}
	case n > 1 && n <= 3:
		forms = []string{strings.Join(h.fine[:n-1], ", ") + " and " + h.fine[n-1] + " fine"}
	}
	if n := len(h.fine); n > 1 {
		forms = append(forms, fmt.Sprintf("%d sources fine", n))
	}
	for _, f := range forms {
		if src = f; fits() {
			break
		}
		src = ""
	}
	if agents = h.agents; !fits() {
		agents = ""
	}
	if src == "" && here == "" && agents == "" && len(forms) > 0 {
		return ansi.Truncate(forms[len(forms)-1], w, "…")
	}
	return join()
}

// summary is what is fine in snap.
func summary(snap *Snapshot) homeSummary {
	var out homeSummary
	for _, r := range snap.Sources.Sources {
		if (r.State == SourceUpToDate || r.State == SourceLive) && r.Head.Empty() && r.CheckErr.Empty() && !r.Missing {
			out.fine = append(out.fine, r.Name)
		}
	}
	if n := len(snap.Agents.Agents); n > 0 {
		set := 0
		for _, a := range snap.Agents.Agents {
			if a.State == AgentSetUp {
				set++
			}
		}
		out.agents = fmt.Sprintf("%d of %d agents set up", set, n)
	}
	var count [3]int
	for _, e := range snap.Context.View.Entries {
		if e.Left.Empty() && (e.Kind != Server || e.Note.Empty()) && int(e.Kind) < len(count) {
			count[e.Kind]++
		}
	}
	var here []string
	for k, names := range [][2]string{{"instruction", "instructions"}, {"skill", "skills"}, {"MCP server", "MCP servers"}} {
		switch count[k] {
		case 0:
		case 1:
			here = append(here, "1 "+names[0])
		default:
			here = append(here, fmt.Sprintf("%d %s", count[k], names[1]))
		}
	}
	if len(here) > 0 {
		out.here = strings.Join(here, ", ") + " here"
	}
	return out
}
