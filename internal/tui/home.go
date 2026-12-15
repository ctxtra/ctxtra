package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// newHome is Home: how ctxtra is doing. The version and a newer release,
// the problems from doctor, failed hook runs and every screen, a summary,
// and ctxtra's links.
func newHome(a *app) Screen { return &home{app: a} }

// homeAttention is Home's own problems: doctor's issues, but those that
// another screen lists with its own way to fix them, then the hook runs
// that failed in other folders.
func homeAttention(s *Snapshot) []Item {
	var out []Item
	for i := range s.Doctor.Issues {
		is := &s.Doctor.Issues[i]
		if handledElsewhere(s, is.Fix) {
			continue
		}
		icon := "!"
		if is.Error {
			icon = "✕"
		}
		out = append(out, Item{Screen: Home, Title: is.Message, Detail: NewLine(joinLines(is.Agents)), Icon: icon, Err: is.Error, Issue: is})
	}
	for _, r := range s.Doctor.Failed {
		where := r.Agent.String() + " " + r.Event.String() + " in " + r.Folder.String()
		out = append(out, Item{Screen: Home, Title: NewLine("Hook run failed · " + r.Agent.String()),
			Detail: NewLine(r.Folder.String() + ": " + r.Error.String()), Icon: "✕", Err: true, At: r.When,
			Issue: &Issue{Error: true, Message: r.Error, Details: []Line{NewLine(where)}}})
	}
	return out
}

// handledElsewhere reports whether another screen lists what f fixes as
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

// The keys of Home.
var (
	keyHomeOpen    = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "open"))
	keyHomeReview  = key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "review"))
	keyHomeDismiss = key.NewBinding(key.WithKeys("d"), key.WithHelp("d", "dismiss"))
	keyHomeDetails = key.NewBinding(key.WithKeys("i"), key.WithHelp("i", "details"))
)

type home struct {
	app    *app
	about  AboutData
	doctor DoctorData
	items  []Item
	sel    int
	// summary is what is set up: the agents, the sources and what applies
	// here, in parts.
	summary []string
	// ask is set while Home asks for a GitHub star.
	ask      bool
	starring bool
	// checked is set once the existing star was checked in this run.
	checked bool
	// dismissing is the source whose shown commit d dismisses now.
	dismissing string
	// running is set while a fix runs, also after its dialog closed: one
	// runs at a time.
	running bool
	// loads counts the snapshots Home got: a dialog opened before the last
	// one shows an issue that may be fixed already.
	loads int
	note  note
}

// homeDismissedMsg is the end of Home's d.
type homeDismissedMsg struct {
	name  string
	shown Line
	newer Line
	err   error
}

