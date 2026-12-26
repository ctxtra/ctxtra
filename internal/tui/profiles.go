package tui

import (
	"context"
	"image/color"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"

	"github.com/ctxtra/ctxtra/internal/term"
	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// ProfilesBackend is what Profiles asks the backend for and does through it.
type ProfilesBackend interface {
	// SetProfiles stores names as the selection for new sessions, as
	// ctxtra profile set does; none clears it, as ctxtra profile clear does.
	// A selection file that can't be read is an error and stays as it is.
	SetProfiles(ctx context.Context, names []string) error
}

// ProfilesFrom is where the active profiles come from.
type ProfilesFrom int

// Where active profiles come from.
const (
	FromNothing ProfilesFrom = iota
	FromStored
	FromEnv
)

// ProfilesData is Profiles' part of the snapshot.
type ProfilesData struct {
	// Config is the config file whose bindings name the profiles, and File
	// the stored selection, both with ~.
	Config, File Line
	// Profiles are the profiles the bindings name, then stored ones that no
	// binding names.
	Profiles []Profile
	// Stored is the stored selection; StoredErr is why the file can't be
	// read, empty when it can.
	Stored    []Line
	StoredErr Line
	// Active are the profiles a new session gets, and From where they come
	// from.
	Active []Line
	From   ProfilesFrom
}

// Profile is a profile that bindings name.
type Profile struct {
	Name Line
	// Bindings name it; none for a stored name that no binding uses.
	Bindings []Line
	// Adds is what the bindings that need it add, as the config writes it.
	Adds Line
}

// newProfiles is Profiles: the stored selection of active profiles.
func newProfiles(a *app) Screen { return &profilesScreen{app: a, on: map[string]bool{}} }

// profilesAttention is what needs the user on Profiles.
func profilesAttention(*Snapshot) []Item { return nil }

var (
	keyToggle = key.NewBinding(key.WithKeys("space"), key.WithHelp("space", "toggle"))
	keySave   = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "save"))
	keyNone   = key.NewBinding(key.WithKeys("c"), key.WithHelp("c", "none"))
)

// profilesScreen changes the stored selection: space checks and unchecks,
// enter saves, and leaving the screen drops what isn't saved.
type profilesScreen struct {
	app  *app
	data ProfilesData
	// on are the checked profiles.
	on  map[string]bool
	sel int
	// top is the first line in view; follow brings the selected row into
	// view at the next View, after the selection moved.
	top    int
	follow bool
	bottom int
	saving bool
	// saved is when the last save ended: a snapshot read before it has
	// the selection from before the save.
	saved time.Time
	// note says what happened last: a save, or a change dropped.
	note    string
	noteErr bool
}

// profilesSavedMsg is the end of a save.
type profilesSavedMsg struct {
	names []string
	err   error
}

func (s *profilesScreen) Load(snap *Snapshot) {
	dirty := s.dirty()
	stored := s.data.Stored
	s.data = snap.Profiles
	if snap.Taken.Before(s.saved) {
		s.data.Stored = stored
	}
	if !dirty {
		s.reset()
	}
	s.sel = min(s.sel, max(len(s.data.Profiles)-1, 0))
}

// reset checks the stored selection.
func (s *profilesScreen) reset() {
	s.on = map[string]bool{}
	for _, n := range s.data.Stored {
		s.on[n.String()] = true
	}
}

// checked are the checked profiles in the order of the list.
func (s *profilesScreen) checked() []string {
	out := []string{}
	for _, p := range s.data.Profiles {
		if s.on[p.Name.String()] {
			out = append(out, p.Name.String())
		}
	}
	return out
}

// changes counts the profiles whose box isn't as stored.
func (s *profilesScreen) changes() int {
	stored := strs(s.data.Stored)
	n := 0
	for _, p := range s.data.Profiles {
		if s.on[p.Name.String()] != slices.Contains(stored, p.Name.String()) {
			n++
		}
	}
	return n
}

func (s *profilesScreen) dirty() bool { return s.changes() > 0 }

