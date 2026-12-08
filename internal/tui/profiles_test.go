package tui

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/exp/teatest/v2"
)

// toProfiles opens Profiles from the menu.
func toProfiles(m *model) {
	press(m, kDown, kDown, kDown, kDown, kDown, kDown, kEnter)
}

// noneStored is the fake with no stored selection and no active profile.
func noneStored() *fake {
	f := newFake()
	f.snap.Profiles.Stored, f.snap.Profiles.Active, f.snap.Profiles.From = nil, nil, FromNothing
	return f
}

func TestProfilesFrames(t *testing.T) {
	for _, tc := range []struct {
		name string
		w, h int
	}{{"profiles_dark_120x34", 120, 34}, {"profiles_dark_90x26", 90, 26}} {
		m := testModel(newFake(), tc.w, tc.h, false)
		toProfiles(m)
		press(m, kDown, kDown, kSpace)
		frame := m.render()
		checkFrame(t, frame, tc.w, tc.h)
		golden(t, tc.name, frame)
	}
}

func TestProfilesShow(t *testing.T) {
	m := testModel(newFake(), 120, 34, true)
	toProfiles(m)
	press(m, kDown)
	s := screenText(t, m, 120, 34)
	for _, want := range []string{"These are the profiles your bindings name in ~/.config/ctxtra/config.yaml.",
		"[x]   iam", "iam-work, iam-repos", "iam: used by iam-work, iam-repos; adds instructions: ~/ctx/iam/*.md", "[ ]   billing",
		"Stored: iam", "~/.local/state/ctxtra/profiles.json", "Active now: iam, from the stored selection.",
		"CTXTRA_PROFILES overrides it for one launch", "until they end or you run /clear"} {
		if !strings.Contains(s, want) {
			t.Errorf("Profiles doesn't show %q:\n%s", want, s)
		}
	}
}

// Checking iam and pressing enter stores iam.
func TestProfilesSave(t *testing.T) {
	f := noneStored()
	m := testModel(f, 120, 34, true)
	toProfiles(m)
	press(m, kDown, kSpace)
	if s := screenText(t, m, 120, 34); !strings.Contains(s, "1 change not saved") || !strings.Contains(s, "Save iam   now: none") {
		t.Errorf("the change isn't shown:\n%s", s)
	}
	if len(f.saved) != 0 {
		t.Fatal("space saved")
	}
	press(m, kEnter)
	if want := [][]string{{"iam"}}; !slices.EqualFunc(f.saved, want, slices.Equal) {
		t.Errorf("saved %q, want %q", f.saved, want)
	}
	s := screenText(t, m, 120, 34)
	if !strings.Contains(s, "Saved: iam.") || strings.Contains(s, "not saved") || !strings.Contains(s, "Stored: iam") {
		t.Errorf("after the save:\n%s", s)
	}
	// Nothing changed: enter saves nothing.
	press(m, kEnter)
	if len(f.saved) != 1 {
		t.Errorf("enter without a change saved: %q", f.saved)
	}
}

// Unchecking everything clears the selection.
func TestProfilesClear(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, true)
	toProfiles(m)
	press(m, kDown, kDown, kSpace, kC, kEnter)
	if want := [][]string{{}}; !slices.EqualFunc(f.saved, want, slices.Equal) {
		t.Errorf("saved %q, want an empty selection", f.saved)
	}
}

// Leaving with esc or tab drops what isn't saved, and says so.
func TestProfilesLeaveWithoutSaving(t *testing.T) {
	for name, k := range map[string]tea.KeyPressMsg{"esc": kEsc, "tab": kTab} {
		t.Run(name, func(t *testing.T) {
			f := noneStored()
			m := testModel(f, 120, 34, true)
			toProfiles(m)
			press(m, kDown, kSpace, k)
			if m.onScreen {
				t.Error("the keyboard stays on the screen")
			}
			if len(f.saved) != 0 {
				t.Errorf("leaving saved %q", f.saved)
			}
			s := screenText(t, m, 120, 34)
			if !strings.Contains(s, "Your change wasn't saved") || strings.Contains(s, "not saved ") || !strings.Contains(s, "[ ]   iam") {
				t.Errorf("the dropped change isn't said:\n%s", s)
			}
			// Coming back, the stored selection is checked.
			press(m, kEnter, kEnter)
			if len(f.saved) != 0 {
				t.Errorf("enter after coming back saved %q", f.saved)
			}
		})
	}
}

