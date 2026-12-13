package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// quits reports whether cmd ends the app now.
func quits(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	switch msg := cmd().(type) {
	case tea.QuitMsg:
		return true
	case tea.BatchMsg:
		for _, c := range msg {
			if quits(c) {
				return true
			}
		}
	}
	return false
}

// q and ctrl+c wait for a write in flight, show it, and quit when it ends.
func TestQuitWaitsForWrites(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{kQ, kCtrlC} {
		t.Run(k.String(), func(t *testing.T) {
			f := newFake()
			m := testModel(f, 120, 34, false)
			m.quitWait = 0
			open(m, Agents)
			_, setup := m.Update(kEnter)
			press(m, kTab) // the menu has the keyboard: q quits there
			_, cmd := m.Update(k)
			if quits(cmd) || !m.quitting {
				t.Fatal("the app quits while a setup runs")
			}
			if s := ansi.Strip(m.render()); !strings.Contains(s, "Quitting") || !strings.Contains(s, "setting up cursor…") {
				t.Errorf("the wait isn't shown:\n%s", s)
			}
			// Keys do nothing meanwhile.
			press(m, kEnter, kDown)
			if len(f.setups) != 0 {
				t.Errorf("keys work while quitting: %q", f.setups)
			}
			_, cmd = m.Update(setup())
			if !quits(cmd) {
				t.Error("the app doesn't quit when the write ends")
			}
			if len(f.setups) != 1 {
				t.Errorf("setups %q", f.setups)
			}
		})
	}
}

// A stuck write: the app quits at the deadline.
func TestQuitDeadline(t *testing.T) {
	m := testModel(newFake(), 120, 34, false)
	m.quitWait = 0
	open(m, Agents)
	m.Update(kEnter) // the setup never ends
	press(m, kTab)
	// The wait is a timer: its command fires once.
	_, cmd := m.Update(kQ)
	if msg := cmd(); msg != (quitDeadlineMsg{}) {
		t.Fatalf("the wait ends with %T", msg)
	}
	if _, cmd := m.Update(quitDeadlineMsg{}); !quits(cmd) {
		t.Error("the app doesn't quit at the deadline")
	}
}

// Without writes, q quits at once; a write that ended no longer counts.
func TestQuitWithoutWrites(t *testing.T) {
	m := testModel(newFake(), 120, 34, false)
	open(m, Agents)
	press(m, kEnter, kTab)
	if _, cmd := m.Update(kQ); !quits(cmd) {
		t.Error("q doesn't quit at once after the setup ended")
	}
}

// Keys queued after a quit, before Bubble Tea ends, start no write.
func TestQuitIgnoresQueuedKeys(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, false)
	open(m, Agents)
	if _, cmd := m.Update(kCtrlC); !quits(cmd) {
		t.Fatal("ctrl+c doesn't quit")
	}
	press(m, kEnter)
	if len(f.setups) != 0 || len(m.app.writes) != 0 {
		t.Errorf("enter after a quit started a write: %q", f.setups)
	}
}

// Writes on two screens, the first of which fails: the app quits when the
// last one ends. Doctor's fix counts after its dialog closed.
func TestQuitWaitsForEveryWrite(t *testing.T) {
	f := newFake()
	f.setupErr = errors.New("permission denied")
	m := testModel(f, 120, 34, false)
	m.quitWait = 0
	open(m, Doctor)
	press(m, kEnter)
	_, fix := m.Update(kEnter)
	press(m, kEsc, kTab)
	open(m, Agents)
	_, setup := m.Update(kEnter)
	if len(m.app.writes) != 2 {
		t.Fatalf("%d writes run, want 2", len(m.app.writes))
	}
	press(m, kTab)
	if _, cmd := m.Update(kQ); quits(cmd) {
		t.Fatal("the app quits while writes run")
	}
	if s := ansi.Strip(m.render()); !strings.Contains(s, "doctor: download…") || !strings.Contains(s, "setting up cursor…") {
		t.Errorf("the writes aren't shown:\n%s", s)
	}
	if _, cmd := m.Update(setup()); quits(cmd) {
		t.Error("the app quits while the fix runs")
	}
	if _, cmd := m.Update(fix()); !quits(cmd) {
		t.Error("the app doesn't quit when the last write ends")
	}
}

// In a terminal that is too small, the wait says so instead of the size.
func TestQuitTooSmall(t *testing.T) {
	m := testModel(newFake(), 120, 34, false)
	m.quitWait = 0
	open(m, Agents)
	m.Update(kEnter)
	m.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
	m.Update(kCtrlC)
	if s := m.render(); !strings.Contains(s, "quitting when the writes end") {
		t.Errorf("a small terminal shows %q while quitting", s)
	}
}

// SIGINT doesn't end the app: it comes from ctrl+c in a sign-in that runs
// in the terminal, after which the app goes on.
func TestInterruptIgnored(t *testing.T) {
	if msg := ignoreInterrupt(nil, tea.InterruptMsg{}); msg != nil {
		t.Errorf("the interrupt passes: %#v", msg)
	}
	if msg := ignoreInterrupt(nil, tea.QuitMsg{}); msg != (tea.QuitMsg{}) {
		t.Errorf("a quit is dropped: %#v", msg)
	}
}

func TestQuitWaitsForSettingsSkillEnable(t *testing.T) {
	f := newFake()
	f.snap.Settings.Skills[1].Enabled = false
	m := settingsModel(f, 120, 34, true, rowFollow)
	m.quitWait = 0
	_, enable := m.Update(kSpace)
	if enable == nil || len(m.app.writes) != 1 {
		t.Fatal("skill enable is not registered as a write")
	}
	if _, cmd := m.Update(kCtrlC); quits(cmd) || !m.quitting {
		t.Fatal("ctrl+c quits before the skill enable finishes")
	}
	if len(f.changes) != 0 {
		t.Fatal("skill enable did not stay in its command")
	}
	if _, cmd := m.Update(enable()); !quits(cmd) {
		t.Fatal("the app does not quit when the skill enable finishes")
	}
	if len(f.changes) != 1 || f.changes[0] != "install ctxtra-follow" {
		t.Fatalf("changes %q", f.changes)
	}
}
