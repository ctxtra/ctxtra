package tui

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// dialog is a box over the dimmed screen: a decision, or the key help. It
// has the keyboard while it is open; esc closes it. Dialogs are pointers, so
// that a close names the dialog it is for.
type dialog interface {
	Title() string
	// Width is the dialog's width, border included, on a screen w cells
	// wide.
	Width(w int) int
	// Update handles a message, and reports whether the dialog used it; the
	// shell handles the global keys it leaves. A dialog that is done returns
	// closeDialog with itself.
	Update(msg tea.Msg) (tea.Cmd, bool)
	// View draws the content, w cells wide and at most h lines.
	View(p theme.Palette, w, h int) []string
	// Keys are the dialog's keys for the key bar, esc aside.
	Keys() []key.Binding
}

// closer is a dialog that has something to stop when esc closes it, such
// as a fetch.
type closer interface {
	Close() tea.Cmd
}

// openDialogMsg opens d; then runs once d is open, so that what it
// starts reaches d.
type openDialogMsg struct {
	d    dialog
	then tea.Cmd
}

type closeDialogMsg struct{ d dialog }

// openDialog opens d over the screen.
func openDialog(d dialog) tea.Cmd { return openDialogThen(d, nil) }

// openDialogThen opens d and then runs then.
func openDialogThen(d dialog, then tea.Cmd) tea.Cmd {
	return func() tea.Msg { return openDialogMsg{d, then} }
}

// closeDialog closes d, if it is still open on top.
func closeDialog(d dialog) tea.Cmd { return func() tea.Msg { return closeDialogMsg{d} } }

// drawDialog draws d over base, a screen of w×h cells drawn with p.Under():
// a box with the accent border, centered, with a shadow to the right and
// below.
func drawDialog(p theme.Palette, base []string, d dialog, w, h int) []string {
	under := p.Under()
	dw := min(d.Width(w), w-4)
	iw := dw - 4
	inner := p.Panel
	// At most h-7 rows: the box, its border and its shadow end above the
	// key bar.
	content := d.View(p, iw, h-7)
	dh := len(content) + 2
	title := theme.Paint(d.Title(), p.Accent, under.Bg, true)
	box := theme.Frame(title, content, dw, dh, p.Accent, under.Bg, inner)
	shadow := p.Shadow()
	for i := range box {
		if i == 0 {
			box[i] += theme.Space(2, under.Bg)
		} else {
			box[i] += theme.Paint("  ", nil, shadow, false)
		}
	}
	box = append(box, theme.Space(2, under.Bg)+theme.Paint(theme.Repeat(" ", dw), nil, shadow, false))
	if p.Plain {
		// No shadow without colors: a blank edge keeps the box apart from
		// the screen.
		for i := range box {
			box[i] = theme.Fit(box[i], dw+2, nil)
		}
	}
	return theme.Overlay(base, box, (w-dw)/2, max((h-dh)/2, 1), under.Bg)
}

// buttons puts the dialog's buttons at the right end of a line w cells
// wide.
func buttons(p theme.Palette, w int, bs ...string) string {
	s := ""
	for i, b := range bs {
		if i > 0 {
			s += theme.Space(2, p.Panel)
		}
		s += b
	}
	return theme.Split("", s, w, p.Panel)
}

// finishing is what the app shows after a quit while writes run.
type finishing struct{ app *app }

func (*finishing) Title() string                  { return "Quitting" }
func (*finishing) Width(w int) int                { return min(w-12, 72) }
func (*finishing) Update(tea.Msg) (tea.Cmd, bool) { return nil, false }
func (*finishing) Keys() []key.Binding            { return nil }

func (f *finishing) View(p theme.Palette, w, _ int) []string {
	bg := p.Panel
	var out []string
	for _, l := range theme.Wrap(fmt.Sprintf("ctxtra quits when this ends, or in %d seconds at most:", int(quitWait/time.Second)), w) {
		out = append(out, theme.Row(w, bg, theme.Paint(l, p.Text, bg, false)))
	}
	ids := slices.Sorted(maps.Keys(f.app.writes))
	for _, id := range ids {
		for _, l := range theme.Wrap(f.app.writes[id]+"…", w-2) {
			out = append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Paint(l, p.Sub, bg, false)))
		}
	}
	return out
}
