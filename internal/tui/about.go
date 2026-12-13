package tui

import (
	"context"
	"image/color"
	"slices"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// AboutBackend is what About asks the backend for and does through it.
type AboutBackend interface {
	// CheckStar checks an existing star through signed-in gh and records it.
	// It never stars the repository or opens a browser.
	CheckStar(ctx context.Context) (bool, error)
	// Star stars ctxtra on GitHub through gh when gh is signed in to
	// github.com, and else opens ctxtra's GitHub page in the browser.
	Star(ctx context.Context) (Starred, error)
	// StarLater records "not now" for the star request, StarNever "don't
	// ask again".
	StarLater(ctx context.Context) error
	StarNever(ctx context.Context) error
	// Feedback opens a new GitHub issue in the browser, with the version
	// and the OS filled in.
	Feedback(ctx context.Context) error
}

// Starred is what a star did.
type Starred int

const (
	// StarOpened opened ctxtra's GitHub page in the browser.
	StarOpened Starred = iota
	// StarDone starred ctxtra through gh.
	StarDone
	// StarAlready found through gh that ctxtra was starred already.
	StarAlready
)

// AboutData is About's part of the snapshot.
type AboutData struct {
	Version Line
	// Install is how ctxtra was installed, such as Homebrew; empty when it
	// can't tell.
	Install Line
	// Path is the binary's path.
	Path Line
	// Release is the newer release that the last check found; nil for
	// none.
	Release *NewRelease
	// Checks is whether release checks run, and Checked the last one that
	// worked.
	Checks  ReleaseChecks
	Checked time.Time
	Star    StarData
}

// ReleaseChecks is whether ctxtra checks for new releases.
type ReleaseChecks int

const (
	ChecksOn ReleaseChecks = iota
	// ChecksOff: the config turns them off.
	ChecksOff
	// ChecksDev: this build isn't a release, so it isn't compared.
	ChecksDev
)

// NewRelease is a newer ctxtra release. The app never fetches it: the
// background release check stored its notes.
type NewRelease struct {
	Version Line
	// Notes are the release's notes; empty when none are stored.
	Notes Text
	// URL is the release's page; empty when unknown.
	URL Line
	// Command upgrades this ctxtra; empty when the install method is
	// unknown.
	Command Line
}

// StarData is the GitHub star request.
type StarData struct {
	// Ask is set when Home asks for a star: after real use, and not
	// answered.
	Ask bool
	// Starred is set once gh starred ctxtra, or found it starred.
	Starred bool
}

// Where to find ctxtra on GitHub.
const repoPage = "github.com/ctxtra/ctxtra"

// newAbout is About: the version, a new release, a star and feedback.
func newAbout(a *app) Screen { return &about{app: a} }

// aboutAttention is a newer release.
func aboutAttention(s *Snapshot) []Item {
	if r := s.About.Release; r != nil {
		return []Item{{Screen: About, Title: NewLine("ctxtra " + r.Version.String() + " is available"),
			Detail: NewLine("you have " + s.About.Version.String()), At: s.About.Checked}}
	}
	return nil
}

var (
	keyCopy     = key.NewBinding(key.WithKeys("y"), key.WithHelp("y", "copy the command"))
	keyNotes    = key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "release notes"))
	keyStar     = key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "star"))
	keyFeedback = key.NewBinding(key.WithKeys("f"), key.WithHelp("f", "feedback"))
	keyLater    = key.NewBinding(key.WithKeys("n"), key.WithHelp("n", "not now"))
	keyNever    = key.NewBinding(key.WithKeys("x"), key.WithHelp("x", "don't ask again"))
)

// note is a short result of an action, shown until the next key.
type note struct {
	text string
	err  bool
}

func (n note) view(p theme.Palette, w int) string {
	c := p.Ok
	if n.err {
		c = p.Err
	}
	return theme.Row(w, p.Bg, theme.Space(2, p.Bg), theme.Paint(n.text, c, p.Bg, false))
}

// The results of the star and feedback actions, for the screen that asked.
type (
	starDoneMsg struct {
		from ScreenID
		res  Starred
		err  error
	}
	starAnsweredMsg struct {
		from ScreenID
		err  error
	}
	feedbackDoneMsg struct{ err error }
	starCheckedMsg  struct{ starred bool }
)

