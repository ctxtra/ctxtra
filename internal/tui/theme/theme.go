// Package theme is the look of ctxtra's TUI: the palette of ctxtra.dev and
// the helpers that draw text, rows, tables, buttons and boxes with it.
//
// Every helper returns whole lines with their background painted, so a
// painted screen has no holes. With the plain palette (NO_COLOR) nothing is
// colored and the selected row is in reverse video.
package theme

import (
	"image/color"

	"charm.land/lipgloss/v2"
)

// Palette names color roles, not hues.
type Palette struct {
	// Surfaces: the screen, the menu and zebra rows, cards, wells and chips.
	Bg, Panel, Raised, Sunken, Chip color.Color
	// Sel is the tint of the selected row and menu item.
	Sel color.Color
	// Text, from strongest to faintest; Faint is also the color of rules.
	Text, Sub, Dim, Faint color.Color
	// Accent is the violet of the few things that lead: the selected item,
	// the focused part, the main button, and instructions. Detail is the
	// website's dark teal of everything secondary: borders, keys, counts
	// and symbols.
	Accent, Detail color.Color
	// Skill is the cyan of skills, Server the lime of MCP servers.
	Skill, Server color.Color
	// Gradient is the wordmark's violet, cyan and lime, as on ctxtra.dev.
	// MarkText is the wordmark's plain letters, and MarkCursor its
	// cursor.
	Gradient             [3]color.Color
	MarkText, MarkCursor color.Color
	// States.
	Warn, Err, Ok, Info color.Color
	// Diff backgrounds, and text on an accent background.
	AddBg, DelBg, OnAccent color.Color
	// Scrim is what the screen under a dialog is darkened toward, by
	// scrim.
	Scrim color.Color
	scrim float64
	// Plain is set for NO_COLOR: every color is nil.
	Plain bool
	// CursorHidden hides selection bars during the focused pane's blink.
	CursorHidden bool
}

func hex(s string) color.Color { return lipgloss.Color(s) }

// Dark is the palette of ctxtra.dev's homepage: its stone grays, its dark
// teal for details, and violet for a few accents.
func Dark() Palette {
	return Palette{
		Bg: hex("#1A1918"), Panel: hex("#201F1E"), Raised: hex("#2A2927"), Sunken: hex("#151413"), Chip: hex("#3B3835"),
		Sel:  hex("#312B3C"),
		Text: hex("#E7E5E4"), Sub: hex("#B0ABA4"), Dim: hex("#85807A"), Faint: hex("#33312E"),
		Accent: hex("#A78BFA"), Detail: hex("#4F978A"),
		Skill: hex("#67E8F9"), Server: hex("#BEF264"),
		Gradient: [3]color.Color{hex("#A78BFA"), hex("#22D3EE"), hex("#A3E635")},
		MarkText: hex("#E6EDF3"), MarkCursor: hex("#22D3EE"),
		Warn: hex("#FCD34D"), Err: hex("#F87171"), Ok: hex("#4ADE80"), Info: hex("#22D3EE"),
		AddBg: hex("#1C2A20"), DelBg: hex("#2E1D1C"), OnAccent: hex("#1A1918"),
		Scrim: hex("#000000"), scrim: 0.35,
	}
}

// Light is the palette of ctxtra.dev's light docs theme.
func Light() Palette {
	return Palette{
		Bg: hex("#FCFBFA"), Panel: hex("#F7F6F4"), Raised: hex("#F0EEEB"), Sunken: hex("#FFFFFF"), Chip: hex("#E7E5E4"),
		Sel:  hex("#EDE9FE"),
		Text: hex("#292524"), Sub: hex("#57534E"), Dim: hex("#78716C"), Faint: hex("#E2DFDC"),
		Accent: hex("#7C3AED"), Detail: hex("#2E7D72"),
		Skill: hex("#0E7490"), Server: hex("#4D7C0F"),
		Gradient: [3]color.Color{hex("#7C3AED"), hex("#0E7490"), hex("#4D7C0F")},
		MarkText: hex("#1F2328"), MarkCursor: hex("#0E7490"),
		Warn: hex("#B45309"), Err: hex("#DC2626"), Ok: hex("#15803D"), Info: hex("#0891B2"),
		AddBg: hex("#E8F3E4"), DelBg: hex("#FBE9E6"), OnAccent: hex("#FFFFFF"),
		Scrim: hex("#1C1917"), scrim: 0.1,
	}
}

// Plain has no colors, for NO_COLOR.
func Plain() Palette { return Palette{Plain: true} }

// Instruction is the color of instructions: the accent, as on the website.
func (p Palette) Instruction() color.Color { return p.Accent }

// Under is the palette of a screen under a dialog: its surfaces darkened
// toward Scrim, and its text and colors faded into them, so that they keep
// their hue but don't compete with the dialog.
func (p Palette) Under() Palette {
	if p.Plain {
		return p
	}
	q := p
	for _, c := range []*color.Color{&q.Bg, &q.Panel, &q.Raised, &q.Sunken, &q.Chip, &q.Sel, &q.AddBg, &q.DelBg} {
		*c = mix(*c, p.Scrim, p.scrim)
	}
	for _, c := range []*color.Color{&q.Text, &q.Sub, &q.Dim, &q.Faint, &q.Accent, &q.Detail, &q.Skill, &q.Server, &q.Warn, &q.Err, &q.Ok, &q.Info, &q.Gradient[0], &q.Gradient[1], &q.Gradient[2], &q.MarkText, &q.MarkCursor} {
		*c = mix(*c, q.Bg, 0.6)
	}
	q.OnAccent = q.Bg
	return q
}

// Shadow is the color of a dialog's shadow on the dimmed screen.
func (p Palette) Shadow() color.Color {
	if p.Plain {
		return nil
	}
	return mix(p.Under().Bg, p.Scrim, p.scrim)
}

// mix is a with t of b mixed in. It counts in integers, so that every
// platform gets the same colors.
// GradientAt is the wordmark's gradient at t, from 0 to 1, as an SVG
// linear gradient with its stops at 0, 0.5 and 1 draws it.
func (p Palette) GradientAt(t float64) color.Color {
	t = max(0, min(t, 1))
	if t < 0.5 {
		return mix(p.Gradient[0], p.Gradient[1], t*2)
	}
	return mix(p.Gradient[1], p.Gradient[2], t*2-1)
}

// Mix is a blended with b by t, from 0 (a) to 1 (b).
func Mix(a, b color.Color, t float64) color.Color { return mix(a, b, t) }

func mix(a, b color.Color, t float64) color.Color {
	ar, ag, ab, _ := a.RGBA()
	br, bg, bb, _ := b.RGBA()
	k := uint32(t * 1000)
	c := func(x, y uint32) uint8 { return uint8((x>>8*(1000-k) + y>>8*k) / 1000) }
	return color.RGBA{c(ar, br), c(ag, bg), c(ab, bb), 255}
}
