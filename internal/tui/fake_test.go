package tui

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
)

// now is the fake clock of the tests.
var now = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

// fake is a Backend with sample data.
type fake struct {
	mu    sync.Mutex
	snap  Snapshot
	err   error
	reads int

	// changes are the Settings changes made, as the CLI would run them;
	// changeErr fails the next one.
	changes   []string
	changeErr error
}

func newFake() *fake {
	return &fake{snap: Snapshot{
		Header: Header{
			Folder:   NewLine("~/dev/acme/api"),
			Repo:     NewLine("github.com/acme/api"),
			Profiles: []Line{NewLine("iam")},
			Version:  NewLine("v0.7.0"),
			Release:  NewLine("0.7.1"),
		},
		Agent:    NewLine("claude-code"),
		Taken:    now,
		Settings: sampleSettings(),
	}}
}

// sampleSettings is the previews' Settings: two settings set, two at their
// default, and both skills enabled.
func sampleSettings() SettingsData {
	return SettingsData{
		File: NewLine("~/.config/ctxtra/config.yaml"),
		Settings: []Setting{
			{Key: "check-releases", Kind: SettingBool, Value: NewLine("true"), Default: NewLine("true")},
			{Key: "max-ctx-chars", Value: NewLine("40000"), Default: NewLine("0")},
			{Key: "session-message.max-instructions", Default: NewLine("30")},
			{Key: "session-message.max-skills", Default: NewLine("30")},
		},
		Skills: []OwnSkill{{Name: "ctxtra", Enabled: true, Installed: true}, {Name: "ctxtra-follow", Enabled: true, Installed: true}},
	}
}

// change records a Settings change and makes it in the snapshot.
func (f *fake) change(what string, apply func(d *SettingsData)) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.changeErr; err != nil {
		f.changeErr = nil
		return err
	}
	f.changes = append(f.changes, what)
	// Snapshots handed out share the slices: change copies.
	d := &f.snap.Settings
	d.Settings, d.Skills = slices.Clone(d.Settings), slices.Clone(d.Skills)
	apply(d)
	return nil
}

func (f *fake) setting(key string, set func(s *Setting)) func(d *SettingsData) {
	return func(d *SettingsData) {
		for i := range d.Settings {
			if d.Settings[i].Key == key {
				set(&d.Settings[i])
			}
		}
	}
}

func (f *fake) skill(name string, set func(s *OwnSkill)) func(d *SettingsData) {
	return func(d *SettingsData) {
		for i := range d.Skills {
			if d.Skills[i].Name == name {
				set(&d.Skills[i])
			}
		}
	}
}

// SetSetting refuses a count that isn't a whole number of 0 or more, as
// config set does.
func (f *fake) SetSetting(_ context.Context, key, value string) error {
	if n, err := strconv.Atoi(value); key != "check-releases" && (err != nil || n < 0) {
		return fmt.Errorf("line 1: key %s: %s must be a whole number of 0 or more; key %s is left out", key, key, key)
	}
	return f.change("set "+key+" "+value, f.setting(key, func(s *Setting) { s.Value = NewLine(value) }))
}

func (f *fake) ResetSetting(_ context.Context, key string) error {
	return f.change("unset "+key, f.setting(key, func(s *Setting) { s.Value = Line{} }))
}

func (f *fake) InstallSkill(_ context.Context, name string) error {
	return f.change("install "+name, f.skill(name, func(s *OwnSkill) { s.Enabled, s.Installed = true, true }))
}

func (f *fake) RemoveSkill(_ context.Context, name string) error {
	return f.change("remove "+name, f.skill(name, func(s *OwnSkill) { s.Enabled = false }))
}

func (f *fake) ShowSkill(_ context.Context, name string) (Text, error) {
	var b strings.Builder
	fmt.Fprintf(&b, "---\nname: %s\ndescription: A sample skill.\n---\n\n# %s\n", name, name)
	for i := 1; i <= 60; i++ {
		fmt.Fprintf(&b, "Line %d of the sample skill, long enough to wrap in a narrow dialog: \x1b[31mred\x1b[0m stays text.\n", i)
	}
	return NewText(b.String()), nil
}

// notUsed is the fake of a machine where ctxtra isn't used yet.
func (f *fake) notUsed() *fake {
	f.snap.NotUsed = true
	f.snap.Header.Profiles, f.snap.Header.Release, f.snap.Agent = nil, Line{}, Line{}
	return f
}

func (f *fake) Snapshot(context.Context) (*Snapshot, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.reads++
	if f.err != nil {
		return nil, f.err
	}
	s := f.snap
	return &s, nil
}

func (f *fake) readCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.reads
}

// testModel is the shell over f at w×h, after its first snapshot, as
// Bubble Tea would run it.
func testModel(f *fake, w, h int, noColor bool) *model {
	m := newModel(&app{backend: f, ctx: context.Background(), now: func() time.Time { return now }}, noColor)
	m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	s, err := f.Snapshot(context.Background())
	m.Update(snapshotMsg{s, err})
	return m
}

// press sends keys to m, as Bubble Tea would, and runs the commands that
// open and close dialogs.
func press(m *model, keys ...tea.KeyPressMsg) {
	for _, k := range keys {
		_, cmd := m.Update(k)
		run(m, cmd)
	}
}

// run runs cmd and gives m its message, unless it quits or waits.
func run(m *model, cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			run(m, c)
		}
	case tea.QuitMsg, nil:
	default:
		_, next := m.Update(msg)
		run(m, next)
	}
}

// Keys as Bubble Tea reports them.
var (
	kUp    = tea.KeyPressMsg{Code: tea.KeyUp}
	kDown  = tea.KeyPressMsg{Code: tea.KeyDown}
	kEnter = tea.KeyPressMsg{Code: tea.KeyEnter}
	kTab   = tea.KeyPressMsg{Code: tea.KeyTab}
	kEsc   = tea.KeyPressMsg{Code: tea.KeyEscape}
	kCtrlC = tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	kCtrlR = tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl}
	kHelp  = tea.KeyPressMsg{Code: '?', Text: "?"}
	kQ     = tea.KeyPressMsg{Code: 'q', Text: "q"}
	kJ     = tea.KeyPressMsg{Code: 'j', Text: "j"}
	kK     = tea.KeyPressMsg{Code: 'k', Text: "k"}
)