func (a *app) star(from ScreenID) tea.Cmd {
	b, ctx := a.backend, a.ctx
	return a.write("starring ctxtra", func() tea.Msg {
		res, err := b.Star(ctx)
		return starDoneMsg{from, res, err}
	})
}

// starNote is what a star did, for the user.
func starNote(msg starDoneMsg) note {
	switch {
	case msg.err != nil:
		return note{"Can't star ctxtra: " + NewLine(msg.err.Error()).String(), true}
	case msg.res == StarDone:
		return note{"Starred ctxtra through gh. Thank you!", false}
	case msg.res == StarAlready:
		return note{"You starred ctxtra already. Thank you!", false}
	}
	return note{"Opened " + repoPage + " in your browser.", false}
}

type about struct {
	app  *app
	data AboutData
	note note
	// starring is set while a star runs.
	starring bool
	checked  bool
	// notes are the release notes wrapped to the width of the last view.
	notes wrapped
}

func (s *about) Load(snap *Snapshot) { s.data, s.notes = snap.About, wrapped{} }

func (s *about) Open() tea.Cmd {
	if s.checked || s.data.Star.Starred {
		return nil
	}
	s.checked = true
	return func() tea.Msg {
		starred, _ := s.app.backend.CheckStar(s.app.ctx)
		return starCheckedMsg{starred}
	}
}

func (s *about) Keys() []key.Binding {
	var ks []key.Binding
	if r := s.data.Release; r != nil {
		if !r.Command.Empty() {
			ks = append(ks, keyCopy)
		}
		if len(r.Notes.Lines()) > 0 {
			ks = append(ks, keyNotes)
		}
	}
	if !s.data.Star.Starred {
		ks = append(ks, keyStar)
	}
	return append(ks, keyFeedback)
}

func (s *about) Status(theme.Palette) (string, string) { return "", "" }

func (s *about) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case starCheckedMsg:
		if msg.starred {
			s.data.Star = StarData{Starred: true}
			return reload, true
		}
		return nil, true
	case starDoneMsg:
		if msg.from == About {
			s.starring, s.note = false, starNote(msg)
			return reload, true
		}
	case feedbackDoneMsg:
		if msg.err != nil {
			s.note = note{"Can't open the browser: " + NewLine(msg.err.Error()).String(), true}
		} else {
			s.note = note{"Opened a new issue in your browser.", false}
		}
		return nil, true
	case tea.KeyPressMsg:
		s.note = note{}
		r := s.data.Release
		switch {
		case key.Matches(msg, keyCopy) && r != nil && !r.Command.Empty():
			s.note = note{"Sent to the clipboard. If your terminal doesn't take it, select the command above.", false}
			return tea.SetClipboard(r.Command.String()), true
		case key.Matches(msg, keyNotes) && r != nil && len(r.Notes.Lines()) > 0:
			return openDialog(&notesDialog{release: r}), true
		case key.Matches(msg, keyStar) && !s.data.Star.Starred:
			if s.starring {
				return nil, true
			}
			s.starring = true
			return s.app.star(About), true
		case key.Matches(msg, keyFeedback):
			b, ctx := s.app.backend, s.app.ctx
			return func() tea.Msg { return feedbackDoneMsg{b.Feedback(ctx)} }, true
		}
	}
	return nil, false
}

// markWidth is the width of the big wordmark and the gap after it.
const markWidth = 51