// CTXTRA_PROFILES sets the active profiles; the stored selection is shown
// apart.
func TestProfilesFromEnvironment(t *testing.T) {
	f := newFake()
	f.snap.Profiles.Active, f.snap.Profiles.From = lines("oncall"), FromEnv
	m := testModel(f, 120, 34, true)
	toProfiles(m)
	s := screenText(t, m, 120, 34)
	if !strings.Contains(s, "Active now: oncall, from CTXTRA_PROFILES") || !strings.Contains(s, "Stored: iam") || !strings.Contains(s, "[x]   iam") {
		t.Errorf("the origin isn't shown:\n%s", s)
	}
}

// A selection file that can't be read is shown, and a save that it
// refuses says why.
func TestProfilesUnreadable(t *testing.T) {
	f := noneStored()
	f.snap.Profiles.StoredErr = NewLine("~/.local/state/ctxtra/profiles.json is not a valid profile selection: invalid character 'i'")
	f.saveErr = errors.New("~/.local/state/ctxtra/profiles.json is not a valid profile selection: invalid character 'i'")
	m := testModel(f, 120, 34, true)
	toProfiles(m)
	press(m, kDown, kSpace, kEnter)
	s := screenText(t, m, 120, 34)
	if !strings.Contains(s, "✕ ~/.local/state/ctxtra/profiles.json is not a valid profile selection") ||
		!strings.Contains(s, "Saving won't overwrite it") || !strings.Contains(s, "Not saved: ~/.local/state/ctxtra/profiles.json") {
		t.Errorf("the unreadable file isn't shown:\n%s", s)
	}
	if !strings.Contains(s, "1 change not saved") {
		t.Errorf("a failed save drops the change:\n%s", s)
	}
}

// A stored name that no binding uses is listed, so that it can be
// unchecked.
func TestProfilesUnused(t *testing.T) {
	f := newFake()
	f.snap.Profiles.Profiles = append(f.snap.Profiles.Profiles, Profile{Name: NewLine("oncal")})
	f.snap.Profiles.Stored = lines("iam", "oncal")
	m := testModel(f, 120, 34, true)
	toProfiles(m)
	if s := screenText(t, m, 120, 34); !strings.Contains(s, "[x]   oncal") || !strings.Contains(s, "no binding uses it") {
		t.Errorf("the unused name isn't shown:\n%s", s)
	}
}

// In a running program: check a profile and save it.
func TestProfilesRun(t *testing.T) {
	f := noneStored()
	tm := teatest.NewTestModel(t, newModel(&app{backend: f, ctx: t.Context(), now: time.Now}, true), teatest.WithInitialTermSize(120, 34))
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("Home isn't built yet")) }, teatest.WithDuration(10*time.Second))
	for _, k := range []tea.KeyPressMsg{kDown, kDown, kDown, kDown, kDown, kDown, kEnter, kDown, kSpace, kEnter} {
		tm.Send(k)
	}
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("Saved: iam.")) }, teatest.WithDuration(10*time.Second))
	tm.Send(kCtrlC)
	m := tm.FinalModel(t, teatest.WithFinalTimeout(5*time.Second)).(*model)
	if s := screenText(t, m, 120, 34); !strings.Contains(s, "Saved: iam.") {
		t.Errorf("the save isn't said:\n%s", s)
	}
	if want := [][]string{{"iam"}}; !slices.EqualFunc(f.saved, want, slices.Equal) {
		t.Errorf("saved %q, want %q", f.saved, want)
	}
}

// At 90×26, down past the last row shows the notes at the end.
func TestProfilesScrollToNotes(t *testing.T) {
	m := testModel(newFake(), 90, 26, true)
	toProfiles(m)
	if s := screenText(t, m, 90, 26); !strings.Contains(s, "Active now: iam") {
		t.Errorf("the origin isn't in view:\n%s", s)
	}
	for range 20 {
		press(m, kDown)
		screenText(t, m, 90, 26)
	}
	s := screenText(t, m, 90, 26)
	if !strings.Contains(s, "/clear") || !strings.Contains(s, "CTXTRA_PROFILES=oncall claude") {
		t.Errorf("the notes can't be reached:\n%s", s)
	}
	for range 20 {
		press(m, kUp)
		screenText(t, m, 90, 26)
	}
	if s := screenText(t, m, 90, 26); !strings.Contains(s, "These are the profiles") {
		t.Errorf("up doesn't return to the top:\n%s", s)
	}
}

