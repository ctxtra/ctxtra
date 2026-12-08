package tui

import (
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// The keys that work everywhere, or in the menu.
var (
	keyQuit      = key.NewBinding(key.WithKeys("q"), key.WithHelp("q", "quit"))
	keyInterrupt = key.NewBinding(key.WithKeys("ctrl+c"), key.WithHelp("ctrl+c", "quit, also while typing"))
	keyHelp      = key.NewBinding(key.WithKeys("?"), key.WithHelp("?", "keys"))
	keyReload    = key.NewBinding(key.WithKeys("ctrl+r"), key.WithHelp("ctrl+r", "read ctxtra's state again"))
	keyUp        = key.NewBinding(key.WithKeys("up", "k"), key.WithHelp("↑/k", "up"))
	keyDown      = key.NewBinding(key.WithKeys("down", "j"), key.WithHelp("↓/j", "down"))
	keyMove      = key.NewBinding(key.WithKeys("up", "down"), key.WithHelp("↑↓", "move"))
	keyOpen      = key.NewBinding(key.WithKeys("enter", "right", "l"), key.WithHelp("enter", "open"))
	keySwitch    = key.NewBinding(key.WithKeys("tab", "shift+tab"), key.WithHelp("tab", "between the menu and the screen"))
	keyBack      = key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "back"))
	keyClose     = key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "close"))
)

// The same keys with all their names, for the key help.
var (
	keyOpenAll   = key.NewBinding(key.WithKeys("enter", "right", "l"), key.WithHelp("enter/→/l", "open"))
	keySwitchAll = key.NewBinding(key.WithKeys("tab", "shift+tab"), key.WithHelp("tab/⇧tab", "between the menu and the screen"))
)

// helpDialog shows every key of the screen and the keys that work
// everywhere.
type helpDialog struct {
	screen []key.Binding
}

func (helpDialog) Title() string       { return "Keys" }
func (helpDialog) Width(int) int       { return 64 }
func (helpDialog) Keys() []key.Binding { return nil }

func (d helpDialog) Update(msg tea.Msg) (tea.Cmd, bool) {
	if k, ok := msg.(tea.KeyPressMsg); ok && key.Matches(k, keyHelp) {
		return closeDialog, true
	}
	return nil, false
}

func (d helpDialog) View(p theme.Palette, w, h int) []string {
	bg := p.Panel
	section := func(title string, ks []key.Binding) []string {
		out := []string{theme.Row(w, bg, theme.Paint(title, p.Sub, bg, true))}
		for _, k := range ks {
			hl := k.Help()
			out = append(out, theme.Row(w, bg, theme.Fit(theme.Paint(hl.Key, p.Accent, bg, true), 10, bg), theme.Paint(hl.Desc, p.Sub, bg, false)))
		}
		return out
	}
	var out []string
	if len(d.screen) > 0 {
		out = append(section("This screen", d.screen), theme.Space(w, bg))
	}
	out = append(out, section("Everywhere", []key.Binding{keyUp, keyDown, keyOpenAll, keySwitchAll, keyBack, keyReload, keyHelp, keyQuit, keyInterrupt})...)
	out = append(out, theme.Space(w, bg), buttons(p, w, p.Button("esc", "Close", true, bg)))
	if len(out) > h {
		out = append(out[:h-1], out[len(out)-1])
	}
	return out
}