func (s *home) Load(snap *Snapshot) {
	s.loads++
	s.running = false
	s.about, s.doctor = snap.About, snap.Doctor
	s.ask = snap.About.Star.Ask
	title := ""
	if it := s.item(); it != nil {
		title = it.Title.String()
	}
	s.items = attention(snap)
	// Errors first; else in the menu's order.
	slices.SortStableFunc(s.items, func(a, b Item) int {
		return cmp.Compare(boolInt(b.Err), boolInt(a.Err))
	})
	// The selection stays on its item while the item is there.
	s.sel = min(s.sel, max(len(s.items)-1, 0))
	for i, it := range s.items {
		if it.Title.String() == title {
			s.sel = i
		}
	}
	s.summary = summary(snap)
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// Refresh checks for an existing star once a run, in the background, so
// that the footer shows it.
func (s *home) Refresh() tea.Cmd {
	if s.checked || s.about.Star.Starred {
		return nil
	}
	s.checked = true
	b, ctx := s.app.backend, s.app.ctx
	return func() tea.Msg {
		starred, _ := b.CheckStar(ctx)
		return starCheckedMsg{starred}
	}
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

// BarKeys are the keys of the selected item and the details: the others
// are on the screen, beside what they do.
func (s *home) BarKeys() []key.Binding {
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
	return append(ks, keyHomeDetails)
}

func (s *home) Keys() []key.Binding {
	ks := s.BarKeys()
	if r := s.about.Release; r != nil {
		if !r.Command.Empty() {
			ks = append(ks, keyCopy)
		}
		if len(r.Notes.Lines()) > 0 {
			ks = append(ks, keyNotes)
		}
	}
	if !s.about.Star.Starred {
		ks = append(ks, keyStar)
	}
	if s.ask {
		ks = append(ks, keyLater, keyNever)
	}
	return append(ks, keyFeedback)
}

// canDismissHead reports whether d dismisses the commit that it shows: a
// commit a check found of a source with an accepted commit of what the
// config says, as the snapshot gives a Head only then.
func canDismissHead(it *Item) bool { return it.Source != nil && !it.Source.Head.Empty() }

func (s *home) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case fixDoneMsg:
		// Home reads the state again, whether the dialog is still open or
		// not. The next fix waits for that state.
		return reload, false
	case starCheckedMsg:
		if msg.starred {
			s.about.Star, s.ask = StarData{Starred: true}, false
			return reload, true
		}
		return nil, true
	case starDoneMsg:
		s.starring, s.note = false, starNote(msg)
		return reload, true
	case starAnsweredMsg:
		if msg.err != nil {
			s.note = note{"Can't save the answer: " + NewLine(msg.err.Error()).String(), true}
		}
		return reload, true
	case feedbackDoneMsg:
		if msg.err != nil {
			s.note = note{"Can't open the browser: " + NewLine(msg.err.Error()).String(), true}
		} else {
			s.note = note{"Opened a new issue in your browser.", false}
		}
		return nil, true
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
	case key.Matches(k, keyHomeDetails):
		return openDialog(&detailsDialog{about: s.about, doctor: s.doctor}), true
	}
	if it := s.item(); it != nil {
		switch {
		case key.Matches(k, keyHomeOpen):
			switch {
			case it.Issue != nil:
				return openDialog(&issueDialog{app: s.app, screen: s, loads: s.loads, it: *it.Issue}), true
			case it.Open != nil:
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
	b, ctx := s.app.backend, s.app.ctx
	r := s.about.Release
	switch {
	case key.Matches(k, keyCopy) && r != nil && !r.Command.Empty():
		s.note = note{"Sent to the clipboard. If your terminal doesn't take it, select the command above.", false}
		return tea.SetClipboard(r.Command.String()), true
	case key.Matches(k, keyNotes) && r != nil && len(r.Notes.Lines()) > 0:
		return openDialog(&notesDialog{release: r}), true
	case key.Matches(k, keyStar) && !s.about.Star.Starred:
		if !s.starring {
			s.starring = true
			return s.app.star(), true
		}
		return nil, true
	case key.Matches(k, keyFeedback):
		return func() tea.Msg { return feedbackDoneMsg{b.Feedback(ctx)} }, true
	case !s.ask:
	case key.Matches(k, keyLater):
		return s.app.write("saving star answer", func() tea.Msg { return starAnsweredMsg{b.StarLater(ctx)} }), true
	case key.Matches(k, keyNever):
		return s.app.write("saving star answer", func() tea.Msg { return starAnsweredMsg{b.StarNever(ctx)} }), true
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
	head := append(s.version(p, w), theme.Space(w, bg))
	var list []string
	if len(s.items) == 0 {
		list = []string{theme.Row(w, bg, theme.Paint("  ✓ ", p.Ok, bg, true), theme.Paint("Everything is set up.", p.Text, bg, true))}
	} else {
		list = s.list(p, w)
	}
	var tail []string
	for _, l := range joinParts(s.summary, w-4) {
		tail = append(tail, theme.Row(w, bg, theme.Space(2, bg), theme.Paint(l, p.Sub, bg, false)))
	}
	if len(tail) > 0 {
		tail = append([]string{theme.Space(w, bg)}, tail...)
	}
	bottom := s.bottom(p, w)
	foot := []string{theme.Paint(theme.Repeat("─", w), p.Faint, bg, false), s.footer(p, w)}
	room := h - len(foot)
	// The list keeps its selected row in view when it doesn't fit.
	if fixed := len(head) + len(tail) + len(bottom); fixed+len(list) > room {
		n := min(max(room-fixed, 3), len(list))
		first := min(max(s.sel+1-n, 0), len(list)-n)
		list = list[first : first+n]
	}
	body := slices.Concat(head, list, tail, bottom)
	return append(theme.Block(body, w, room, bg), foot...)
}

// version is the version and how ctxtra was installed, then a newer
// release with the command that upgrades ctxtra, or why there is none.
func (s *home) version(p theme.Palette, w int) []string {
	bg := p.Bg
	d := s.about
	install := "installed another way"
	if !d.Install.Empty() {
		install = "installed with " + d.Install.String()
	}
	out := []string{theme.Space(w, bg), theme.Row(w, bg, theme.Space(2, bg), theme.Paint("ctxtra "+d.Version.String(), p.Text, bg, true), theme.Paint("   "+install, p.Dim, bg, false))}
	r := d.Release
	if r == nil {
		var l string
		switch d.Checks {
		case ChecksOff:
			l = theme.Paint("Release checks are off: the config has check-releases: false.", p.Dim, bg, false)
		case ChecksDev:
			l = theme.Paint("This build isn't a release: it isn't compared with new releases.", p.Dim, bg, false)
		default:
			checked := "not checked yet"
			if c := d.Checked; !c.IsZero() {
				checked = "checked " + ago(max(s.app.now().Sub(c), 0)) + " ago"
			}
			l = theme.Paint("✓ ", p.Ok, bg, true) + theme.Paint("No newer release, "+checked+".", p.Dim, bg, false)
		}
		return append(out, theme.Row(w, bg, theme.Space(2, bg), l))
	}
	avail := theme.Paint("↑ ctxtra "+r.Version.String()+" is available", p.Detail, bg, true)
	// The keys say what they do in full when that fits.
	for _, words := range [][2]string{{"copy the command", "release notes"}, {"copy", "notes"}} {
		var hints []string
		if !r.Command.Empty() {
			hints = append(hints, hint(p, "y", words[0]))
		}
		if len(r.Notes.Lines()) > 0 {
			hints = append(hints, hint(p, "r", words[1]))
		}
		keys := strings.Join(hints, theme.Space(3, bg))
		if theme.Width(avail)+2+theme.Width(keys) <= w-2 || words[1] == "notes" {
			out = append(out, theme.Space(2, bg)+theme.Split(avail, keys, w-2, bg))
			break
		}
	}
	if r.Command.Empty() {
		return append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Paint("Upgrade ctxtra the way you installed it: ctxtra can't tell how.", p.Dim, bg, false)))
	}
	label := "Upgrade in your terminal: "
	if theme.Width(label+r.Command.String()) <= w-2 {
		return append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Paint(label, p.Dim, bg, false), theme.Paint(r.Command.String(), p.Text, bg, true)))
	}
	out = append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Paint(label, p.Dim, bg, false)))
	for _, l := range command(p, r.Command, w-2, bg) {
		out = append(out, theme.Row(w, bg, theme.Space(2, bg), l))
	}
	return out
}

