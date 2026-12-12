package tui

import (
	"context"
	"image/color"
	"math"
	"strconv"
	"strings"
	"time"
	"unicode"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// SettingsBackend is what Settings asks the backend for and does through it.
type SettingsBackend interface {
	// SetSetting sets the program setting key to value, as ctxtra config
	// set KEY VALUE does; an invalid value is its error, and nothing
	// changes.
	SetSetting(ctx context.Context, key, value string) error
	// ResetSetting removes key from the config so that its default
	// applies, as ctxtra config unset KEY does.
	ResetSetting(ctx context.Context, key string) error
	// InstallSkill writes the files of ctxtra's skill name and adds it to
	// system-skills, as ctxtra skill install NAME does.
	InstallSkill(ctx context.Context, name string) error
	// RemoveSkill removes name from system-skills, leaving the rest of the
	// config as written. The skill's files stay.
	RemoveSkill(ctx context.Context, name string) error
	// ShowSkill is the skill name as ctxtra skill show NAME prints it.
	ShowSkill(ctx context.Context, name string) (Text, error)
}

// SettingsData is Settings' part of the snapshot.
type SettingsData struct {
	// File is the config file, with ~.
	File     Line
	Settings []Setting
	// Skills are ctxtra's own skills.
	Skills []OwnSkill
}

// SettingKind is the kind of value a setting takes.
type SettingKind int

const (
	// SettingCount is a whole number of 0 or more.
	SettingCount SettingKind = iota
	// SettingBool is true or false.
	SettingBool
)

// Setting is a program setting.
type Setting struct {
	// Key is the setting as ctxtra config set takes it.
	Key  string
	Kind SettingKind
	// Value is the value in the config; empty when it isn't set there.
	Value Line
	// Default is the value that applies when it isn't set.
	Default Line
}

// value is the value that applies.
func (s Setting) value() string {
	if s.Value.Empty() {
		return s.Default.String()
	}
	return s.Value.String()
}

// OwnSkill is one of ctxtra's own skills.
type OwnSkill struct {
	Name string
	// Enabled is set when system-skills has the name; Installed when its
	// files are there.
	Enabled, Installed bool
}

// settingsAbout and skillsAbout say what each setting and skill does.
var (
	settingsAbout = map[string]string{
		"check-releases":                   "Checks GitHub for a new ctxtra release, at most hourly.",
		"max-ctx-chars":                    "The most characters of instructions and skills a session gets; 0 is no limit.",
		"session-message.max-instructions": "Instructions listed in the message at session start, per source; 0 hides the list.",
		"session-message.max-skills":       "Skills listed in the message at session start, per source; 0 hides the list.",
	}
	skillsAbout = map[string]string{
		"ctxtra":        "Teaches agents ctxtra's commands and safe config changes.",
		"ctxtra-follow": "Gets your context for another folder the agent works in.",
	}
)

// newSettings is Settings: program settings and ctxtra's own skills.
func newSettings(a *app) Screen { return &settingsScreen{app: a} }

// settingsAttention is what needs the user on Settings: nothing. Doctor
// reports an enabled skill whose files are missing.
func settingsAttention(*Snapshot) []Item { return nil }

var (
	keySettingChange = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "change"))
	keySettingReset  = key.NewBinding(key.WithKeys("u"), key.WithHelp("u", "reset to the default"))
	keySkillToggle   = key.NewBinding(key.WithKeys("space"), key.WithHelp("space", "enable or disable"))
	keySkillView     = key.NewBinding(key.WithKeys("v"), key.WithHelp("v", "view"))
)

// settingsScreen lists the settings and ctxtra's skills. One selection
// moves over both lists: the settings first.
type settingsScreen struct {
	app  *app
	data SettingsData
	sel  int
	// busy is set while a change is written and until a snapshot taken
	// after it, at wrote: one at a time, each on what the last one left.
	busy  bool
	wrote time.Time
	// note says what the last change did, or why it failed.
	note    Text
	noteErr bool
}