func (s *profilesScreen) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case profilesSavedMsg:
		s.saving = false
		if msg.err != nil {
			s.note, s.noteErr = "Not saved: "+NewLine(msg.err.Error()).String(), true
			return nil, true
		}
		// Stored now, before the snapshot that reads it back: nothing is
		// unsaved in between.
		s.saved = s.app.now()
		s.data.Stored = make([]Line, len(msg.names))
		for i, n := range msg.names {
			s.data.Stored[i] = NewLine(n)
		}
		s.note, s.noteErr = "Saved: "+orNone(strings.Join(msg.names, ", "))+". New sessions use it.", false
		return reload, true
	case tea.KeyPressMsg:
		switch {
		// Past the first or the last row, the arrows scroll the rest of
		// the screen into view.
		case key.Matches(msg, keyUp) && s.sel == 0:
			s.top = max(s.top-1, 0)
		case key.Matches(msg, keyUp):
			s.sel, s.follow = s.sel-1, true
		case key.Matches(msg, keyDown) && s.sel >= len(s.data.Profiles)-1:
			s.top = min(s.top+1, s.bottom)
		case key.Matches(msg, keyDown):
			s.sel, s.follow = s.sel+1, true
		case key.Matches(msg, keyPageUp):
			s.top = max(s.top-5, 0)
		case key.Matches(msg, keyPageDown):
			s.top = min(s.top+5, s.bottom)
		case s.saving && key.Matches(msg, keyToggle, keyNone, keySave):
			// The checkboxes wait for the save to end.
		case key.Matches(msg, keyToggle) && len(s.data.Profiles) > 0:
			n := s.data.Profiles[s.sel].Name.String()
			s.on[n] = !s.on[n]
			s.note, s.follow = "", true
		case key.Matches(msg, keyNone):
			s.on = map[string]bool{}
			s.note, s.follow = "", true
		case key.Matches(msg, keySave):
			if !s.dirty() {
				return nil, true
			}
			s.saving, s.note = true, ""
			names := s.checked()
			return func() tea.Msg { return profilesSavedMsg{names, s.app.backend.SetProfiles(s.app.ctx, names)} }, true
		case key.Matches(msg, keyBack, keySwitch):
			// The shell takes the keyboard back to the menu; what isn't
			// saved stays behind.
			if s.dirty() && !s.saving {
				s.reset()
				s.top = 0
				s.note, s.noteErr = "Your change wasn't saved: the stored selection is as it was.", true
			}
			return nil, false
		default:
			return nil, false
		}
		return nil, true
	}
	return nil, false
}

func (s *profilesScreen) Status(p theme.Palette) (string, string) {
	switch n := s.changes(); {
	case s.saving:
		return "", theme.Paint("saving…", p.Dim, p.Bg, false)
	case n == 1:
		return "", theme.Paint("1 change not saved", p.Warn, p.Bg, true)
	case n > 1:
		return "", theme.Paint(term.Plural(n, "change")+" not saved", p.Warn, p.Bg, true)
	}
	return "", ""
}

func (s *profilesScreen) Keys() []key.Binding {
	return []key.Binding{keyToggle, keySave, keyNone}
}