// hint is a key and what it does, on the screen beside what it is for.
func hint(p theme.Palette, k, what string) string {
	return theme.Paint(k, p.Detail, p.Bg, true) + theme.Paint(" "+what, p.Sub, p.Bg, false)
}

// bottom is the star request and the result of the last action.
func (s *home) bottom(p theme.Palette, w int) []string {
	bg := p.Bg
	var out []string
	if s.ask {
		for i, l := range theme.Wrap("Is ctxtra useful to you? A star on GitHub helps others find it.", w-4) {
			lead := theme.Space(4, bg)
			if i == 0 {
				lead = theme.Paint("  ☆ ", p.Skill, bg, true)
			}
			out = append(out, theme.Row(w, bg, lead, theme.Paint(l, p.Sub, bg, false)))
		}
		star := hint(p, "s", "star")
		if s.starring {
			star = theme.Paint("starring…", p.Sub, bg, false)
		}
		out = append(out, theme.Row(w, bg, theme.Space(4, bg), star, theme.Space(3, bg),
			hint(p, "n", "not now"), theme.Space(3, bg), hint(p, "x", "don't ask again")))
	}
	if s.dismissing != "" {
		out = append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Paint("dismissing…", p.Sub, bg, false)))
	} else if s.note.text != "" {
		c := p.Ok
		if s.note.err {
			c = p.Err
		}
		for _, l := range theme.Wrap(s.note.text, w-4) {
			out = append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Paint(l, c, bg, false)))
		}
	}
	if len(out) > 0 {
		out = append([]string{theme.Space(w, bg)}, out...)
	}
	return out
}