// settingsDoneMsg is the end of a change: what it did, or why it failed.
type settingsDoneMsg struct {
	did string
	err error
	// from is the input dialog that made the change, nil for none.
	from *settingDialog
}

// skillShownMsg is a skill to view, or why it can't be shown.
type skillShownMsg struct {
	name string
	text Text
	err  error
}

func (s *settingsScreen) Load(snap *Snapshot) {
	s.data = snap.Settings
	if s.busy && !s.wrote.IsZero() && !snap.Taken.Before(s.wrote) {
		s.busy, s.wrote = false, time.Time{}
	}
	s.sel = max(min(s.sel, s.rows()-1), 0)
}

func (s *settingsScreen) rows() int { return len(s.data.Settings) + len(s.data.Skills) }

// setting is the selected setting, nil when a skill is selected.
func (s *settingsScreen) setting() *Setting {
	if s.sel < len(s.data.Settings) {
		return &s.data.Settings[s.sel]
	}
	return nil
}

// skill is the selected skill, nil when a setting is selected.
func (s *settingsScreen) skill() *OwnSkill {
	if i := s.sel - len(s.data.Settings); i >= 0 && i < len(s.data.Skills) {
		return &s.data.Skills[i]
	}
	return nil
}

// do runs a change in the background.
func (s *settingsScreen) do(did string, fn func(ctx context.Context) error) tea.Cmd {
	s.busy, s.note = true, Text{}
	return func() tea.Msg { return settingsDoneMsg{did: did, err: fn(s.app.ctx)} }
}

func (s *settingsScreen) Update(msg tea.Msg) (tea.Cmd, bool) {
	b := s.app.backend
	switch msg := msg.(type) {
	case settingsDoneMsg:
		switch {
		case msg.err != nil && msg.from != nil:
			// The dialog shows it, or the user closed the dialog.
			s.busy = false
			return nil, true
		case msg.err != nil:
			s.busy = false
			s.note, s.noteErr = NewText("Nothing changed: "+msg.err.Error()), true
			return nil, true
		}
		// busy stays until a snapshot shows the change.
		s.wrote = s.app.now()
		s.note, s.noteErr = NewText(msg.did), false
		return reload, true
	case skillShownMsg:
		if msg.err != nil {
			s.note, s.noteErr = NewText("Can't show "+msg.name+": "+msg.err.Error()), true
			return nil, true
		}
		return openDialog(&skillDialog{name: msg.name, lines: msg.text.Lines()}), true
	case tea.KeyPressMsg:
		set, sk := s.setting(), s.skill()
		switch {
		case key.Matches(msg, keyUp):
			s.sel = max(s.sel-1, 0)
		case key.Matches(msg, keyDown):
			s.sel = min(s.sel+1, max(s.rows()-1, 0))
		case sk != nil && key.Matches(msg, keySkillView):
			name := sk.Name
			return func() tea.Msg {
				t, err := b.ShowSkill(s.app.ctx, name)
				return skillShownMsg{name, t, err}
			}, true
		case s.busy && key.Matches(msg, keySettingChange, keySettingReset, keySkillToggle):
			// Changes wait for the one being written.
		case set != nil && set.Kind == SettingBool && key.Matches(msg, keySettingChange):
			k, v := set.Key, "true"
			if set.value() == "true" {
				v = "false"
			}
			return s.do("Set "+k+" to "+v+".", func(ctx context.Context) error { return b.SetSetting(ctx, k, v) }), true
		case set != nil && key.Matches(msg, keySettingChange):
			return openDialog(newSettingDialog(s, *set)), true
		case set != nil && !set.Value.Empty() && key.Matches(msg, keySettingReset):
			k := set.Key
			return s.do("Removed "+k+" from the config: its default applies.", func(ctx context.Context) error { return b.ResetSetting(ctx, k) }), true
		case sk != nil && sk.Enabled && sk.Installed && key.Matches(msg, keySkillToggle):
			n := sk.Name
			return s.do("Disabled "+n+": removed it from system-skills. Its files stay.", func(ctx context.Context) error { return b.RemoveSkill(ctx, n) }), true
		case sk != nil && key.Matches(msg, keySkillToggle):
			n, did := sk.Name, "Enabled "+sk.Name+": new sessions get it."
			if sk.Enabled {
				did = "Installed the files of " + sk.Name + "."
			}
			return s.do(did, func(ctx context.Context) error { return b.InstallSkill(ctx, n) }), true
		default:
			return nil, false
		}
		return nil, true
	}
	return nil, false
}

