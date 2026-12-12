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

// busier is a dialog that can be busy writing: then it takes no keys, and
// its key bar is empty.
type busier interface {
	Busy() bool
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
// a box with the teal border and the dialog's own key bar at its bottom,
// centered, with a shadow to the right and below. A dialog under the top
// one is drawn dimmed, without its keys.
func drawDialog(p theme.Palette, base []string, d dialog, w, h int, top bool) []string {
	under := p.Under()
	cp := p
	if !top {
		cp = under
	}
	dw := min(d.Width(w), w-4)
	iw := dw - 4
	inner := cp.Panel
	// At most h-7 rows: with the key bar, the border and the shadow, the box
	// keeps a row free above and below it.
	content := d.View(cp, iw, h-7)
	if _, quitting := d.(*finishing); !quitting {
		kb := theme.Space(iw, inner)
		if b, ok := d.(busier); top && (!ok || !b.Busy()) {
			kb = dialogKeyBar(cp, iw, d.Keys())
		}
		content = append(content, theme.Paint(theme.Repeat("─", iw), cp.Faint, inner, false), kb)
	}
	dh := len(content) + 2
	title := theme.Paint(d.Title(), cp.Detail, under.Bg, true)
	box := theme.Frame(title, content, dw, dh, cp.Detail, under.Bg, inner)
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

// dialogKeyBar is a dialog's keys and esc, w cells wide. When they don't
// fit, the last keys before esc give way: the dialog's buttons have them.
func dialogKeyBar(p theme.Palette, w int, ks []key.Binding) string {
	bg := p.Panel
	part := func(k key.Binding) string {
		h := k.Help()
		return theme.Paint(h.Key, p.Detail, bg, true) + theme.Paint(" "+h.Desc, p.Sub, bg, false)
	}
	esc := part(keyClose)
	gap := theme.Space(3, bg)
	s := ""
	for _, k := range ks {
		next := s + part(k) + gap
		if theme.Width(next)+theme.Width(esc) > w {
			break
		}
		s = next
	}
	return theme.Row(w, bg, s, esc)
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
