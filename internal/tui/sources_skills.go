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
		d.loading, d.offer, d.err, d.off = false, msg.offer, msg.err, 0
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
	var out []string
	para := func(s string, fg color.Color) {
		for _, l := range wrapCells(s, w) {
			out = append(out, theme.Row(w, c, theme.Paint(l, fg, c, false)))
		}
	}
	from := "At the accepted commit " + d.src.Accepted.String() + "."
	if d.src.Dir {
		from = "Read live from " + d.src.Location.String() + "."
	}
	para(from, p.Dim)
	out = append(out, theme.Space(w, c))
	switch {
	case d.loading:
		para("Reading its skills…", p.Dim)
	case d.err != nil:
		para("✕ Can't read its skills: "+NewLine(d.err.Error()).String(), p.Err)
	default:
		out = append(out, d.skillRows(p, w)...)
	}
	if len(out) <= h {
		return out
	}
	page := max(h-2, 1)
	d.page = page
	d.off = max(min(d.off, len(out)-page), 0)
	end := min(d.off+page, len(out))
	where := theme.Paint(fmt.Sprintf("rows %d–%d of %d", d.off+1, end, len(out)), p.Dim, c, false)
	return append(out[d.off:end:end], theme.Space(w, c), theme.Row(w, c, where))
}

// skillRows are the section of the skills: its heading, each skill's name
// beside its description, and the notes under them.
func (d *offerDialog) skillRows(p theme.Palette, w int) []string {
	c := p.Panel
	skills := d.offer.Skills
	out := []string{theme.Row(w, c, theme.Paint("Skills", p.Text, c, true), theme.Paint("  "+strconv.Itoa(len(skills)), p.Detail, c, true))}
	if len(skills) == 0 {
		for _, l := range wrapCells(d.name+" offers no skills.", w) {
			out = append(out, theme.Row(w, c, theme.Paint(l, p.Sub, c, false)))
		}
	}
	nw := 0
	for _, sk := range skills {
		nw = max(nw, theme.Width(sk.Name.String()))
	}
	nw = min(nw, max(w/3, 12))
	for _, sk := range skills {
		names := wrapCells(sk.Name.String(), nw)
		desc, fg := sk.Description.String(), p.Sub
		if desc == "" {
			desc, fg = "no description", p.Dim
		}
		descs := wrapCells(desc, max(w-nw-2, 1))
		for i := range max(len(names), len(descs)) {
			name, text := "", ""
			if i < len(names) {
				name = names[i]
			}
			if i < len(descs) {
				text = descs[i]
			}
			out = append(out, theme.Row(w, c, theme.Fit(theme.Paint(name, p.Skill, c, true), nw+2, c), theme.Paint(text, fg, c, false)))
		}
	}
	if len(d.offer.Notes) > 0 {
		out = append(out, theme.Space(w, c))
	}
	for _, n := range d.offer.Notes {
		glyph, fg := "· ", p.Sub
		switch n.Severity {
		case Warning:
			glyph, fg = "⚠ ", p.Warn
		case Error:
			glyph, fg = "✕ ", p.Err
		}
		for i, l := range wrapCells(n.Text.String(), w-2) {
			if i > 0 {
				glyph = "  "
			}
			out = append(out, theme.Row(w, c, theme.Paint(glyph, fg, c, true), theme.Paint(l, fg, c, false)))
		}
	}
	return out
}
