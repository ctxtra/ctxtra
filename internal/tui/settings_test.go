package tui

import (
	"bytes"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

var (
	kBackspace = tea.KeyPressMsg{Code: tea.KeyBackspace}
	kCtrlU     = tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}
	kHalfUp    = tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}
	kHalfDown  = tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}
)

// typed are the key presses of s.
func typed(s string) []tea.KeyPressMsg {
	var out []tea.KeyPressMsg
	for _, r := range s {
		out = append(out, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return out
}

// settingsModel is the shell over f at w×h, on Settings with the keyboard
// on the screen and row selected.
func settingsModel(f *fake, w, h int, plain bool, row int) *model {
	m := testModel(f, w, h, plain)
	open(m, Settings)
	for range row {
		press(m, kDown)
	}
	return m
}

// The rows of Settings, from the top.
const (
	rowReleases = iota
	rowMaxChars
	rowMaxInstructions
	rowMaxSkills
	rowCtxtra
	rowFollow
)

func screen(m *model) string { return ansi.Strip(m.render()) }

func TestSettingsFrames(t *testing.T) {
	for _, tc := range []struct {
		name         string
		w, h         int
		light, plain bool
		row          int
		keys         []tea.KeyPressMsg
		f            func(f *fake)
	}{
		{name: "settings_dark_120x34", w: 120, h: 34},
		{name: "settings_dark_90x26", w: 90, h: 26, row: rowFollow,
			f: func(f *fake) { f.snap.Settings.Skills[1] = OwnSkill{Name: "ctxtra-follow", Enabled: true} }},
		{name: "settings_light_120x34", w: 120, h: 34, light: true, row: rowCtxtra,
			f: func(f *fake) { f.snap.Settings.Skills[0].Enabled = false }},
		{name: "settings_nocolor_120x34", w: 120, h: 34, plain: true, row: rowMaxSkills},
		{name: "settings_agents_dark_120x34", w: 120, h: 34, row: rowFollow + 4},
		{name: "settings_agents_dark_90x26", w: 90, h: 26, row: rowFollow + 4},
		{name: "settings_agents_nocolor_120x34", w: 120, h: 34, plain: true, row: rowFollow + 1},
		{name: "settings_many_dark_90x26", w: 90, h: 26, row: rowFollow + 13, f: eightMoreAgents},
		{name: "settings_change_dark_90x26", w: 90, h: 26, row: rowMaxSkills, keys: append(append([]tea.KeyPressMsg{kEnter, kCtrlU}, typed("-5")...), kEnter)},
		{name: "settings_skill_dark_120x34", w: 120, h: 34, row: rowFollow, keys: []tea.KeyPressMsg{typed("v")[0], kDown}},
		{name: "settings_skill_dark_90x26", w: 90, h: 26, row: rowCtxtra, keys: []tea.KeyPressMsg{typed("v")[0], srcKey("G")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake()
			if tc.f != nil {
				tc.f(f)
			}
			m := settingsModel(f, tc.w, tc.h, tc.plain, tc.row)
			if tc.light {
				m.Update(tea.BackgroundColorMsg{Color: theme.Light().Bg})
			}
			press(m, tc.keys...)
			frame := m.render()
			checkFrame(t, frame, tc.w, tc.h)
			golden(t, tc.name, frame)
		})
	}
}

// Change a limit: the setting is set as config set sets it, and the
// screen reads it back.
func TestSettingsChangeLimit(t *testing.T) {
	f := newFake()
	m := settingsModel(f, 120, 34, false, rowMaxChars)
	press(m, kEnter)
	if got := screen(m); !strings.Contains(got, "Change max-ctx-chars") || !strings.Contains(got, "40000") {
		t.Fatalf("enter doesn't open the field with the value:\n%s", got)
	}
	// q is typed into the field, not quitting.
	press(m, kBackspace, kBackspace, kBackspace, kBackspace, kBackspace)
	press(m, typed("q")...)
	press(m, kBackspace)
	press(m, typed("50000")...)
	press(m, kEnter)
	if want := []string{"set max-ctx-chars 50000"}; !slices.Equal(f.changes, want) {
		t.Fatalf("changes %q, want %q", f.changes, want)
	}
	if len(m.dialogs) != 0 {
		t.Fatal("the dialog stays open after the change")
	}
	got := screen(m)
	if !strings.Contains(got, "Set max-ctx-chars to 50000.") || !strings.Contains(got, "50000") {
		t.Errorf("the screen doesn't show the change:\n%s", got)
	}
	if f.readCount() != 2 {
		t.Errorf("%d snapshots read, want 2: the change reads it again", f.readCount())
	}
}

// Invalid value: the CLI's error, in the dialog, and nothing changes.
func TestSettingsInvalidValue(t *testing.T) {
	f := newFake()
	m := settingsModel(f, 120, 34, false, rowMaxSkills)
	press(m, kEnter, kCtrlU)
	press(m, typed("-5")...)
	press(m, kEnter)
	if len(f.changes) != 0 {
		t.Fatalf("changed %q", f.changes)
	}
	if len(m.dialogs) != 1 {
		t.Fatal("the dialog closed on an error")
	}
	got := screen(m)
	if !strings.Contains(got, "must be a whole number of 0 or more") {
		t.Errorf("the dialog doesn't show the CLI's error:\n%s", got)
	}
	// esc leaves the setting as it was.
	press(m, kEsc)
	if len(m.dialogs) != 0 || len(f.changes) != 0 {
		t.Errorf("esc: dialogs %d, changes %q", len(m.dialogs), f.changes)
	}
}

// enter turns check-releases off and on; u resets a setting that is set,
// and does nothing for one at its default.
func TestSettingsToggleAndReset(t *testing.T) {
	f := newFake()
	m := settingsModel(f, 120, 34, false, rowReleases)
	press(m, kEnter, kEnter)
	press(m, kDown)
	press(m, typed("u")...)
	if got := screen(m); !strings.Contains(got, "Removed max-ctx-chars from the config: its default applies.") {
		t.Errorf("no note of the reset:\n%s", got)
	}
	press(m, kDown)
	press(m, typed("u")...)
	want := []string{"set check-releases false", "set check-releases true", "unset max-ctx-chars"}
	if !slices.Equal(f.changes, want) {
		t.Fatalf("changes %q, want %q", f.changes, want)
	}
	// The next row's description takes the note's place.
	if got := screen(m); strings.Contains(got, "Removed max-ctx-chars") || !strings.Contains(got, "session-message.max-instructions: Instructions listed") {
		t.Errorf("the note stays after a move:\n%s", got)
	}
}

// A value is the default when the config doesn't set it or sets it to the
// default. Settings shows no path.
func TestSettingsDefault(t *testing.T) {
	f := newFake()
	f.snap.Settings.Settings[2].Value = f.snap.Settings.Settings[2].Default
	m := settingsModel(f, 120, 34, false, rowReleases)
	got := screen(m)
	for _, want := range []string{"Message: max instructions     30 (default)", "Message: max skills           30 (default)", "Max ctx chars                 40000 "} {
		if !strings.Contains(got, want) {
			t.Errorf("no %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "40000 (default)") || strings.Contains(got, "config.yaml") {
		t.Errorf("a set value is marked as the default, or a path shows:\n%s", got)
	}
}

// eightMoreAgents adds 8 agents to f, the last with a note.
func eightMoreAgents(f *fake) {
	for i := range 8 {
		f.snap.Agents.Agents = append(f.snap.Agents.Agents, Agent{ID: fmt.Sprintf("agent-%d", i), Name: NewLine(fmt.Sprintf("agent-%d", i)), State: AgentNotSetUp})
	}
	f.snap.Agents.Agents[len(f.snap.Agents.Agents)-1].Note = NewLine("the last agent's note")
}

// With many agents the list scrolls: the selected agent stays in view, and
// so does its description.
func TestSettingsScroll(t *testing.T) {
	f := newFake()
	eightMoreAgents(f)
	m := settingsModel(f, 90, 26, false, rowFollow+len(f.snap.Agents.Agents))
	got := screen(m)
	if !strings.Contains(got, "▌ ○  agent-7") || !strings.Contains(got, "agent-7: the last agent's note") {
		t.Errorf("the last agent isn't in view with its note:\n%s", got)
	}
	press(m, kEnter)
	if got := screen(m); !strings.Contains(got, "▌ ✓  agent-7") || !strings.Contains(got, "ctxtra is set up for agent-7") {
		t.Errorf("the setup's result isn't in view:\n%s", got)
	}
	for range 20 {
		press(m, kUp)
	}
	if got := screen(m); !strings.Contains(got, "▌ Check releases") {
		t.Errorf("the first row isn't in view at the top:\n%s", got)
	}
}

// Enable and disable: space removes an enabled skill from system-skills,
// and installs a disabled one.
func TestSettingsSkills(t *testing.T) {
	f := newFake()
	m := settingsModel(f, 120, 34, false, rowCtxtra)
	press(m, kSpace)
	if got := screen(m); !strings.Contains(got, "Disabled ctxtra: removed it from system-skills. Its files stay.") ||
		!strings.Contains(got, "ctxtra skill                  disabled") {
		t.Errorf("after disabling:\n%s", got)
	}
	press(m, kSpace)
	if got := screen(m); !strings.Contains(got, "Enabled ctxtra: new sessions get it.") {
		t.Errorf("after enabling:\n%s", got)
	}
	if want := []string{"remove ctxtra", "install ctxtra"}; !slices.Equal(f.changes, want) {
		t.Errorf("changes %q, want %q", f.changes, want)
	}
}

// Files missing: the row says so, and space installs the files.
func TestSettingsFilesMissing(t *testing.T) {
	f := newFake()
	f.snap.Settings.Skills[0].Installed = false
	m := settingsModel(f, 120, 34, false, rowCtxtra)
	got := screen(m)
	if !strings.Contains(got, "ctxtra skill                  enabled, files missing") || !strings.Contains(got, "space install files") {
		t.Fatalf("the row doesn't say that the files are missing:\n%s", got)
	}
	press(m, kSpace)
	if want := []string{"install ctxtra"}; !slices.Equal(f.changes, want) {
		t.Errorf("changes %q, want %q", f.changes, want)
	}
	if got := screen(m); !strings.Contains(got, "Installed the files of ctxtra.") {
		t.Errorf("after installing:\n%s", got)
	}
}

// A change that fails says why, and the screen keeps what it showed.
func TestSettingsChangeFails(t *testing.T) {
	f := newFake()
	f.changeErr = errors.New("the config can't be read: line 3: bad\nfix it first")
	m := settingsModel(f, 120, 34, false, rowFollow)
	press(m, kSpace)
	got := screen(m)
	if !strings.Contains(got, "Nothing changed: the config can't be read: line 3: bad") || !strings.Contains(got, "fix it first") {
		t.Errorf("the error isn't shown:\n%s", got)
	}
	if !strings.Contains(got, "enabled") {
		t.Errorf("the row changed:\n%s", got)
	}
}

// v shows the skill as skill show prints it, in a pane that scrolls; esc
// closes it.
func TestSettingsViewSkill(t *testing.T) {
	m := settingsModel(newFake(), 90, 26, false, rowFollow)
	press(m, typed("v")...)
	got := screen(m)
	if !strings.Contains(got, "Skill ctxtra-follow") || !strings.Contains(got, "name: ctxtra-follow") {
		t.Fatalf("v doesn't show the skill:\n%s", got)
	}
	if !strings.Contains(got, `\u001b[31mred`) {
		t.Errorf("escapes aren't shown as text:\n%s", got)
	}
	press(m, kHalfDown)
	if got := screen(m); strings.Contains(got, "name: ctxtra-follow") {
		t.Errorf("ctrl+d doesn't scroll:\n%s", got)
	}
	press(m, srcKey("G"))
	if got := screen(m); !strings.Contains(got, "Line 60 of the sample skill") {
		t.Errorf("end doesn't show the last line:\n%s", got)
	}
	press(m, kEsc)
	if len(m.dialogs) != 0 {
		t.Error("esc doesn't close the skill")
	}
}

// The screen in a running program: enable a disabled skill and change a
// limit.
func TestSettingsRun(t *testing.T) {
	f := newFake()
	f.snap.Settings.Skills[1].Enabled = false
	tm := teatest.NewTestModel(t, newModel(&app{backend: f, ctx: t.Context(), now: func() time.Time { return now }}, true),
		teatest.WithInitialTermSize(120, 34))
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("5 sources")) })
	for range 5 {
		tm.Send(kDown)
	}
	tm.Send(kTab)
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("AGENTS")) })
	for range rowFollow {
		tm.Send(kDown)
	}
	tm.Send(kSpace)
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool {
		return bytes.Contains(b, []byte("Enabled ctxtra-follow: new sessions get it."))
	})
	for range rowFollow - rowMaxChars {
		tm.Send(kUp)
	}
	tm.Send(kEnter)
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("Change max-ctx-chars")) })
	tm.Send(kCtrlU)
	tm.Type("1000")
	tm.Send(kEnter)
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("Set max-ctx-chars to 1000.")) })
	tm.Send(kCtrlC)
	tm.WaitFinished(t, teatest.WithFinalTimeout(5*time.Second))
	if want := []string{"install ctxtra-follow", "set max-ctx-chars 1000"}; !slices.Equal(f.changes, want) {
		t.Errorf("changes %q, want %q", f.changes, want)
	}
}