// footer is ctxtra's page, the star with whether you starred ctxtra, and
// feedback.
func (s *home) footer(p theme.Palette, w int) string {
	bg := p.Bg
	star := theme.Paint("☆ ", p.Skill, bg, true) + hint(p, "s", "star on GitHub")
	switch {
	case s.about.Star.Starred:
		star = theme.Paint("★ ", p.Skill, bg, true) + theme.Paint("starred, thank you", p.Dim, bg, false)
	case s.starring:
		star = theme.Paint("☆ ", p.Skill, bg, true) + theme.Paint("starring…", p.Sub, bg, false)
	}
	gap := theme.Space(3, bg)
	return theme.Row(w, bg, theme.Space(2, bg), theme.Paint(repoPage, p.Detail, bg, false), gap, star, gap, hint(p, "f", "feedback"))
}

// list is the items, one row each: an icon when it needs attention, the
// title, what it is about, and the fix that enter opens or its age. A title
// longer than the column runs on into the detail.
func (s *home) list(p theme.Palette, w int) []string {
	bg := p.Bg
	tw, ew := 0, 4
	for _, it := range s.items {
		if it.Issue == nil {
			tw = max(tw, theme.Width(it.Title.String()))
		}
		ew = max(ew, theme.Width(s.end(it)))
	}
	tw = min(max(tw+2, 24), w/2)
	ew = min(ew, w/4)
	textW := w - 2 - 3 - ew - 1
	var out []string
	for i, it := range s.items {
		b := bg
		if i%2 == 1 {
			b = p.Panel
		}
		bar := theme.Space(2, b)
		if i == s.sel {
			b = p.Sel
			bar = theme.Paint("▌ ", p.Accent, b, true)
		}
		c := p.Warn
		if it.Err {
			c = p.Err
		}
		title, detail := it.Title.String(), it.Detail.String()
		text := theme.Paint(title, p.Text, b, false)
		if theme.Width(title) < tw {
			text = theme.Fit(text, tw, b)
		} else if detail != "" {
			text += theme.Space(2, b)
		}
		text += theme.Paint(detail, p.Sub, b, false)
		end, ec := s.end(it), p.Dim
		if it.Issue != nil {
			ec = p.Detail
		}
		if theme.Width(end) > ew {
			end = theme.Fit(end, ew, nil)
		}
		row := theme.Row(w, b, bar, theme.Fit(theme.Paint(it.Icon, c, b, true), 3, b), theme.Fit(text, textW, b), theme.Space(1, b),
			theme.Space(ew-theme.Width(end), b), theme.Paint(end, ec, b, false))
		if p.Plain && i == s.sel {
			row = theme.Reverse(row)
		}
		out = append(out, row)
	}
	return out
}

// end is what a row shows at its end: the fix of an issue, or the age of
// an item.
func (s *home) end(it Item) string {
	switch {
	case it.Issue != nil && it.Issue.Fix.Action != FixNone:
		return it.Issue.Fix.Label.String()
	case !it.At.IsZero():
		return homeAge(s.app.now().Sub(it.At))
	}
	return ""
}

