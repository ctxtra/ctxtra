package tui

import (
	"context"
	"image/color"
	"strconv"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// AboutBackend stars ctxtra and opens feedback, for Home.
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

// AboutData is about ctxtra itself: its version, a newer release and the
// GitHub star, for Home.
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
	// Command upgrades this ctxtra through its package manager; empty when
	// the install method is unknown or its command is ctxtra's own.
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

var (
	keyCopy     = key.NewBinding(key.WithKeys("y"), key.WithHelp("y", "copy the command"))
	keyNotes    = key.NewBinding(key.WithKeys("r"), key.WithHelp("r", "release notes"))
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

// The results of the star and feedback actions.
type (
	starDoneMsg struct {
		res Starred
		err error
	}
	starAnsweredMsg struct{ err error }
	feedbackDoneMsg struct{ err error }
	starCheckedMsg  struct{ starred bool }
)

func (a *app) star() tea.Cmd {
	b, ctx := a.backend, a.ctx
	return a.write("starring ctxtra", func() tea.Msg {
		res, err := b.Star(ctx)
		return starDoneMsg{res, err}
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
