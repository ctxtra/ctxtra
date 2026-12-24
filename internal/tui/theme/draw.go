package theme

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// Paint styles s; a nil color leaves that color as it is.
func Paint(s string, fg, bg color.Color, bold bool) string {
	if s == "" {
		return ""
	}
	st := lipgloss.NewStyle().Bold(bold)
	if fg != nil {
		st = st.Foreground(fg)
	}
	if bg != nil {
		st = st.Background(bg)
	}
	return st.Render(s)
}

// Reverse is s in reverse video, without its own styles: the selection of
// the plain palette.
func Reverse(s string) string { return lipgloss.NewStyle().Reverse(true).Render(ansi.Strip(s)) }

// Width is the number of cells s takes.
func Width(s string) int { return lipgloss.Width(s) }

// Repeat is s n times, "" for n below 1.
func Repeat(s string, n int) string {
	if n <= 0 {
		return ""
	}
	return strings.Repeat(s, n)
}

// Space is n cells of bg.
func Space(n int, bg color.Color) string { return Paint(Repeat(" ", n), nil, bg, false) }

// Fit cuts s with an ellipsis or pads it with bg to w cells.
func Fit(s string, w int, bg color.Color) string {
	if w <= 0 {
		return ""
	}
	if Width(s) > w {
		s = ansi.Truncate(s, w, "…")
	}
	return s + Space(w-Width(s), bg)
}

// Row joins parts into one line of w cells.
func Row(w int, bg color.Color, parts ...string) string { return Fit(strings.Join(parts, ""), w, bg) }

// Split puts left at the start and right at the end of a line of w cells;
// right is left out when both don't fit.
func Split(left, right string, w int, bg color.Color) string {
	gap := w - Width(left) - Width(right)
	if gap < 1 {
		return Fit(left, w, bg)
	}
	return left + Space(gap, bg) + right
}

// Center puts s in the middle of a line of w cells.
func Center(s string, w int, bg color.Color) string {
	left := max((w-Width(s))/2, 0)
	return Fit(Space(left, bg)+s, w, bg)
}

// Block makes ls exactly h lines of w cells.
func Block(ls []string, w, h int, bg color.Color) []string {
	out := make([]string, max(h, 0))
	for i := range out {
		l := ""
		if i < len(ls) {
			l = ls[i]
		}
		out[i] = Fit(l, w, bg)
	}
	return out
}

// Indent puts margins of bg around each line.
func Indent(ls []string, left, right int, bg color.Color) []string {
	out := make([]string, len(ls))
	for i, l := range ls {
		out[i] = Space(left, bg) + l + Space(right, bg)
	}
	return out
}

// HJoin puts blocks side by side; each column is as wide as its widest line.
func HJoin(cols ...[]string) []string {
	n := 0
	for _, c := range cols {
		n = max(n, len(c))
	}
	out := make([]string, n)
	for _, c := range cols {
		cw := 0
		for _, l := range c {
			cw = max(cw, Width(l))
		}
		for i := range out {
			l := ""
			if i < len(c) {
				l = c[i]
			}
			out[i] += Fit(l, cw, nil)
		}
	}
	return out
}

// Overlay puts box over base with its top left corner at x, y.
func Overlay(base, box []string, x, y int, bg color.Color) []string {
	out := append([]string(nil), base...)
	for i, l := range box {
		if y+i < 0 || y+i >= len(out) {
			continue
		}
		b := out[y+i]
		// The part of the box outside the row is cut off.
		bw := Width(b)
		if x < 0 {
			l = ansi.TruncateLeft(l, -x, "")
		}
		l = ansi.Truncate(l, max(bw-max(x, 0), 0), "")
		x := min(max(x, 0), bw)
		// A wide character cut at either edge becomes spaces on bg, so the
		// row keeps its width.
		left := ansi.Truncate(b, x, "")
		rw := bw - x - Width(l)
		right := ansi.TruncateLeft(b, x+Width(l), "")
		for cut := x + Width(l) + 1; Width(right) > rw; cut++ {
			right = ansi.TruncateLeft(b, cut, "")
		}
		out[y+i] = left + Space(x-Width(left), bg) + l + Space(rw-Width(right), bg) + right
	}
	return out
}

// Wrap breaks plain text into lines of at most w cells, at spaces where it
// can. It never drops text. Lines are at least 2 cells, the width of a wide
// character.
func Wrap(s string, w int) []string {
	w = max(w, 2)
	var out []string
	cur := ""
	for _, word := range strings.Fields(s) {
		switch {
		case cur == "":
			cur = word
		case Width(cur)+1+Width(word) <= w:
			cur += " " + word
		default:
			out = append(out, cur)
			cur = word
		}
		for Width(cur) > w {
			out = append(out, ansi.Truncate(cur, w, ""))
			cur = ansi.TruncateLeft(cur, w, "")
		}
	}
	return append(out, cur)
}