func (s *settingsScreen) Status(p theme.Palette) (string, string) {
	right := ""
	if s.busy {
		right = theme.Paint("saving…", p.Dim, p.Bg, false)
	}
	if s.data.File.Empty() {
		return "", right
	}
	return theme.Paint("in "+s.data.File.String(), p.Dim, p.Bg, false), right
}

// Keys are the keys of the selected row.
func (s *settingsScreen) Keys() []key.Binding {
	switch set, sk := s.setting(), s.skill(); {
	case set != nil:
		change := keySettingChange
		if set.Kind == SettingBool {
			change.SetHelp("enter", "turn on or off")
		}
		if set.Value.Empty() {
			return []key.Binding{change}
		}
		return []key.Binding{change, keySettingReset}
	case sk != nil:
		toggle := keySkillToggle
		switch {
		case !sk.Enabled:
			toggle.SetHelp("space", "enable")
		case !sk.Installed:
			toggle.SetHelp("space", "install files")
		default:
			toggle.SetHelp("space", "disable")
		}
		return []key.Binding{toggle, keySkillView}
	}
	return nil
}

func (s *settingsScreen) View(p theme.Palette, w, h int) []string {
	bg := p.Bg
	var out []string
	para := func(text string, fg color.Color, indent int) {
		for _, l := range theme.Wrap(text, w-indent-2) {
			out = append(out, theme.Row(w, bg, theme.Space(indent, bg), theme.Paint(l, fg, bg, false)))
		}
	}
	if lines := s.note.Lines(); len(lines) > 0 {
		fg := p.Ok
		if s.noteErr {
			fg = p.Err
		}
		for _, l := range lines {
			para(l, fg, 2)
		}
		out = append(out, theme.Space(w, bg))
	}

	rows := make([][]theme.Cell, len(s.data.Settings))
	for i, set := range s.data.Settings {
		value := theme.Cell{S: "default", C: p.Dim}
		if !set.Value.Empty() {
			value = theme.Cell{S: set.Value.String(), C: p.Detail, Bold: true}
		}
		rows[i] = []theme.Cell{{S: set.Key, Bold: i == s.sel}, value, {S: set.Default.String(), C: p.Dim}}
	}
	out = append(out, p.Table(w, []string{"SETTING", "VALUE", "DEFAULT"}, []int{36, 14, 0}, rows, s.sel)...)
	out = append(out, theme.Space(w, bg))

	out = append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Paint("CTXTRA'S SKILLS", p.Dim, bg, true),
		theme.Paint("   system-skills: enabled ones apply to every session", p.Dim, bg, false)))
	rows = make([][]theme.Cell, len(s.data.Skills))
	for i, sk := range s.data.Skills {
		enabled, files := theme.Cell{S: "no", C: p.Dim}, theme.Cell{S: "not installed", C: p.Dim}
		if sk.Enabled {
			enabled = theme.Cell{S: "✓ yes", C: p.Ok, Bold: true}
			files = theme.Cell{S: "! missing", C: p.Warn, Bold: true}
		}
		if sk.Installed {
			files = theme.Cell{S: "installed", C: p.Sub}
		}
		rows[i] = []theme.Cell{{S: sk.Name, C: p.Skill, Bold: i == s.sel-len(s.data.Settings)}, enabled, files, {S: skillsAbout[sk.Name], C: p.Sub}}
	}
	out = append(out, p.Table(w, []string{"SKILL", "ENABLED", "FILES", "WHAT IT DOES"}, []int{18, 10, 15, 0}, rows, s.sel-len(s.data.Settings))...)
	out = append(out, theme.Space(w, bg))

	switch set, sk := s.setting(), s.skill(); {
	case set != nil:
		para(set.Key+": "+settingsAbout[set.Key], p.Sub, 2)
	case sk != nil && sk.Enabled && !sk.Installed:
		para(sk.Name+" is in system-skills, but its files are missing: sessions don't get it. space installs them.", p.Warn, 2)
	case sk != nil:
		para(sk.Name+": "+skillsAbout[sk.Name]+" space changes system-skills in the config; a disabled skill's files stay.", p.Sub, 2)
	}
	return theme.Block(out, w, h, bg)
}

