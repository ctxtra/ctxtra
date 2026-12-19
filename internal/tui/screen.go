package tui

import (
	"fmt"
	"slices"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// ScreenID names a screen of the menu.
type ScreenID int

// The screens.
const (
	Sources ScreenID = iota
	Browse
	Bindings
	Context
	MCP
	Profiles
	Settings
	Doctor
	About
	Start
)

// Screen is one screen of the menu. The shell draws the header, the menu,
// the title row and the key bar around it.
type Screen interface {
	// Load gives the screen a new snapshot, at start and after each reload.
	Load(s *Snapshot)
	// Update handles a message while the screen has the keyboard. It reports
	// whether the screen used it; the shell handles the global keys the
	// screen leaves, such as esc to go back to the menu.
	Update(msg tea.Msg) (tea.Cmd, bool)
	// View draws the screen's body, exactly w×h cells.
	View(p theme.Palette, w, h int) []string
	// Status is the title row's text after the title and at its right end,
	// drawn on p.Bg.
	Status(p theme.Palette) (sub, right string)
	// Keys are the screen's keys, for the key bar and the key help.
	Keys() []key.Binding
}

// screenDef is a screen of the menu: its name, how to make it, and what on
// it needs the user.
type screenDef struct {
	id    ScreenID
	title string
	make  func(a *app) Screen
	// attention is what needs the user on this screen, for the menu's
	// count.
	attention func(s *Snapshot) []Item
}

// Item is something that needs the user, which the menu counts on its
// screen.
type Item struct {
	Screen ScreenID
	Title  Line
}

// screens are every screen. Each lives in its own file, with its part of
// the backend and of the snapshot.
var screens = []screenDef{
	{Sources, "Sources", newSources, sourcesAttention},
	{Browse, "Browse", newBrowse, browseAttention},
	{Bindings, "Bindings", newBindings, bindingsAttention},
	{Context, "Context", newContext, contextAttention},
	{MCP, "MCP servers", newMCP, mcpAttention},
	{Profiles, "Profiles", newProfiles, profilesAttention},
	{Settings, "Settings", newSettings, settingsAttention},
	{Doctor, "Doctor", newDoctor, doctorAttention},
	{About, "About", newAbout, aboutAttention},
	{Start, "Get started", newStart, startAttention},
}

func def(id ScreenID) screenDef {
	for _, d := range screens {
		if d.id == id {
			return d
		}
	}
	panic(fmt.Sprintf("tui: no screen %d", id))
}

// separator is a gap between groups of the menu.
const separator ScreenID = -1

// Hidden screens stay out of the menu and navigation. Get started shows
// only in a run that saw no agent set up: the shell decides.
var hidden = map[ScreenID]bool{Profiles: true}

func screenVisible(id ScreenID) bool { return !hidden[id] }

// menuOrder is the menu: what sessions get, then ctxtra itself, with Get
// started first when start is set.
func menuOrder(start bool) []ScreenID {
	order := []ScreenID{Sources, Browse, Bindings, Context, MCP, Profiles, separator, Settings, Doctor, About}
	if start {
		order = append([]ScreenID{Start, separator}, order...)
	}
	return slices.DeleteFunc(order, func(id ScreenID) bool { return !screenVisible(id) })
}

// attention is every item that needs the user, in the order of screens.
func attention(s *Snapshot) []Item {
	var out []Item
	for _, d := range screens {
		if s != nil && screenVisible(d.id) {
			out = append(out, d.attention(s)...)
		}
	}
	return out
}

// counts are the menu's numbers: each screen's items.
func counts(items []Item) map[ScreenID]int {
	out := map[ScreenID]int{}
	for _, it := range items {
		out[it.Screen]++
	}
	return out
}

// badge is what the menu shows beside screen id with n items: their
// number, and an arrow on About for a newer release.
func badge(id ScreenID, n int) string {
	switch {
	case n == 0:
		return ""
	case id == About:
		return "↑"
	}
	return fmt.Sprint(n)
}