// While a save runs, the boxes don't change, and leaving drops nothing.
func TestProfilesWhileSaving(t *testing.T) {
	f := noneStored()
	m := testModel(f, 120, 34, true)
	toProfiles(m)
	press(m, kDown, kSpace)
	s := m.screens[Profiles].(*profilesScreen)
	_, cmd := m.Update(kEnter)
	if !s.saving || cmd == nil {
		t.Fatal("enter doesn't save")
	}
	press(m, kSpace, kC)
	if got := s.checked(); !slices.Equal(got, []string{"iam"}) {
		t.Errorf("boxes changed while saving: %q", got)
	}
	press(m, kEsc)
	if strings.Contains(screenText(t, m, 120, 34), "wasn't saved") {
		t.Error("leaving while saving says the change was dropped")
	}
	run(m, cmd)
	if want := [][]string{{"iam"}}; !slices.EqualFunc(f.saved, want, slices.Equal) {
		t.Errorf("saved %q", f.saved)
	}
}

// Right after a save, before the snapshot reads it back, nothing is
// unsaved: leaving says nothing was dropped.
func TestProfilesAfterSave(t *testing.T) {
	f := noneStored()
	m := testModel(f, 120, 34, true)
	toProfiles(m)
	press(m, kDown, kSpace)
	s := m.screens[Profiles].(*profilesScreen)
	_, save := m.Update(kEnter)
	m.Update(save()) // the save ends; its reload isn't run
	if s.dirty() {
		t.Error("the saved selection counts as a change")
	}
	press(m, kEsc)
	if txt := screenText(t, m, 120, 34); strings.Contains(txt, "wasn't saved") || !strings.Contains(txt, "Saved: iam.") {
		t.Errorf("after the save:\n%s", txt)
	}
}

// Leaving from the end of the screen shows the note at the top.
func TestProfilesDropFromFooter(t *testing.T) {
	m := testModel(noneStored(), 90, 26, true)
	toProfiles(m)
	press(m, kDown, kSpace)
	for range 20 {
		press(m, kDown)
		screenText(t, m, 90, 26)
	}
	press(m, kEsc)
	if s := screenText(t, m, 90, 26); !strings.Contains(s, "Your change wasn't saved") {
		t.Errorf("the note isn't in view:\n%s", s)
	}
}

// space brings the row it changes into view.
func TestProfilesToggleInView(t *testing.T) {
	m := testModel(newFake(), 90, 26, true)
	toProfiles(m)
	for range 20 {
		press(m, kDown)
		screenText(t, m, 90, 26)
	}
	press(m, kSpace)
	if s := screenText(t, m, 90, 26); !strings.Contains(s, "oncall        oncall") {
		t.Errorf("the changed row isn't in view:\n%s", s)
	}
}

// A snapshot read before a save ended doesn't take back the saved
// selection.
func TestProfilesSnapshotBeforeSave(t *testing.T) {
	f := noneStored()
	m := testModel(f, 120, 34, true)
	toProfiles(m)
	old, _ := f.Snapshot(t.Context())
	press(m, kDown, kSpace)
	_, save := m.Update(kEnter)
	m.app.now = func() time.Time { return now.Add(time.Second) }
	m.Update(save())
	m.Update(snapshotMsg{old, nil})
	s := m.screens[Profiles].(*profilesScreen)
	if s.dirty() || !slices.Equal(strs(s.data.Stored), []string{"iam"}) {
		t.Errorf("the old snapshot took back the save: stored %q, checked %q", strs(s.data.Stored), s.checked())
	}
	press(m, kDown, kSpace, kEnter)
	if want := [][]string{{"iam"}, {"iam", "oncall"}}; !slices.EqualFunc(f.saved, want, slices.Equal) {
		t.Errorf("saved %q, want %q", f.saved, want)
	}
}