func (s *about) View(p theme.Palette, w, h int) []string {
	bg := p.Bg
	d := s.data
	install := "installed another way"
	if !d.Install.Empty() {
		install = "installed with " + d.Install.String()
	}
	var out []string
	mark := bigMark(p, bg)
	// Beside the wordmark when the install method and the path fit there
	// whole; else below it.
	if iw := w - markWidth; iw >= max(theme.Width(install), theme.Width(d.Path.String()), theme.Width(repoPage)) {
		info := []string{
			theme.Paint(d.Version.String(), p.Text, bg, true),
			theme.Paint(install, p.Dim, bg, false),
			theme.Paint(d.Path.String(), p.Dim, bg, false),
			theme.Paint(repoPage, p.Detail, bg, false),
		}
		out = theme.HJoin(theme.Block(mark, markWidth, 4, bg), theme.Block(info, w-markWidth, 4, bg))
	} else {
		out = theme.Block(mark, w, 4, bg)
		out = append(out, theme.Space(w, bg),
			theme.Row(w, bg, theme.Paint(d.Version.String(), p.Text, bg, true), theme.Paint("   "+install, p.Dim, bg, false)),
			theme.Row(w, bg, theme.Paint(cutStart(d.Path.String(), w), p.Dim, bg, false)))
	}
	out = append(out, theme.Space(w, bg))
	// The last two lines are for the result of an action.
	room := h - len(out) - 2
	// Cards side by side when they fit whole and the upgrade command fits a
	// card on one line.
	half := (w - 2) / 2
	if r := s.data.Release; half >= 44 && room >= starCardHeight && (r == nil || theme.Width(r.Command.String()) <= half-4) {
		r := p.Raised
		upd := s.releaseCard(p, half, room, true)
		star := s.starCard(p, half)
		n := max(len(upd), len(star))
		out = append(out, theme.HJoin(theme.Block(upd, half, n, r), theme.Block(nil, 2, n, bg), theme.Block(star, half, n, r))...)
	} else {
		out = append(out, s.releaseCard(p, w, room-3, false)...)
		out = append(out, theme.Space(w, bg))
		if !s.data.Star.Starred {
			out = append(out, s.starRow(p, w))
		}
		out = append(out, s.feedbackRow(p, w))
	}
	out = theme.Block(out, w, h-2, bg)
	if s.note.text != "" {
		out = append(out, theme.Space(w, bg), s.note.view(p, w))
	}
	return theme.Block(out, w, h, bg)
}

// releaseCard is the newer release, or that there is none, in at most h
// lines w cells wide: on a raised card, or flat on the screen.
func (s *about) releaseCard(p theme.Palette, w, h int, raised bool) []string {
	bg := p.Bg
	if raised {
		bg = p.Raised
	}
	iw := w
	if raised {
		iw = w - 4
	}
	r := s.data.Release
	var head, tail []string
	switch {
	case r == nil:
		head = s.noRelease(p, bg)
	case !raised:
		// Flat, at narrow sizes, the release keeps room for its notes: the
		// page is in the notes dialog, and the keys in the key bar.
		head = []string{theme.Paint("↑ ctxtra "+r.Version.String()+" is available", p.Detail, bg, true)}
		if r.Command.Empty() {
			tail = []string{"", theme.Paint("Upgrade ctxtra the way you installed it: ctxtra can't tell how.", p.Text, bg, false)}
		} else {
			label := "Upgrade in your terminal: "
			if theme.Width(label+r.Command.String()) <= iw {
				tail = []string{"", theme.Paint(label, p.Dim, bg, false) + theme.Paint(r.Command.String(), p.Text, bg, true)}
			} else {
				tail = append([]string{"", theme.Paint(label, p.Dim, bg, false)}, command(p, r.Command, iw, bg)...)
			}
		}
	default:
		head = []string{theme.Paint("↑ ctxtra "+r.Version.String()+" is available", p.Detail, bg, true)}
		if !r.URL.Empty() {
			head = append(head, theme.Paint(r.URL.String(), p.Dim, bg, false))
		}
		head = append(head, "")
		if r.Command.Empty() {
			tail = []string{"", theme.Paint("ctxtra can't tell how it was installed:", p.Dim, bg, false),
				theme.Paint("upgrade it the way you installed it.", p.Text, bg, false)}
		} else {
			tail = append([]string{"", theme.Paint("Upgrade in your terminal:", p.Dim, bg, false)}, command(p, r.Command, iw, bg)...)
		}
		var bs []string
		if !r.Command.Empty() {
			bs = append(bs, p.Button("y", "Copy the command", true, bg))
		}
		if len(r.Notes.Lines()) > 0 {
			bs = append(bs, p.Button("n", "All notes", false, bg))
		}
		if len(bs) > 0 {
			tail = append(tail, "", strings.Join(bs, theme.Space(2, bg)))
		}
	}
	pad := 0
	if raised {
		pad = 2
	}
	var notes []string
	if r != nil {
		notes = s.notes.lines(r.Notes, iw)
		if len(r.Notes.Lines()) == 0 {
			notes = []string{"No notes are stored for this release."}
		}
		if room := h - pad - len(head) - len(tail); len(notes) > room {
			if room < 1 {
				notes = nil
			} else {
				notes = append(slices.Clone(notes[:room-1]), "… n shows all notes")
			}
		}
	}
	lines := head
	for _, l := range notes {
		lines = append(lines, theme.Paint(l, p.Sub, bg, false))
	}
	lines = append(lines, tail...)
	if raised {
		return p.Card(w, lines...)
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = theme.Row(w, bg, l)
	}
	return out
}

