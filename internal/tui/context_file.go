package tui

import (
	"cmp"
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
	scroll
	entry   ContextEntry
	loading bool
	err     error
	file    FilePreview
	wrapped wrapped
}

func (d *contextFileDialog) Title() string { return d.entry.Name.String() }
func (*contextFileDialog) Width(w int) int { return w - 4 }
func (*contextFileDialog) Keys() []key.Binding {
	return []key.Binding{keyScrollLines, keyScrollHalf, keyScrollEnds}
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
		return nil, d.move(msg)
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
	if d.entry.Binding.Empty() {
		metadata = fmt.Sprintf("from %s · %s", d.entry.Source, size)
	}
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
	start, end := d.fit(len(lines), max(h-len(out)-1, 1))
	for _, l := range lines[start:end] {
		out = append(out, theme.Row(w, bg, theme.Paint(l, fg, bg, false)))
	}
	out = theme.Block(out, w, h-1, bg)
	where := cmp.Or(d.where("lines"), "all of the file")
	return append(out, theme.Row(w, bg, theme.Paint(where, p.Dim, bg, false)))
}