func (s *profilesScreen) View(p theme.Palette, w, h int) []string {
	bg := p.Bg
	d := s.data
	var out []string
	para := func(text string, fg color.Color, bg color.Color, indent int) {
		for _, l := range theme.Wrap(text, w-indent-2) {
			out = append(out, theme.Row(w, bg, theme.Space(indent, bg), theme.Paint(l, fg, bg, false)))
		}
	}
	if s.note != "" {
		fg := p.Ok
		if s.noteErr {
			fg = p.Warn
		}
		para(s.note, fg, bg, 2)
		out = append(out, theme.Space(w, bg))
	}
	if !d.StoredErr.Empty() {
		para("✕ "+d.StoredErr.String()+". Saving won't overwrite it: fix or delete the file.", p.Err, bg, 2)
		out = append(out, theme.Space(w, bg))
	}
	para("These are the profiles your bindings name in "+d.Config.String()+
		". A binding applies only while its profiles condition holds: NAME needs that profile active, !NAME needs it inactive.", p.Sub, bg, 2)
	active := orNone(joinLines(d.Active))
	switch d.From {
	case FromEnv:
		para("Active now: "+active+", from CTXTRA_PROFILES in the environment ctxtra started in. It overrides the stored selection.", p.Text, bg, 2)
	case FromStored:
		para("Active now: "+active+", from the stored selection.", p.Text, bg, 2)
	default:
		para("Active now: none. No selection is stored.", p.Text, bg, 2)
	}
	out = append(out, theme.Space(w, bg))

	selLine := -1
	if len(d.Profiles) == 0 {
		para("No binding names a profile, so there is nothing to choose.", p.Dim, bg, 2)
	} else {
		stored := strs(d.Stored)
		var rows [][]theme.Cell
		for _, pr := range d.Profiles {
			n := pr.Name.String()
			box := theme.Cell{S: "[ ]", C: p.Dim}
			if s.on[n] {
				box = theme.Cell{S: "[x]", C: p.Detail, Bold: true}
			}
			if s.on[n] != slices.Contains(stored, n) {
				box.C = p.Warn
			}
			used := theme.Cell{S: joinLines(pr.Bindings), C: p.Sub}
			if len(pr.Bindings) == 0 {
				used = theme.Cell{S: "no binding uses it", C: p.Warn}
			}
			rows = append(rows, []theme.Cell{box, {S: n, Bold: s.on[n]}, used, {S: pr.Adds.String(), C: p.Sub}})
		}
		selLine = len(out) + 2 + s.sel
		out = append(out, p.Table(w, []string{"", "PROFILE", "USED BY BINDINGS", "ADDS"}, []int{6, 14, 24, 0}, rows, s.sel)...)
		pr := d.Profiles[s.sel]
		detail := pr.Name.String() + ": no binding uses it"
		if len(pr.Bindings) > 0 {
			detail = pr.Name.String() + ": used by " + joinLines(pr.Bindings)
		}
		if !pr.Adds.Empty() {
			detail += "; adds " + pr.Adds.String()
		}
		para(detail, p.Dim, bg, 2)
	}
	out = append(out, theme.Space(w, bg))

	r := p.Raised
	first := theme.Paint("Stored: ", p.Sub, r, false) + theme.Paint(orNone(joinLines(d.Stored)), p.Text, r, true)
	if s.dirty() {
		first = theme.Paint("Save ", p.Sub, r, false) + theme.Paint(orNone(strings.Join(s.checked(), ", ")), p.Text, r, true) +
			theme.Paint("   now: "+orNone(joinLines(d.Stored)), p.Dim, r, false)
	}
	card := []string{first}
	for _, l := range theme.Wrap("Saved on this machine in "+d.File.String()+", not in the config.", w-4) {
		card = append(card, theme.Paint(l, p.Dim, r, false))
	}
	if s.dirty() {
		card = append(card, "", p.Button("enter", "Save", true, r)+theme.Space(2, r)+p.Button("esc", "Drop the change", false, r))
	}
	out = append(out, p.Card(w, card...)...)
	out = append(out, theme.Space(w, bg))
	para("New sessions use the stored selection. CTXTRA_PROFILES overrides it for one launch, for example: CTXTRA_PROFILES=oncall claude", p.Dim, bg, 2)
	para("Running sessions keep their profiles until they end or you run /clear.", p.Dim, bg, 2)

	if s.follow && selLine >= 0 {
		s.follow = false
		if selLine < s.top {
			s.top = selLine
		}
		if selLine >= s.top+h {
			s.top = selLine - h + 1
		}
	}
	s.bottom = max(len(out)-h, 0)
	s.top = min(s.top, s.bottom)
	return theme.Block(out[s.top:], w, h, bg)
}

// orNone is s, or "none" for nothing.
func orNone(s string) string {
	if s == "" {
		return "none"
	}
	return s
}
