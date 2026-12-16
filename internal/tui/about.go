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
	"github.com/charmbracelet/x/ansi"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// AboutBackend is what About asks the backend for and does through it.
type AboutBackend interface {
	// CheckStar looks up an existing star through signed-in gh. It never
	// stars the repository, opens a browser or writes a file.
	CheckStar(ctx context.Context) (bool, error)
	// RecordStar records that the user starred ctxtra, as CheckStar found.
	RecordStar(ctx context.Context) error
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
	// OpenPage opens one of ctxtra's pages in the browser.
	OpenPage(ctx context.Context, page Page) error
	// SelfUpdate updates ctxtra to the latest release with the code of
	// ctxtra update, where AboutData.CanUpdate says it can. It returns the
	// version installed, empty when this ctxtra is the latest.
	SelfUpdate(ctx context.Context) (Line, error)
}

// Page is one of ctxtra's pages on the web.
type Page int

const (
	PageWebsite Page = iota
	PageGitHub
)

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
	// Release is the newer release that the last check found; nil for
	// none.
	Release *NewRelease
	// CanUpdate is set when the app updates this ctxtra itself, as for the
	// curl installer.
	CanUpdate bool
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
	// Command upgrades this ctxtra through its package manager; empty when
	// the install method is unknown or the app updates it itself.
	Command Line
}

// StarData is the GitHub star request.
type StarData struct {
	// Ask is set when About asks for a star: after real use, and not
	// answered.
	Ask bool
	// Starred is set once gh starred ctxtra, or found it starred.
	Starred bool
}

// Where to find ctxtra.
const (
	repoPage = "github.com/ctxtra/ctxtra"
	sitePage = "ctxtra.dev"
)

// newAbout is About: the version, a newer release and its update, a star
// and feedback.
func newAbout(a *app) Screen { return &about{app: a} }

// aboutAttention is a newer release.
func aboutAttention(s *Snapshot) []Item {
	if r := s.About.Release; r != nil {
		return []Item{{Screen: About, Title: NewLine("ctxtra " + r.Version.String() + " is available")}}
	}
	return nil
}

var (
	keyUpdate   = key.NewBinding(key.WithKeys("u"), key.WithHelp("u", "update"))
	keyCopy     = key.NewBinding(key.WithKeys("y"), key.WithHelp("y", "copy the command"))
	keyNotes    = key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "release notes"))
	keyStar     = key.NewBinding(key.WithKeys("s"), key.WithHelp("s", "star"))
	keyFeedback = key.NewBinding(key.WithKeys("f"), key.WithHelp("f", "feedback"))
	keyWebsite  = key.NewBinding(key.WithKeys("w"), key.WithHelp("w", "website"))
	keyGitHub   = key.NewBinding(key.WithKeys("g"), key.WithHelp("g", "GitHub"))
	keyUpdErr   = key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "the whole error"))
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

// The results of About's actions.
type (
	starDoneMsg struct {
		res Starred
		err error
	}
	starAnsweredMsg struct{ err error }
	feedbackDoneMsg struct{ err error }
	pageOpenedMsg   struct{ err error }
	starCheckedMsg  struct{ starred bool }
	starRecordedMsg struct{}
	selfUpdatedMsg  struct {
		version Line
		err     error
	}
)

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

// updateState is where About's update is.
type updateState int

const (
	updateNone updateState = iota
	updateRunning
	updateDone
	updateFailed
)

type about struct {
	app  *app
	data AboutData
	note note
	// starring is set while a star runs; checked once the existing star
	// was looked up in this run.
	starring, checked bool
	// update is the update's state, with the version it installed or why
	// it failed.
	update  updateState
	updated Line
	updErr  string
	notes   wrapped
	// errCut is set when the last view cut the update's error: e then
	// shows all of it.
	errCut bool
	// starFound is set once gh starred ctxtra or found it starred in this
	// run, also when ctxtra can't record that.
	starFound bool
	// markStart is when the wordmark's tick started, and markAt how long
	// it has run.
	markStart time.Time
	markAt    time.Duration
}

func (s *about) Load(snap *Snapshot) {
	s.data, s.notes = snap.About, wrapped{}
	if s.starFound {
		s.data.Star = StarData{Starred: true}
	}
}