// homeAge is an item's age: now, 4m, 3h, 2d.
func homeAge(d time.Duration) string {
	if d < time.Minute {
		return "now"
	}
	return ago(d)
}

// joinParts joins parts with " · " into lines of at most w cells; a part
// wider than a line has a line of its own.
func joinParts(parts []string, w int) []string {
	var out []string
	cur := ""
	for _, part := range parts {
		switch {
		case cur == "":
			cur = part
		case theme.Width(cur+" · "+part) <= w:
			cur += " · " + part
		default:
			out, cur = append(out, cur), part
		}
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

// summary is what is set up in snap: what applies in the folder, the
// agents set up, and the number of sources.
func summary(snap *Snapshot) []string {
	var count [3]int
	for _, e := range snap.Context.View.Entries {
		if e.Left.Empty() && (e.Kind != Server || e.Note.Empty()) && int(e.Kind) < len(count) {
			count[e.Kind]++
		}
	}
	var here []string
	for k, noun := range []string{"instruction", "skill", "MCP server"} {
		if count[k] > 0 {
			here = append(here, plural(count[k], noun))
		}
	}
	out := []string{"nothing applies here"}
	if len(here) > 0 {
		out[0] = "here: " + strings.Join(here, ", ")
	}
	if n := len(snap.Agents.Agents); n > 0 {
		set := 0
		for _, a := range snap.Agents.Agents {
			if a.State == AgentSetUp {
				set++
			}
		}
		out = append(out, fmt.Sprintf("%d of %d agents set up", set, n))
	}
	switch n := len(snap.Sources.Sources); n {
	case 0:
		out = append(out, "no sources")
	default:
		out = append(out, plural(n, "source"))
	}
	return out
}

// detailsDialog is where ctxtra is: the binary, the config file, the hook
// log and ctxtra's folders.
type detailsDialog struct {
	about  AboutData
	doctor DoctorData
}

func (*detailsDialog) Title() string                  { return "Details" }
func (*detailsDialog) Width(w int) int                { return min(w-12, 84) }
func (*detailsDialog) Update(tea.Msg) (tea.Cmd, bool) { return nil, false }
func (*detailsDialog) Keys() []key.Binding            { return nil }

func (d *detailsDialog) View(p theme.Palette, w, h int) []string {
	bg := p.Panel
	row := func(label string, value ...string) string {
		return theme.Row(w, bg, theme.Fit(theme.Paint(label, p.Dim, bg, false), 10, bg), strings.Join(value, ""))
	}
	path := func(l Line, room int) string { return theme.Paint(cutStart(l.String(), room), p.Sub, bg, false) }
	install := "installed another way"
	if !d.about.Install.Empty() {
		install = "installed with " + d.about.Install.String()
	}
	out := []string{
		row("version", theme.Paint("ctxtra "+d.about.Version.String(), p.Text, bg, true), theme.Paint(", "+install, p.Sub, bg, false)),
		row("binary", path(d.about.Path, w-10)),
	}
	cfg := []string{path(d.doctor.Config, w-10)}
	if d.doctor.ConfigMissing {
		cfg = append(cfg, theme.Paint("  not found: nothing is added", p.Warn, bg, false))
	}
	out = append(out, row("config", cfg...), row("hook log", path(d.doctor.Log, w-10)))
	for i, f := range d.doctor.Folders {
		label := ""
		if i == 0 {
			label = "folders"
		}
		out = append(out, row(label, theme.Fit(theme.Paint(f.Name, p.Dim, bg, false), 8, bg), path(f.Path, w-18)))
	}
	out = append(out, theme.Space(w, bg), buttons(p, w, p.Button("esc", "Close", true, bg)))
	if len(out) > h {
		out = append(out[:h-1], out[len(out)-1])
	}
	return out
}