// noRelease says that there is no newer release, or why ctxtra doesn't
// know.
func (s *about) noRelease(p theme.Palette, bg color.Color) []string {
	switch s.data.Checks {
	case ChecksOff:
		return []string{theme.Paint("Release checks are off", p.Text, bg, true),
			theme.Paint("The config has check-releases: false.", p.Dim, bg, false)}
	case ChecksDev:
		return []string{theme.Paint("This build isn't a release", p.Text, bg, true),
			theme.Paint("It isn't compared with new releases.", p.Dim, bg, false)}
	}
	out := []string{theme.Paint("✓ ", p.Ok, bg, true) + theme.Paint("No newer release", p.Text, bg, true)}
	if c := s.data.Checked; !c.IsZero() {
		out = append(out, theme.Paint("checked "+ago(max(s.app.now().Sub(c), 0))+" ago", p.Dim, bg, false))
	} else {
		out = append(out, theme.Paint("not checked yet", p.Dim, bg, false))
	}
	return out
}

// starCardHeight is the height of the star and feedback card.
const starCardHeight = 12

func (s *about) starCard(p theme.Palette, w int) []string {
	r := p.Raised
	title, sub := "☆ Star ctxtra on GitHub", "It helps other people find it."
	if s.data.Star.Starred {
		title, sub = "★ You starred ctxtra on GitHub", "Thank you!"
	}
	star := p.Button("s", "Star on GitHub", false, r)
	if s.starring {
		star = theme.Paint("starring…", p.Sub, r, false)
	}
	if s.data.Star.Starred {
		star = ""
	}
	return p.Card(w,
		theme.Paint(title, p.Skill, r, true),
		theme.Paint(sub, p.Dim, r, false),
		"",
		star,
		"",
		theme.Paint("Feedback and bugs", p.Text, r, true),
		theme.Paint("Opens a GitHub issue with your version", p.Dim, r, false),
		theme.Paint("and OS filled in. Nothing else is sent.", p.Dim, r, false),
		"",
		p.Button("f", "Send feedback", false, r))
}

func (s *about) starRow(p theme.Palette, w int) string {
	bg := p.Bg
	text := "Star ctxtra on GitHub: it helps other people find it."
	if s.data.Star.Starred {
		text = "You starred ctxtra on GitHub. Thank you!"
	}
	return theme.Row(w, bg, theme.Paint("☆ ", p.Skill, bg, true), theme.Paint("s", p.Detail, bg, true), theme.Paint("  "+text, p.Sub, bg, false))
}

func (s *about) feedbackRow(p theme.Palette, w int) string {
	bg := p.Bg
	return theme.Row(w, bg, theme.Space(2, bg), theme.Paint("f", p.Detail, bg, true),
		theme.Paint("  Feedback: an issue with your version and OS, nothing else.", p.Sub, bg, false))
}

// command is the upgrade command, whole: wrapped at its spaces when it is
// wider than w.
func command(p theme.Palette, c Line, w int, bg color.Color) []string {
	var out []string
	for _, l := range theme.Wrap(c.String(), w) {
		out = append(out, theme.Paint(l, p.Text, bg, true))
	}
	return out
}

// wrapped keeps text wrapped to one width, so that each frame doesn't wrap
// it again.
type wrapped struct {
	w   int
	out []string
}

func (c *wrapped) lines(t Text, w int) []string {
	if c.out == nil || c.w != w {
		c.w, c.out = w, wrapText(t, w)
	}
	return c.out
}

// wrapText wraps each line of t to w cells, keeping its indent.
func wrapText(t Text, w int) []string {
	var out []string
	for _, l := range t.Lines() {
		body := strings.TrimLeft(l, " ")
		indent := min(len(l)-len(body), w/2)
		for _, part := range theme.Wrap(body, w-indent) {
			out = append(out, strings.Repeat(" ", indent)+part)
		}
	}
	return out
}

// notesDialog shows a release's notes, scrolled with the arrow keys.
type notesDialog struct {
	release *NewRelease
	top     int
	// page is the number of lines the last view showed.
	page  int
	notes wrapped
}