// settingDialog changes a setting that takes a number: it shows the
// setting, a field and the error of the last try.
type settingDialog struct {
	screen *settingsScreen
	set    Setting
	// field is what the user typed.
	field []rune
	busy  bool
	err   Text
}

func newSettingDialog(s *settingsScreen, set Setting) *settingDialog {
	return &settingDialog{screen: s, set: set, field: []rune(set.value())}
}

var keyDialogSave = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "save"))

func (d *settingDialog) Title() string       { return "Change " + d.set.Key }
func (d *settingDialog) Width(w int) int     { return min(w-8, 72) }
func (d *settingDialog) Keys() []key.Binding { return []key.Binding{keyDialogSave} }

func (d *settingDialog) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case settingsDoneMsg:
		if msg.from != d {
			return nil, false
		}
		if msg.err != nil {
			d.busy, d.err = false, NewText(msg.err.Error())
			return nil, true
		}
		// busy stays: keys typed before the dialog closes write nothing.
		return closeDialog(d), true
	case tea.PasteMsg:
		if !d.busy {
			// A value pasted over lines stays apart, for config set to
			// refuse.
			d.typed(strings.Join(strings.Fields(msg.Content), " "))
		}
		return nil, true
	case tea.KeyPressMsg:
		switch {
		case d.busy:
			// The field waits for the write; esc still closes the dialog.
			return nil, msg.String() != "esc"
		case key.Matches(msg, keyDialogSave):
			k, v, s := d.set.Key, string(d.field), d.screen
			cmd := s.do("Set "+k+" to "+NewLine(v).String()+".", func(ctx context.Context) error { return s.app.backend.SetSetting(ctx, k, v) })
			d.busy, d.err = true, Text{}
			return func() tea.Msg {
				m := cmd().(settingsDoneMsg)
				m.from = d
				return m
			}, true
		case msg.String() == "backspace":
			if n := len(d.field); n > 0 {
				d.field = d.field[:n-1]
			}
			return nil, true
		case msg.String() == "ctrl+u":
			d.field = nil
			return nil, true
		case msg.Text != "":
			d.typed(msg.Text)
			return nil, true
		}
	}
	return nil, false
}

// typed adds text to the field, without control characters.
func (d *settingDialog) typed(text string) {
	for _, r := range text {
		if unicode.IsPrint(r) {
			d.field = append(d.field, r)
		}
	}
}