// Refresh looks up an existing star once a run, in the background, so that
// About doesn't ask for one. The lookup isn't a write: quitting doesn't
// wait for it; recording what it found is.
func (s *about) Refresh() tea.Cmd {
	if s.checked || s.data.Star.Starred {
		return nil
	}
	s.checked = true
	b, ctx := s.app.backend, s.app.ctx
	return func() tea.Msg {
		starred, _ := b.CheckStar(ctx)
		return starCheckedMsg{starred}
	}
}

// canUpdate reports whether u updates ctxtra now.
func (s *about) canUpdate() bool {
	return s.data.Release != nil && s.data.CanUpdate && s.update != updateRunning && s.update != updateDone
}

func (s *about) Keys() []key.Binding {
	var ks []key.Binding
	if r := s.data.Release; r != nil {
		if s.canUpdate() {
			ks = append(ks, keyUpdate)
		}
		if s.update == updateFailed && s.errCut {
			ks = append(ks, keyUpdErr)
		}
		if !r.Command.Empty() {
			ks = append(ks, keyCopy)
		}
		if len(r.Notes.Lines()) > 0 {
			ks = append(ks, keyNotes)
		}
	}
	if !s.data.Star.Starred {
		ks = append(ks, keyStar)
		if s.data.Star.Ask {
			ks = append(ks, keyLater, keyNever)
		}
	}
	return append(ks, keyFeedback, keyWebsite, keyGitHub)
}

func (s *about) Status(p theme.Palette) (string, string) {
	if s.update == updateRunning {
		return "", theme.Paint("updating…", p.Dim, p.Bg, false)
	}
	return "", ""
}

func (s *about) Update(msg tea.Msg) (tea.Cmd, bool) {
	b, ctx := s.app.backend, s.app.ctx
	switch msg := msg.(type) {
	case starCheckedMsg:
		if !msg.starred {
			return nil, true
		}
		s.starFound, s.data.Star = true, StarData{Starred: true}
		return s.app.write("recording your star", func() tea.Msg {
			_ = b.RecordStar(ctx)
			return starRecordedMsg{}
		}), true
	case starRecordedMsg:
		return reload, true
	case starDoneMsg:
		s.starring, s.note = false, starNote(msg)
		if msg.err == nil && msg.res != StarOpened {
			s.starFound = true
		}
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
	case pageOpenedMsg:
		if msg.err != nil {
			s.note = note{"Can't open the browser: " + NewLine(msg.err.Error()).String(), true}
		}
		return nil, true
	case selfUpdatedMsg:
		s.update, s.updated, s.updErr = updateDone, msg.version, ""
		if msg.err != nil {
			s.update, s.updErr = updateFailed, NewLine(msg.err.Error()).String()
		}
		return nil, true
	case tea.KeyPressMsg:
		s.note = note{}
		return s.key(msg)
	}
	return nil, false
}

func (s *about) key(k tea.KeyPressMsg) (tea.Cmd, bool) {
	b, ctx := s.app.backend, s.app.ctx
	r := s.data.Release
	switch {
	case key.Matches(k, keyUpdate) && s.canUpdate():
		s.update = updateRunning
		return s.app.write("updating ctxtra", func() tea.Msg {
			v, err := b.SelfUpdate(ctx)
			return selfUpdatedMsg{v, err}
		}), true
	case key.Matches(k, keyUpdErr) && s.update == updateFailed && s.errCut:
		return openDialog(&textDialog{title: "Can't update ctxtra", lines: []string{s.updErr}}), true
	case key.Matches(k, keyCopy) && r != nil && !r.Command.Empty():
		s.note = note{"Sent to the clipboard. If your terminal doesn't take it, select the command above.", false}
		return tea.SetClipboard(r.Command.String()), true
	case key.Matches(k, keyNotes) && r != nil && len(r.Notes.Lines()) > 0:
		return openDialog(&notesDialog{release: r}), true
	case s.data.Star.Starred:
	case key.Matches(k, keyStar):
		if !s.starring {
			s.starring = true
			return s.app.write("starring ctxtra", func() tea.Msg {
				res, err := b.Star(ctx)
				return starDoneMsg{res, err}
			}), true
		}
		return nil, true
	case !s.data.Star.Ask:
	case key.Matches(k, keyLater):
		return s.app.write("saving star answer", func() tea.Msg { return starAnsweredMsg{b.StarLater(ctx)} }), true
	case key.Matches(k, keyNever):
		return s.app.write("saving star answer", func() tea.Msg { return starAnsweredMsg{b.StarNever(ctx)} }), true
	}
	switch {
	case key.Matches(k, keyFeedback):
		return func() tea.Msg { return feedbackDoneMsg{b.Feedback(ctx)} }, true
	case key.Matches(k, keyWebsite):
		return func() tea.Msg { return pageOpenedMsg{b.OpenPage(ctx, PageWebsite)} }, true
	case key.Matches(k, keyGitHub):
		return func() tea.Msg { return pageOpenedMsg{b.OpenPage(ctx, PageGitHub)} }, true
	}
	return nil, false
}