var (
	keyNotesPageUp   = key.NewBinding(key.WithKeys("pgup", "b"), key.WithHelp("pgup", "page up"))
	keyNotesPageDown = key.NewBinding(key.WithKeys("pgdown", "space"), key.WithHelp("pgdn", "page down"))
	keyNotesScroll   = key.NewBinding(key.WithKeys("up", "down"), key.WithHelp("↑↓", "scroll"))
)

func (d *notesDialog) Title() string       { return "ctxtra " + d.release.Version.String() }
func (d *notesDialog) Width(w int) int     { return min(w-8, 96) }
func (d *notesDialog) Keys() []key.Binding { return []key.Binding{keyNotesScroll, keyNotesPageDown} }

func (d *notesDialog) Update(msg tea.Msg) (tea.Cmd, bool) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil, false
	}
	page := max(d.page, 1)
	switch {
	case key.Matches(k, keyDown):
		d.top++
	case key.Matches(k, keyUp):
		d.top--
	case key.Matches(k, keyNotesPageDown):
		d.top += page
	case key.Matches(k, keyNotesPageUp):
		d.top -= page
	default:
		return nil, false
	}
	d.top = max(d.top, 0)
	return nil, true
}

func (d *notesDialog) View(p theme.Palette, w, h int) []string {
	bg := p.Panel
	if d.notes.out == nil || d.notes.w != w {
		d.notes = wrapped{w, wrapText(d.release.Notes, w)}
		if !d.release.URL.Empty() {
			d.notes.out = append(d.notes.out, "", d.release.URL.String())
		}
	}
	lines := d.notes.out
	// The last line says where the view is.
	d.page = max(h-1, 1)
	d.top = min(d.top, max(len(lines)-d.page, 0))
	end := min(d.top+d.page, len(lines))
	var out []string
	for _, l := range lines[d.top:end] {
		out = append(out, theme.Row(w, bg, theme.Paint(l, p.Text, bg, false)))
	}
	where := "all of the notes"
	if len(lines) > d.page {
		where = "lines " + strconv.Itoa(d.top+1) + "–" + strconv.Itoa(end) + " of " + strconv.Itoa(len(lines))
	}
	return append(out, theme.Row(w, bg, theme.Paint(where, p.Dim, bg, false)))
}

// glyphs are the big wordmark's letters, 8 rows each: # is a filled cell.
var glyphs = map[rune][]string{
	'c': {".....", ".....", ".####", "##...", "##...", "##...", ".####", "....."},
	't': {".##..", ".##..", "#####", ".##..", ".##..", ".##..", "..###", "....."},
	'x': {"......", "......", "##..##", ".####.", "..##..", ".####.", "##..##", "......"},
	'r': {"......", "......", "##.###", "###...", "##....", "##....", "##....", "......"},
	'a': {"......", "......", ".####.", "....##", ".#####", "##..##", ".#####", "......"},
	'_': {".....", ".....", ".....", ".....", ".....", ".....", ".....", "#####"},
}

// bigMark is the ctxtra_ wordmark in half blocks, 4 lines: ctx in the
// violet to cyan gradient, a cyan underscore.
func bigMark(p theme.Palette, bg color.Color) []string {
	const rows = 8
	type cell struct {
		on bool
		c  color.Color
	}
	word := []rune("ctxtra_")
	var grad []color.Color
	if !p.Plain {
		grad = lipgloss.Blend1D(19, p.Accent, p.Info)
	}
	grid := make([][]cell, rows)
	col := 0
	for i, r := range word {
		g := glyphs[r]
		for x := range len(g[0]) {
			c := p.Text
			switch {
			case p.Plain:
			case i < 3:
				c = grad[min(col, len(grad)-1)]
			case r == '_':
				c = p.Info
			}
			for y := range rows {
				grid[y] = append(grid[y], cell{g[y][x] == '#', c})
			}
			col++
		}
		for y := range rows {
			grid[y] = append(grid[y], cell{})
		}
		col++
	}
	var out []string
	for y := 0; y < rows; y += 2 {
		var b strings.Builder
		for x := range grid[y] {
			top, bot := grid[y][x], grid[y+1][x]
			switch {
			case top.on && bot.on:
				b.WriteString(theme.Paint("█", top.c, bg, false))
			case top.on:
				b.WriteString(theme.Paint("▀", top.c, bg, false))
			case bot.on:
				b.WriteString(theme.Paint("▄", bot.c, bg, false))
			default:
				b.WriteString(theme.Space(1, bg))
			}
		}
		out = append(out, b.String())
	}
	return out
}