// Mark is the ctxtra_ wordmark: ctx in the violet to cyan gradient and a
// cyan underscore.
func (p Palette) Mark(bg color.Color) string {
	if p.Plain {
		return Paint("ctxtra_", nil, nil, true)
	}
	g := lipgloss.Blend1D(3, p.Accent, p.Info)
	return Paint("c", g[0], bg, true) + Paint("t", g[1], bg, true) + Paint("x", g[2], bg, true) +
		Paint("tra", p.Text, bg, true) + Paint("_", p.Info, bg, true)
}

// Button is a key and what it does; the primary one is filled with the
// accent.
func (p Palette) Button(key, label string, primary bool, bg color.Color) string {
	s := " " + key + "  " + label + " "
	switch {
	case p.Plain && primary:
		return Reverse(s)
	case p.Plain:
		return "[" + key + "  " + label + "]"
	case primary:
		return Paint(s, p.OnAccent, p.Accent, true)
	}
	return Paint(s, p.Text, p.Chip, false)
}

// Card is lines on a raised surface, w cells wide.
func (p Palette) Card(w int, lines ...string) []string {
	r := p.Raised
	out := []string{Space(w, r)}
	for _, l := range lines {
		out = append(out, Space(2, r)+Fit(l, w-4, r)+Space(2, r))
	}
	return append(out, Space(w, r))
}

// Cell is one table cell; a nil color is the text color. More follows S
// in the dim color.
type Cell struct {
	S    string
	C    color.Color
	Bold bool
	More string
}

// Table is a header and zebra rows, w cells wide, with row sel marked. A
// column width of 0 takes the rest of the line. sel below 0 marks none.
func (p Palette) Table(w int, heads []string, widths []int, rows [][]Cell, sel int) []string {
	bg := p.Bg
	rest := w - 2
	for _, x := range widths {
		rest -= x
	}
	ws := make([]int, len(widths))
	for i, x := range widths {
		ws[i] = x
		if x == 0 {
			ws[i] = max(rest, 1)
		}
	}
	var out []string
	if heads != nil {
		hs := []string{Space(2, bg)}
		for i, h := range heads {
			hs = append(hs, Fit(Paint(h, p.Dim, bg, true), ws[i], bg))
		}
		out = append(out, Row(w, bg, hs...), Paint(Repeat("─", w), p.Faint, bg, false))
	}
	for i, r := range rows {
		b := bg
		if i%2 == 1 {
			b = p.Panel
		}
		bar := Space(2, b)
		if i == sel {
			b = p.Sel
			cursor := "▌ "
			if p.CursorHidden && !p.Plain {
				cursor = "  "
			}
			bar = Paint(cursor, p.Accent, b, true)
		}
		parts := []string{bar}
		for j, c := range r {
			if j >= len(ws) {
				break
			}
			fg := c.C
			if fg == nil {
				fg = p.Text
			}
			cell := Paint(c.S, fg, b, c.Bold)
			if c.More != "" {
				cell += Paint(c.More, p.Dim, b, false)
			}
			parts = append(parts, Fit(cell, ws[j]-1, b)+Space(1, b))
		}
		row := Row(w, b, parts...)
		if p.Plain && i == sel {
			row = Reverse(row)
		}
		out = append(out, row)
	}
	return out
}

// Frame draws a rounded border of edge around body, w×h cells with the
// border; outer is the background around the border and inner the fill.
// title, when given, sits in the top border.
func Frame(title string, body []string, w, h int, edge, outer, inner color.Color) []string {
	out := make([]string, 0, h)
	var b strings.Builder
	b.WriteString(Paint("╭─", edge, outer, false))
	x := 2
	if title != "" {
		b.WriteString(Space(1, outer) + title + Space(1, outer))
		x += Width(title) + 2
	}
	b.WriteString(Paint(Repeat("─", w-1-x), edge, outer, false))
	b.WriteString(Paint("╮", edge, outer, false))
	out = append(out, b.String())
	for _, l := range Block(body, w-4, h-2, inner) {
		out = append(out, Paint("│", edge, outer, false)+Space(1, inner)+l+Space(1, inner)+Paint("│", edge, outer, false))
	}
	return append(out, Paint("╰"+Repeat("─", w-2)+"╯", edge, outer, false))
}