// markWidth is the width of the big wordmark and the gap after it.
const markWidth = 51

func (s *about) View(p theme.Palette, w, h int) []string {
	bg := p.Bg
	d := s.data
	var out []string
	mark := bigMark(p, bg, s.markAt)
	// The version and ctxtra's pages beside the wordmark when they fit
	// there; else below it.
	version := theme.Paint("ctxtra "+d.Version.String(), p.Text, bg, true)
	if w-markWidth >= theme.Width(repoPage) {
		info := []string{version, "", theme.Paint(sitePage, p.Detail, bg, false), theme.Paint(repoPage, p.Detail, bg, false)}
		out = theme.HJoin(theme.Block(mark, markWidth, 4, bg), theme.Block(info, w-markWidth, 4, bg))
	} else {
		out = theme.Block(mark, w, 4, bg)
		out = append(out, theme.Space(w, bg),
			theme.Row(w, bg, version, theme.Paint("   "+sitePage+"   "+repoPage, p.Detail, bg, false)))
	}
	out = append(out, theme.Space(w, bg))
	// The last two lines are for the result of an action.
	room := h - len(out) - 2
	star := s.starCard(p, (w-2)/2)
	// Cards side by side when they fit whole and the upgrade command fits a
	// card on one line.
	half := (w - 2) / 2
	if r := d.Release; half >= 44 && room >= len(star) && (r == nil || theme.Width(r.Command.String()) <= half-4) {
		rc := p.Raised
		upd := s.releaseCard(p, half, room, true)
		n := max(len(upd), len(star))
		out = append(out, theme.HJoin(theme.Block(upd, half, n, rc), theme.Block(nil, 2, n, bg), theme.Block(star, half, n, rc))...)
	} else {
		rows := s.starRows(p, w)
		out = append(out, s.releaseCard(p, w, room-len(rows)-1, false)...)
		out = append(out, theme.Space(w, bg))
		out = append(out, rows...)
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
	bg, iw, pad := p.Bg, w, 0
	if raised {
		bg, iw, pad = p.Raised, w-4, 2
	}
	r := s.data.Release
	var head, tail []string
	if r == nil {
		head = s.noRelease(p, bg)
	} else {
		head = []string{theme.Paint("↑ ctxtra "+r.Version.String()+" is available", p.Detail, bg, true)}
		if raised && !r.URL.Empty() {
			head = append(head, theme.Paint(r.URL.String(), p.Dim, bg, false))
		}
		if raised {
			head = append(head, "")
		}
		tail = s.upgrade(p, bg, iw, raised)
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
				notes = append(slices.Clone(notes[:room-1]), "… r shows all notes")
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

// upgrade is how to get the newer release, iw cells wide: the app's own
// update and its progress, or the package manager's command. Raised, on a
// card, it has buttons; flat, the key bar has the keys.
func (s *about) upgrade(p theme.Palette, bg color.Color, iw int, raised bool) []string {
	r := s.data.Release
	out := []string{""}
	para := func(text string, fg color.Color) {
		for _, l := range theme.Wrap(text, iw) {
			out = append(out, theme.Paint(l, fg, bg, false))
		}
	}
	var bs []string
	switch {
	case s.data.CanUpdate:
		switch s.update {
		case updateRunning:
			para("Updating ctxtra to "+r.Version.String()+"…", p.Sub)
		case updateDone:
			if s.updated.Empty() {
				para("✓ This ctxtra is the latest release.", p.Ok)
				break
			}
			para("✓ Updated to "+s.updated.String()+". The new version runs the next time ctxtra starts.", p.Ok)
		case updateFailed:
			// Two lines at most, so that the keys stay in view; e shows
			// the rest.
			lines := theme.Wrap("✕ Can't update: "+s.updErr, iw)
			s.errCut = len(lines) > 2
			if s.errCut {
				lines = []string{lines[0], ansi.Truncate(lines[1], iw-20, "") + "… e shows all of it"}
			}
			for _, l := range lines {
				out = append(out, theme.Paint(l, p.Err, bg, false))
			}
			bs = append(bs, p.Button("u", "Try again", true, bg))
		default:
			bs = append(bs, p.Button("u", "Update now", true, bg))
		}
	case r.Command.Empty():
		para("ctxtra can't tell how it was installed: upgrade it the way you installed it.", p.Text)
	default:
		label := "Upgrade in your terminal: "
		if !raised && theme.Width(label+r.Command.String()) <= iw {
			out = append(out, theme.Paint(label, p.Dim, bg, false)+theme.Paint(r.Command.String(), p.Text, bg, true))
		} else {
			out = append(out, theme.Paint(strings.TrimSuffix(label, " "), p.Dim, bg, false))
			out = append(out, command(p, r.Command, iw, bg)...)
		}
		bs = append(bs, p.Button("y", "Copy the command", true, bg))
	}
	if !raised {
		return out
	}
	if len(r.Notes.Lines()) > 0 {
		bs = append(bs, p.Button("r", "All notes", false, bg))
	}
	if len(bs) > 0 {
		out = append(out, "", strings.Join(bs, theme.Space(2, bg)))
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

// starCard is the star, unless ctxtra is starred, and feedback, on a card
// w cells wide.
func (s *about) starCard(p theme.Palette, w int) []string {
	r := p.Raised
	var lines []string
	if !s.data.Star.Starred {
		title, sub := "☆ Star ctxtra on GitHub", "It helps other people find it."
		if s.data.Star.Ask {
			title, sub = "☆ Is ctxtra useful to you?", "A star on GitHub helps others find it."
		}
		star := p.Button("s", "Star on GitHub", false, r)
		if s.starring {
			star = theme.Paint("starring…", p.Sub, r, false)
		}
		lines = append(lines, theme.Paint(title, p.Skill, r, true), theme.Paint(sub, p.Dim, r, false), "", star)
		if s.data.Star.Ask {
			lines = append(lines, "", hint(p, r, "n", "not now")+theme.Space(3, r)+hint(p, r, "x", "don't ask again"))
		}
		lines = append(lines, "")
	}
	return p.Card(w, append(lines,
		theme.Paint("Feedback and bugs", p.Text, r, true),
		theme.Paint("Opens a GitHub issue with your version", p.Dim, r, false),
		theme.Paint("and OS filled in. Nothing else is sent.", p.Dim, r, false),
		"",
		p.Button("f", "Send feedback", false, r))...)
}

// starRows are the star, unless ctxtra is starred, and feedback, flat on
// the screen.
func (s *about) starRows(p theme.Palette, w int) []string {
	bg := p.Bg
	var out []string
	if !s.data.Star.Starred {
		text := "Star ctxtra on GitHub: it helps other people find it."
		if s.data.Star.Ask {
			text = "Is ctxtra useful to you? A star on GitHub helps others find it."
		}
		star := theme.Paint("s", p.Detail, bg, true)
		if s.starring {
			star, text = " ", "starring…"
		}
		out = append(out, theme.Row(w, bg, theme.Paint("☆ ", p.Skill, bg, true), star, theme.Paint("  "+text, p.Sub, bg, false)))
		if s.data.Star.Ask {
			out = append(out, theme.Row(w, bg, theme.Space(5, bg), hint(p, bg, "n", "not now"), theme.Space(3, bg), hint(p, bg, "x", "don't ask again")))
		}
	}
	return append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Paint("f", p.Detail, bg, true),
		theme.Paint("  Feedback: an issue with your version and OS, nothing else.", p.Sub, bg, false)))
}

// hint is a key and what it does, beside what it is for.
func hint(p theme.Palette, bg color.Color, k, what string) string {
	return theme.Paint(k, p.Detail, bg, true) + theme.Paint(" "+what, p.Sub, bg, false)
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

// The wordmark animates as on ctxtra.dev's hero image: the x fades from the
// gradient to the plain color and back every markLoop, and the cursor
// blinks every markBlink. markTick is often enough for the fades.
const (
	markTick  = 100 * time.Millisecond
	markLoop  = 6 * time.Second
	markBlink = 1100 * time.Millisecond
)

// markTickMsg redraws the wordmark at its time.
type markTickMsg struct{ at time.Time }

func markTickCmd() tea.Cmd {
	return tea.Tick(markTick, func(t time.Time) tea.Msg { return markTickMsg{t} })
}

// tick moves the wordmark to the time of msg; the first tick starts it.
func (s *about) tick(msg markTickMsg) {
	if s.markStart.IsZero() {
		s.markStart = msg.at
	}
	s.markAt = msg.at.Sub(s.markStart)
}

// stopMark resets the wordmark, so that it starts again when About is
// shown again.
func (s *about) stopMark() { s.markStart, s.markAt = time.Time{}, 0 }

// xGradient is how much of the gradient the x has at d, from 1 to 0: the
// hero's opacity values 1;1;0;0;1 at key times 0;0.4;0.5;0.9;1.
func xGradient(d time.Duration) float64 {
	t := float64(d%markLoop) / float64(markLoop)
	switch {
	case t < 0.4:
		return 1
	case t < 0.5:
		return 1 - (t-0.4)/0.1
	case t < 0.9:
		return 0
	default:
		return (t - 0.9) / 0.1
	}
}

// cursorOn is whether the cursor shows at d: the first half of each blink.
func cursorOn(d time.Duration) bool { return d%markBlink < markBlink/2 }

// glyphs are the big wordmark's letters, 8 rows each: # is a filled cell.
var glyphs = map[rune][]string{
	'c': {".....", ".....", ".####", "##...", "##...", "##...", ".####", "....."},
	't': {".##..", ".##..", "#####", ".##..", ".##..", ".##..", "..###", "....."},
	'x': {"......", "......", "##..##", ".####.", "..##..", ".####.", "##..##", "......"},
	'r': {"......", "......", "##.###", "###...", "##....", "##....", "##....", "......"},
	'a': {"......", "......", ".####.", "....##", ".#####", "##..##", ".#####", "......"},
	'_': {".....", ".....", ".....", ".....", ".....", ".....", ".....", "#####"},
}

// bigMark is the ctxtra_ wordmark in half blocks, 4 lines, at d into its
// animation: ct in the gradient across the whole wordmark, tra in the plain
// color, the x blended between its gradient colors and the plain color, and
// a blinking cursor. Without colors it is plain and still.
func bigMark(p theme.Palette, bg color.Color, d time.Duration) []string {
	const rows = 8
	type cell struct {
		on bool
		c  color.Color
	}
	word := []rune("ctxtra_")
	width := len(word) - 1
	for _, r := range word {
		width += len(glyphs[r][0])
	}
	xg, cursor := xGradient(d), cursorOn(d)
	grid := make([][]cell, rows)
	col := 0
	for i, r := range word {
		g := glyphs[r]
		for x := range len(g[0]) {
			c, on := p.MarkText, true
			at := float64(col) / float64(width-1)
			switch {
			case p.Plain:
				c = p.Text
			case i < 2:
				c = p.GradientAt(at)
			case r == 'x':
				c = theme.Mix(p.MarkText, p.GradientAt(at), xg)
			case r == '_':
				c, on = p.MarkCursor, cursor
			}
			for y := range rows {
				grid[y] = append(grid[y], cell{on && g[y][x] == '#', c})
			}
			col++
		}
		if i < len(word)-1 {
			for y := range rows {
				grid[y] = append(grid[y], cell{})
			}
			col++
		}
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