func (d *settingDialog) View(p theme.Palette, w, h int) []string {
	bg := p.Panel
	var out []string
	para := func(text string, fg color.Color) {
		for _, l := range theme.Wrap(text, w) {
			out = append(out, theme.Row(w, bg, theme.Paint(l, fg, bg, false)))
		}
	}
	para(settingsAbout[d.set.Key], p.Sub)
	now := "not set; the default, " + d.set.Default.String() + ", applies"
	if !d.set.Value.Empty() {
		now = d.set.Value.String() + "; the default is " + d.set.Default.String()
	}
	para("Now: "+now+".", p.Dim)
	out = append(out, theme.Space(w, bg))
	// The field shows the end of what was typed, and a block for the
	// cursor.
	field := NewLine(string(d.field)).String()
	if fw := w - 4; theme.Width(field) > fw {
		field = "…" + ansi.TruncateLeft(field, theme.Width(field)-fw+1, "")
	}
	cursor := theme.Paint(" ", nil, p.Accent, false)
	if p.Plain {
		cursor = theme.Reverse(" ")
	}
	in := p.Sunken
	out = append(out, theme.Space(2, bg)+theme.Fit(theme.Paint(field, p.Text, in, true)+cursor, w-4, in)+theme.Space(2, bg))
	out = append(out, theme.Space(w, bg))
	for _, l := range d.err.Lines() {
		para("✕ "+l, p.Err)
	}
	if len(d.err.Lines()) > 0 {
		out = append(out, theme.Space(w, bg))
	}
	label := "Save"
	if d.busy {
		label = "Saving…"
	}
	out = append(out, buttons(p, w, p.Button("enter", label, true, bg), p.Button("esc", "Cancel", false, bg)))
	if len(out) > h {
		out = append(out[:h-1], out[len(out)-1])
	}
	return out
}

// skillDialog shows a skill as ctxtra skill show prints it, in a pane that
// scrolls.
type skillDialog struct {
	name  string
	lines []string
	top   int
	// page is the height of the pane at the last View.
	page int
}

var (
	keyScrollLines = key.NewBinding(key.WithKeys("up", "down", "k", "j"), key.WithHelp("↑↓", "scroll"))
	keyScrollPage  = key.NewBinding(key.WithKeys("pgup", "pgdown", "space"), key.WithHelp("pgup/pgdn", "page"))
	keyScrollEnds  = key.NewBinding(key.WithKeys("home", "end", "g", "G"), key.WithHelp("home/end", "top or end"))
)

func (d *skillDialog) Title() string   { return "Skill " + d.name }
func (d *skillDialog) Width(w int) int { return min(w-8, 100) }
func (d *skillDialog) Keys() []key.Binding {
	return []key.Binding{keyScrollLines, keyScrollPage, keyScrollEnds}
}

func (d *skillDialog) Update(msg tea.Msg) (tea.Cmd, bool) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return nil, false
	}
	page := max(d.page-1, 1)
	switch k.String() {
	case "up", "k":
		d.top--
	case "down", "j":
		d.top++
	case "pgup":
		d.top -= page
	case "pgdown", "space":
		d.top += page
	case "home", "g":
		d.top = 0
	case "end", "G":
		d.top = math.MaxInt / 2
	default:
		return nil, false
	}
	// View keeps top within the text, which it wraps at its width.
	d.top = max(d.top, 0)
	return nil, true
}

func (d *skillDialog) View(p theme.Palette, w, h int) []string {
	bg := p.Panel
	var wrapped []string
	for _, l := range d.lines {
		if l == "" {
			wrapped = append(wrapped, "")
			continue
		}
		wrapped = append(wrapped, strings.Split(ansi.Wrap(l, w, ""), "\n")...)
	}
	// Two lines shorter than it could be: the key bar stays in view.
	d.page = max(h-4, 1)
	d.top = min(d.top, max(len(wrapped)-d.page, 0))
	end := min(d.top+d.page, len(wrapped))
	out := make([]string, 0, h)
	for _, l := range wrapped[d.top:end] {
		out = append(out, theme.Row(w, bg, theme.Paint(l, p.Text, bg, false)))
	}
	for len(out) < d.page {
		out = append(out, theme.Space(w, bg))
	}
	where := "all of it"
	if len(wrapped) > d.page {
		where = "lines " + strconv.Itoa(d.top+1) + "–" + strconv.Itoa(end) + " of " + strconv.Itoa(len(wrapped))
	}
	return append(out, theme.Space(w, bg), theme.Row(w, bg, theme.Paint("ctxtra skill show "+d.name+" prints the same · "+where, p.Dim, bg, false)))
}
