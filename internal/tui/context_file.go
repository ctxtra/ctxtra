package tui

import (
	"fmt"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

type contextFileMsg struct {
	d    *contextFileDialog
	file FilePreview
	err  error
}

type contextFileDialog struct {
	entry             ContextEntry
	loading           bool
	err               error
	file              FilePreview
	wrapped           wrapped
	top, page, bottom int
}

func (d *contextFileDialog) Title() string { return d.entry.Name.String() }
func (*contextFileDialog) Width(w int) int { return w - 4 }
func (*contextFileDialog) Keys() []key.Binding {
	return []key.Binding{
		key.NewBinding(key.WithKeys("up", "down", "j", "k"), key.WithHelp("↑↓/jk", "scroll")),
		key.NewBinding(key.WithKeys("pgup", "pgdown"), key.WithHelp("pgup/pgdn", "page")),
		key.NewBinding(key.WithKeys("g", "G"), key.WithHelp("g/G", "start/end")),
	}
}

func (d *contextFileDialog) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case contextFileMsg:
		if msg.d != d {
			return nil, false
		}
		d.loading, d.file, d.err = false, msg.file, msg.err
		d.wrapped = wrapped{}
		return nil, true
	case tea.KeyPressMsg:
		switch {
		case key.Matches(msg, keyUp):
			d.top--
		case key.Matches(msg, keyDown):
			d.top++
		case key.Matches(msg, keyPageUp):
			d.top -= max(d.page, 1)
		case key.Matches(msg, keyPageDown):
			d.top += max(d.page, 1)
		case msg.String() == "g":
			d.top = 0
		case msg.String() == "G":
			d.top = d.bottom
		default:
			return nil, false
		}
		d.top = max(0, min(d.top, d.bottom))
		return nil, true
	}
	return nil, false
}

func (d *contextFileDialog) View(p theme.Palette, w, h int) []string {
	bg := p.Panel
	size := "size unavailable"
	if d.loading {
		size = "reading size…"
	} else if d.err == nil {
		size = fmt.Sprintf("%d bytes", d.file.Bytes)
	}
	metadata := fmt.Sprintf("from %s · binding %s · %s", d.entry.Source, d.entry.Binding, size)
	var out []string
	for _, l := range theme.Wrap(metadata, w) {
		out = append(out, theme.Row(w, bg, theme.Paint(l, p.Sub, bg, false)))
	}
	out = append(out, theme.Space(w, bg))
	if d.wrapped.out == nil || d.wrapped.w != w {
		d.wrapped = wrapped{w: w}
		for _, l := range d.file.Text.Lines() {
			d.wrapped.out = append(d.wrapped.out, wrapCells(l, w)...)
		}
	}
	lines := d.wrapped.out
	if d.loading {
		lines = []string{"Reading file…"}
	}
	fg := p.Text
	if d.err != nil {
		lines = theme.Wrap("Can't read this file: "+NewLine(d.err.Error()).String(), w)
		fg = p.Err
	}
	d.page = max(h-len(out)-2, 1)
	d.bottom = max(len(lines)-d.page, 0)
	d.top = min(d.top, d.bottom)
	end := min(d.top+d.page, len(lines))
	for _, l := range lines[d.top:end] {
		out = append(out, theme.Row(w, bg, theme.Paint(l, fg, bg, false)))
	}
	out = theme.Block(out, w, h-2, bg)
	where := "all of the file"
	if len(lines) > d.page {
		where = fmt.Sprintf("lines %d–%d of %d", d.top+1, end, len(lines))
	}
	return append(out, theme.Row(w, bg, theme.Paint(where, p.Dim, bg, false)),
		theme.Row(w, bg, theme.Paint("↑↓/jk scroll · pgup/pgdn page · g/G start/end · esc close", p.Dim, bg, false)))
}