// A change waits for the snapshot that shows the last one: a second space
// before it changes nothing.
func TestSettingsKeysBeforeSnapshot(t *testing.T) {
	f := newFake()
	m := settingsModel(f, 120, 34, false, rowCtxtra)
	_, cmd := m.Update(kSpace)
	_, next := m.Update(cmd())
	press(m, kSpace)
	if want := []string{"remove ctxtra"}; !slices.Equal(f.changes, want) {
		t.Fatalf("changes %q before the snapshot, want %q", f.changes, want)
	}
	run(m, next)
	press(m, kSpace)
	if want := []string{"remove ctxtra", "install ctxtra"}; !slices.Equal(f.changes, want) {
		t.Errorf("changes %q after the snapshot, want %q", f.changes, want)
	}
}

// Pasted text goes into the field, without control characters.
func TestSettingsPaste(t *testing.T) {
	f := newFake()
	m := settingsModel(f, 120, 34, false, rowMaxChars)
	press(m, kEnter, kCtrlU)
	m.Update(tea.PasteMsg{Content: "12\x0734\n"})
	press(m, kEnter)
	if want := []string{"set max-ctx-chars 1234"}; !slices.Equal(f.changes, want) {
		t.Errorf("changes %q, want %q", f.changes, want)
	}
	// Lines stay apart: config set refuses the value.
	press(m, kEnter, kCtrlU)
	m.Update(tea.PasteMsg{Content: "12\n34"})
	press(m, kEnter)
	if len(f.changes) != 1 || !strings.Contains(screen(m), "must be a whole number") {
		t.Errorf("changes %q after pasting two lines", f.changes)
	}
}

