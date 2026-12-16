package tui

import (
	"fmt"
	"image/color"
	"strconv"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// SourceOffer is what a source offers: its skills.
type SourceOffer struct {
	Skills []OfferedSkill
	// Notes say why a skill takes no name or what is wrong with one, in
	// the order source skills prints them.
	Notes []OfferNote
}

// OfferedSkill is a skill that a binding can name.
type OfferedSkill struct {
	Name Line
	// Description is the description of its SKILL.md, on one line.
	Description Line
}

// OfferNote is a notice, a warning or an error about a source's skills.
type OfferNote struct {
	Severity Severity
	Text     Line
}

// offerMsg is the end of the read of d's source.
type offerMsg struct {
	d     *offerDialog
	offer *SourceOffer
	err   error
}

// offerDialog lists what a source offers, in a list that scrolls.
type offerDialog struct {
	name    string
	src     Source
	loading bool
	offer   *SourceOffer
	err     error
	// off is the first row shown, page the rows at the last draw.
	off, page int
	// rows are the list wrapped at width rowsW: a large source isn't
	// wrapped again on each draw.
	rows  []offerRow
	rowsW int
}

// offerRow is a row of the list before it is painted: only the rows in
// view are. A row with lead has two parts: a skill's name in a column
// leadW cells wide, a note's glyph, or the heading.
type offerRow struct {
	lead, text string
	leadW      int
	two, bold  bool
	leadFG, fg role
}

// role is a color of the palette.
type role int

const (
	roleText role = iota
	roleSub
	roleDim
	roleDetail
	roleSkill
	roleWarn
	roleErr
)

func (r role) of(p theme.Palette) color.Color {
	return [...]color.Color{p.Text, p.Sub, p.Dim, p.Detail, p.Skill, p.Warn, p.Err}[r]
}

func (r offerRow) paint(p theme.Palette, w int) string {
	c := p.Panel
	if !r.two {
		if r.text == "" {
			return theme.Space(w, c)
		}
		return theme.Row(w, c, theme.Paint(r.text, r.fg.of(p), c, r.bold))
	}
	lead := theme.Paint(r.lead, r.leadFG.of(p), c, true)
	if r.leadW > 0 {
		lead = theme.Fit(lead, r.leadW, c)
	}
	return theme.Row(w, c, lead, theme.Paint(r.text, r.fg.of(p), c, r.bold))
}

func (d *offerDialog) Title() string   { return "Skills · " + d.name }
func (d *offerDialog) Width(w int) int { return min(w-12, 100) }
func (d *offerDialog) Keys() []key.Binding {
	return []key.Binding{keyReviewScroll, keyReviewPage}
}

func (d *offerDialog) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case offerMsg:
		if msg.d != d {
			return nil, false
		}
		d.loading, d.offer, d.err, d.off, d.rows = false, msg.offer, msg.err, 0, nil
		return nil, true
	case tea.KeyPressMsg:
		switch {
		case key.Matches(msg, keyUp):
			d.off--
		case key.Matches(msg, keyDown):
			d.off++
		case msg.String() == "pgup":
			d.off -= max(d.page-1, 1)
		case msg.String() == "pgdown" || msg.String() == "space":
			d.off += max(d.page-1, 1)
		default:
			return nil, false
		}
		return nil, true
	}
	return nil, false
}

func (d *offerDialog) View(p theme.Palette, w, h int) []string {
	c := p.Panel
	if d.rows == nil || d.rowsW != w {
		d.rows, d.rowsW = d.layout(w), w
	}
	rows := d.rows
	start, end := 0, len(rows)
	var where string
	if len(rows) > h {
		page := max(h-2, 1)
		d.page = page
		d.off = max(min(d.off, len(rows)-page), 0)
		start, end = d.off, min(d.off+page, len(rows))
		where = theme.Paint(fmt.Sprintf("rows %d–%d of %d", start+1, end, len(rows)), p.Dim, c, false)
	}
	out := make([]string, 0, end-start+2)
	for _, r := range rows[start:end] {
		out = append(out, r.paint(p, w))
	}
	if where != "" {
		out = append(out, theme.Space(w, c), theme.Row(w, c, where))
	}
	return out
}

// layout is every row of the list at width w.
func (d *offerDialog) layout(w int) []offerRow {
	var out []offerRow
	para := func(s string, fg role) {
		for _, l := range wrapCells(s, w) {
			out = append(out, offerRow{text: l, fg: fg})
		}
	}
	from := "At the accepted commit " + d.src.Accepted.String() + "."
	if d.src.Dir {
		from = "Read live from " + d.src.Location.String() + "."
	}
	para(from, roleDim)
	out = append(out, offerRow{})
	switch {
	case d.loading:
		para("Reading its skills…", roleDim)
	case d.err != nil:
		para("✕ Can't read its skills: "+NewLine(d.err.Error()).String(), roleErr)
	default:
		out = append(out, d.skillRows(w)...)
	}
	return out
}

// skillRows are the section of the skills: its heading, each skill's name
// beside its description, and the notes under them.
func (d *offerDialog) skillRows(w int) []offerRow {
	skills := d.offer.Skills
	out := []offerRow{{two: true, lead: "Skills", text: "  " + strconv.Itoa(len(skills)), bold: true, leadFG: roleText, fg: roleDetail}}
	if len(skills) == 0 {
		for _, l := range wrapCells(d.name+" offers no skills.", w) {
			out = append(out, offerRow{text: l, fg: roleSub})
		}
	}
	nw := 0
	for _, sk := range skills {
		nw = max(nw, theme.Width(sk.Name.String()))
	}
	nw = min(nw, max(w/3, 12))
	for _, sk := range skills {
		names := wrapCells(sk.Name.String(), nw)
		desc, fg := sk.Description.String(), roleSub
		if desc == "" {
			desc, fg = "no description", roleDim
		}
		descs := wrapCells(desc, max(w-nw-2, 1))
		for i := range max(len(names), len(descs)) {
			r := offerRow{two: true, leadW: nw + 2, leadFG: roleSkill, fg: fg}
			if i < len(names) {
				r.lead = names[i]
			}
			if i < len(descs) {
				r.text = descs[i]
			}
			out = append(out, r)
		}
	}
	if len(d.offer.Notes) > 0 {
		out = append(out, offerRow{})
	}
	for _, n := range d.offer.Notes {
		glyph, fg := "· ", roleSub
		switch n.Severity {
		case Warning:
			glyph, fg = "⚠ ", roleWarn
		case Error:
			glyph, fg = "✕ ", roleErr
		}
		for i, l := range wrapCells(n.Text.String(), w-2) {
			if i > 0 {
				glyph = "  "
			}
			out = append(out, offerRow{two: true, lead: glyph, text: l, leadFG: fg, fg: fg})
		}
	}
	return out
}
