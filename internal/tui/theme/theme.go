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
	// Text, from strongest to faintest.
	Text, Sub, Dim, Faint color.Color
	// Accent is the violet of the selection bar, keys and instructions.
	Accent color.Color
	// Skill is the cyan of skills, Server the lime of MCP servers.
	Skill, Server color.Color
	// States.
	Warn, Err, Ok, Info color.Color
	// Diff backgrounds, and text on an accent background.
	AddBg, DelBg, OnAccent color.Color
	// Plain is set for NO_COLOR: every color is nil.
	Plain bool
}

func hex(s string) color.Color { return lipgloss.Color(s) }

// Dark is the palette of ctxtra.dev's homepage.
func Dark() Palette {
	return Palette{
		Bg: hex("#1A1918"), Panel: hex("#201F1E"), Raised: hex("#2A2927"), Sunken: hex("#151413"), Chip: hex("#3B3835"),
		Sel:  hex("#312B3C"),
		Text: hex("#F4F4F5"), Sub: hex("#B0ABA4"), Dim: hex("#85807A"), Faint: hex("#3B3835"),
		Accent: hex("#A78BFA"), Skill: hex("#67E8F9"), Server: hex("#BEF264"),
		Warn: hex("#FCD34D"), Err: hex("#F87171"), Ok: hex("#4ADE80"), Info: hex("#22D3EE"),
		AddBg: hex("#1C2A20"), DelBg: hex("#2E1D1C"), OnAccent: hex("#1A1918"),
	}
}

// Light is the palette of ctxtra.dev's light docs theme.
func Light() Palette {
	return Palette{
		Bg: hex("#FCFBFA"), Panel: hex("#F7F6F4"), Raised: hex("#F0EEEB"), Sunken: hex("#FFFFFF"), Chip: hex("#E7E5E4"),
		Sel:  hex("#EDE9FE"),
		Text: hex("#1C1917"), Sub: hex("#44403C"), Dim: hex("#78716C"), Faint: hex("#D6D3D1"),
		Accent: hex("#7C3AED"), Skill: hex("#0E7490"), Server: hex("#4D7C0F"),
		Warn: hex("#B45309"), Err: hex("#DC2626"), Ok: hex("#15803D"), Info: hex("#0891B2"),
		AddBg: hex("#E8F3E4"), DelBg: hex("#FBE9E6"), OnAccent: hex("#FFFFFF"),
	}
}

// Plain has no colors, for NO_COLOR.
func Plain() Palette { return Palette{Plain: true} }

// Instruction is the color of instructions: the accent, as on the website.
func (p Palette) Instruction() color.Color { return p.Accent }

// Under is the palette of a screen under a dialog: dimmed and darker.
func (p Palette) Under() Palette {
	if p.Plain {
		return p
	}
	q := p
	q.Text, q.Sub, q.Dim = p.Dim, p.Faint, p.Faint
	q.Accent, q.Skill, q.Server = p.Faint, p.Faint, p.Faint
	q.Warn, q.Err, q.Ok, q.Info = p.Faint, p.Faint, p.Faint, p.Faint
	q.OnAccent = p.Bg
	q.Bg, q.Panel = lipgloss.Darken(p.Bg, 0.3), lipgloss.Darken(p.Panel, 0.35)
	q.Raised, q.Chip = lipgloss.Darken(p.Panel, 0.25), lipgloss.Darken(p.Chip, 0.35)
	q.Sel = lipgloss.Darken(p.Sel, 0.35)
	return q
}

// Shadow is the color of a dialog's shadow on the dimmed screen.
func (p Palette) Shadow() color.Color {
	if p.Plain {
		return nil
	}
	return lipgloss.Darken(p.Under().Bg, 0.5)
}
