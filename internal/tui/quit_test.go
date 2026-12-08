package tui

import (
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
	if _, cmd := m.Update(kQ); !quits(cmd) || m.quitting {
		t.Error("q doesn't quit at once after the setup ended")
	}
}