// A snapshot that was taken before the change ends doesn't end the wait.
func TestSettingsEarlierSnapshot(t *testing.T) {
	f := newFake()
	m := settingsModel(f, 120, 34, false, rowCtxtra)
	_, cmd := m.Update(kSpace)
	m.Update(cmd())
	early := f.snap
	early.Taken = now.Add(-time.Second)
	m.Update(snapshotMsg{&early, nil})
	press(m, kSpace)
	if want := []string{"remove ctxtra"}; !slices.Equal(f.changes, want) {
		t.Errorf("changes %q, want %q", f.changes, want)
	}
}

// The skill's pane leaves the key bar in view, also at the smallest size.
func TestSettingsViewKeys(t *testing.T) {
	m := settingsModel(newFake(), 90, 26, false, rowCtxtra)
	press(m, typed("v")...)
	if got := screen(m); !strings.Contains(got, "esc close") {
		t.Errorf("the key bar is hidden:\n%s", got)
	}
}

// enter typed after a save, before the dialog closes, saves nothing more.
func TestSettingsEnterBeforeClose(t *testing.T) {
	f := newFake()
	m := settingsModel(f, 120, 34, false, rowMaxChars)
	press(m, kEnter)
	_, cmd := m.Update(kEnter)
	m.Update(cmd())
	press(m, kEnter)
	if len(f.changes) != 1 {
		t.Errorf("changes %q, want one", f.changes)
	}
}
