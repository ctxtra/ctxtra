package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"charm.land/bubbles/v2/key"
	"github.com/charmbracelet/x/ansi"
)

func TestAgentsFrames(t *testing.T) {
	for _, tc := range []struct {
		name  string
		w, h  int
		plain bool
	}{
		{name: "agents_dark_120x34", w: 120, h: 34},
		{name: "agents_dark_90x26", w: 90, h: 26},
		{name: "agents_nocolor_120x34", w: 120, h: 34, plain: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := testModel(newFake(), tc.w, tc.h, tc.plain)
			open(m, Agents)
			frame := m.render()
			checkFrame(t, frame, tc.w, tc.h)
			golden(t, tc.name, frame)
		})
	}
}

// row is the line of agent name on the screen.
func row(m *model, name string) string {
	for _, l := range strings.Split(ansi.Strip(m.render()), "\n") {
		if strings.Contains(l, " "+name+" ") {
			return l
		}
	}
	return ""
}

// New agent, and Set up cursor: cursor isn't set up and was found since
// the last setup; enter sets it up with no dialog, and Home no longer
// lists it.
func TestAgentsSetUp(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, false)
	if r := row(m, "cursor"); r != "" {
		t.Fatalf("cursor on Home before Agents opens: %q", r)
	}
	if got := agentsAttention(m.snap); len(got) != 1 || got[0].Title.String() != "Set up cursor" {
		t.Errorf("Home items %+v", got)
	}
	open(m, Agents)
	if r := row(m, "cursor"); !strings.Contains(r, "not set up") || !strings.Contains(r, "found since the last setup") {
		t.Errorf("cursor's row %q", r)
	}
	press(m, kEnter)
	if len(f.setups) != 1 || f.setups[0] != "cursor" || len(m.dialogs) != 0 {
		t.Fatalf("setups %q, %d dialogs", f.setups, len(m.dialogs))
	}
	if r := row(m, "cursor"); !strings.Contains(r, "set up") || strings.Contains(r, "not set up") {
		t.Errorf("cursor's row after setup %q", r)
	}
	if got := agentsAttention(m.snap); len(got) != 0 || m.counts[Agents] != 0 {
		t.Errorf("Home items after setup %+v", got)
	}
	// What setup said stays below the list for that agent.
	if s := ansi.Strip(m.render()); !strings.Contains(s, "Setup said:") || !strings.Contains(s, "ctxtra is set up for cursor") {
		t.Errorf("setup's output isn't shown:\n%s", s)
	}
	press(m, kDown)
	if s := ansi.Strip(m.render()); strings.Contains(s, "ctxtra is set up for cursor") {
		t.Errorf("another agent shows cursor's setup output:\n%s", s)
	}
}

// Codex trust note: after setup, codex's row says that Codex asks to trust
// the hooks once.
func TestAgentsCodexNote(t *testing.T) {
	f := newFake()
	f.snap.Agents.Agents[2].State, f.snap.Agents.Agents[2].Note = AgentNotSetUp, Line{}
	m := testModel(f, 120, 34, false)
	open(m, Agents)
	press(m, kDown, kDown, kEnter)
	if r := row(m, "codex"); !strings.Contains(r, "Codex asks to trust the hooks once") {
		t.Errorf("codex's row %q", r)
	}
}

// A failed setup shows its error in the row, until the next setup.
func TestAgentsSetupFails(t *testing.T) {
	f := newFake()
	f.setupErr = errors.New("ctxtra setup: can't write ~/.cursor/hooks.json: permission denied\n\x1b[2J")
	m := testModel(f, 120, 34, false)
	open(m, Agents)
	press(m, kEnter)
	if r := row(m, "cursor"); !strings.Contains(r, "can't write") || !strings.Contains(r, "not set up") {
		t.Errorf("cursor's row %q", r)
	}
	if s := ansi.Strip(m.render()); !strings.Contains(s, `cursor: ctxtra setup: can't write ~/.cursor/hooks.json: permission denied\u000a\u001b[2J`) {
		t.Errorf("the whole error isn't shown:\n%s", s)
	}
	f.setupErr = nil
	press(m, kEnter)
	if r := row(m, "cursor"); strings.Contains(r, "permission denied") {
		t.Errorf("cursor's row keeps the error after a setup that worked: %q", r)
	}
}

// An agent whose plugin only the user enables: enter doesn't run setup.
func TestAgentsPluginOff(t *testing.T) {
	f := newFake()
	f.snap.Agents.Agents = append(f.snap.Agents.Agents, Agent{Name: NewLine("hermes-agent"), ID: "hermes-agent", State: AgentPluginOff,
		Note: NewLine("enable ctxtra's plugin: run hermes plugins enable ctxtra")})
	m := testModel(f, 120, 34, false)
	open(m, Agents)
	for range len(f.snap.Agents.Agents) - 1 {
		press(m, kDown)
	}
	if r := row(m, "hermes-agent"); !strings.Contains(r, "plugin off") || strings.Contains(r, "needs setup") {
		t.Errorf("hermes-agent's row %q", r)
	}
	if slices.ContainsFunc(m.screens[Agents].Keys(), func(k key.Binding) bool { return k.Help().Desc == "set up" }) {
		t.Error("the key bar offers setup")
	}
	press(m, kEnter)
	if len(f.setups) != 0 {
		t.Errorf("enter set up %q", f.setups)
	}
}
