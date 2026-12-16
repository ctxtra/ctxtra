package tui

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// startText is the screen's body without colors, trimmed at the right.
func startText(m *model) string {
	var out []string
	for _, l := range strings.Split(ansi.Strip(m.render()), "\n") {
		out = append(out, strings.TrimRight(string([]rune(l)[menuWidth:]), " "))
	}
	return strings.Join(out, "\n")
}

// startLine is the line of the screen that contains s, "" for none.
func startLine(m *model, s string) string {
	for _, l := range strings.Split(startText(m), "\n") {
		if strings.Contains(l, s) {
			return l
		}
	}
	return ""
}

// A new user gets every agent found and every skill not enabled, checked,
// with a note only where there is something to know.
func TestStartDefault(t *testing.T) {
	m := testModel(newFake().notUsed(), 120, 34, false)
	if m.cur != Start || !m.onScreen {
		t.Fatalf("opened %s (on screen %v), want Get started with the keyboard", def(m.cur).title, m.onScreen)
	}
	for _, want := range []string{"[x] claude-code", "[x] codex", "[x] cursor", "[x] ctxtra ", "[x] ctxtra-follow"} {
		if startLine(m, want) == "" {
			t.Errorf("no row %q:\n%s", want, startText(m))
		}
	}
	if l := startLine(m, "[x] codex"); !strings.Contains(l, "trust the hook once in /hooks") {
		t.Errorf("codex row %q has no note", l)
	}
	if l := startLine(m, "[x] ctxtra "); !strings.Contains(l, "manage ctxtra from your agents") {
		t.Errorf("ctxtra row %q has no description", l)
	}
	if l := startLine(m, "[x] cursor"); strings.TrimSpace(strings.SplitN(l, "cursor", 2)[1]) != "" {
		t.Errorf("cursor row %q has a note", l)
	}
	for _, want := range []string{"Set up 3 agents and 2 skills", "ctxtra isn't set up yet", "Nothing is written into your repositories."} {
		if startLine(m, want) == "" {
			t.Errorf("no %q:\n%s", want, startText(m))
		}
	}
	if strings.Contains(startText(m), "~/.") {
		t.Errorf("the screen shows a folder:\n%s", startText(m))
	}
}

// The button counts what enter does.
func TestStartLabel(t *testing.T) {
	m := testModel(newFake().notUsed(), 120, 34, false)
	for _, tc := range []struct {
		keys []tea.KeyPressMsg
		want string
	}{
		{[]tea.KeyPressMsg{kDown, kDown, kDown, kSpace}, "Set up 3 agents and 1 skill"},
		{[]tea.KeyPressMsg{kDown, kSpace}, "Set up 3 agents"},
		{[]tea.KeyPressMsg{kUp, kUp, kSpace, kUp, kSpace}, "Set up 1 agent"},
		{[]tea.KeyPressMsg{kUp, kSpace, kDown, kDown, kDown, kSpace}, "Enable 1 skill"},
		{[]tea.KeyPressMsg{kDown, kSpace}, "Enable 2 skills"},
	} {
		press(m, tc.keys...)
		if startLine(m, "enter  "+tc.want) == "" {
			t.Fatalf("after %d keys, no button %q:\n%s", len(tc.keys), tc.want, startText(m))
		}
	}
}

// With nothing checked, enter does nothing and the button is inactive.
func TestStartNothingChecked(t *testing.T) {
	f := newFake().notUsed()
	m := testModel(f, 120, 34, false)
	for range 5 {
		press(m, kSpace, kDown)
	}
	if startLine(m, "[x]") != "" {
		t.Fatalf("a row is still checked:\n%s", startText(m))
	}
	before := m.render()
	if !strings.Contains(ansi.Strip(before), "enter  Nothing checked") {
		t.Fatalf("no inactive button:\n%s", startText(m))
	}
	active := theme.Dark().Button("enter", "Nothing checked", true, theme.Dark().Bg)
	if strings.Contains(before, active) {
		t.Error("the button is drawn active with nothing checked")
	}
	press(m, kEnter)
	if len(f.setups) > 0 || len(f.changes) > 0 || len(m.app.writes) > 0 || m.cur != Start {
		t.Errorf("enter with nothing checked: setups %v, changes %v, %d writes, screen %s", f.setups, f.changes, len(m.app.writes), def(m.cur).title)
	}
}

// One agent fails: each row shows what it did, the controls go inactive,
// the screen stays, and enter opens Sources. As Bubble Tea runs the app.
func TestStartRun(t *testing.T) {
	f := newFake().notUsed()
	f.failSetup = map[string]error{"cursor": errors.New("can't write ~/.cursor/hooks.json: permission denied")}
	tm := teatest.NewTestModel(t, newModel(&app{backend: f, ctx: t.Context(), now: func() time.Time { return now }}, true),
		teatest.WithInitialTermSize(120, 34))
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("Set up 3 agents and 2 skills")) })
	tm.Send(kEnter)
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("opens Sources")) }, teatest.WithDuration(5*time.Second))
	tm.Send(kQ)
	m := tm.FinalModel(t, teatest.WithFinalTimeout(5*time.Second)).(*model)
	// The screen as it was before q.
	m.quitting = false

	if want := []string{"claude-code", "codex", "cursor"}; !slices.Equal(f.setups, want) {
		t.Errorf("set up %v, want %v", f.setups, want)
	}
	if want := []string{"install ctxtra", "install ctxtra-follow"}; !slices.Equal(f.changes, want) {
		t.Errorf("changes %v, want %v", f.changes, want)
	}
	for row, want := range map[string]string{
		"claude-code":   "✓ set up",
		"codex":         "✓ set up · trust the hook once in /hooks",
		"cursor":        "✕ can't write ~/.cursor/hooks.json: permission denied",
		"ctxtra-follow": "✓ enabled",
	} {
		if l := startLine(m, "[x] "+row); !strings.Contains(l, want) {
			t.Errorf("row %q, want %q", l, want)
		}
	}
	if startLine(m, "Some steps failed. Try again in Settings.") == "" || startLine(m, "[enter  Set up 3 agents and 2 skills]") == "" {
		t.Errorf("no help line or no inactive button:\n%s", startText(m))
	}
	if m.cur != Start || menuOrder(m.start)[0] != Start {
		t.Errorf("after setup, screen %s, menu %v, want Get started first", def(m.cur).title, menuOrder(m.start))
	}
	if m.snap.NoAgentSetUp || f.readCount() < 2 {
		t.Errorf("the snapshot wasn't read again after setup (%d reads)", f.readCount())
	}
	if startLine(m, "ctxtra isn't set up yet") != "" {
		t.Error("the title row still says ctxtra isn't set up")
	}
}

// Every checked row succeeds: Done, and a reload doesn't bring the rows
// back.
func TestStartDone(t *testing.T) {
	f := newFake().notUsed()
	m := testModel(f, 120, 34, false)
	press(m, kEnter, kCtrlR)
	if startLine(m, "Done. Change agents and skills in Settings.") == "" {
		t.Fatalf("no done line:\n%s", startText(m))
	}
	if startLine(m, "✓ enabled") == "" || len(m.app.writes) > 0 {
		t.Errorf("rows lost their results after a reload, or writes are left (%d):\n%s", len(m.app.writes), startText(m))
	}
	// The checkboxes don't change, and enter opens Sources.
	before := startText(m)
	press(m, kDown, kSpace, kUp)
	if after := startText(m); after != before {
		t.Errorf("keys changed the done screen:\n%s", after)
	}
	press(m, kEnter)
	if m.cur != Sources {
		t.Errorf("enter opened %s, want Sources", def(m.cur).title)
	}
}

// While it runs, the row being set up says so and the button is inactive.
func TestStartProgress(t *testing.T) {
	f := newFake().notUsed()
	m := testModel(f, 120, 34, false)
	_, cmd := m.Update(kEnter)
	if l := startLine(m, "claude-code"); !strings.Contains(l, "setting up…") {
		t.Errorf("row %q, want setting up…", l)
	}
	if startLine(m, "enter  Setting up…") == "" {
		t.Errorf("no running button:\n%s", startText(m))
	}
	press(m, kSpace)
	if startLine(m, "[ ]") != "" {
		t.Error("space unchecked a row while setting up")
	}
	run(m, cmd)
	if startLine(m, "Done.") == "" {
		t.Errorf("not done after the writes:\n%s", startText(m))
	}
}

// Get started is in the menu only in a run that saw no agent set up, and
// stays after setup.
func TestStartVisible(t *testing.T) {
	m := testModel(newFake(), 120, 34, false)
	if slices.Contains(menuOrder(m.start), Start) || m.cur != Sources {
		t.Fatalf("an existing user gets Get started: menu %v, screen %s", menuOrder(m.start), def(m.cur).title)
	}
	m.Update(goToMsg{screen: Start})
	if m.cur == Start {
		t.Fatal("a link opens a hidden Get started")
	}
	if strings.Contains(ansi.Strip(m.render()), "Get started") {
		t.Error("the menu shows Get started")
	}

	f := newFake().notUsed()
	m = testModel(f, 120, 34, false)
	if order := menuOrder(m.start); order[0] != Start || order[1] != separator || order[2] != Sources {
		t.Fatalf("menu %v, want Get started first", order)
	}
	f.snap.NoAgentSetUp = false
	press(m, kCtrlR)
	if !slices.Contains(menuOrder(m.start), Start) {
		t.Fatal("Get started left the menu after setup")
	}
	press(m, kEsc, kDown)
	if m.cur != Sources {
		t.Errorf("down from Get started is %s, want Sources", def(m.cur).title)
	}
}

func TestStartGolden(t *testing.T) {
	for _, tc := range []struct {
		name         string
		w, h         int
		light, plain bool
		done, many   bool
	}{
		{name: "start_dark_120x34", w: 120, h: 34},
		{name: "start_light_120x34", w: 120, h: 34, light: true},
		{name: "start_nocolor_120x34", w: 120, h: 34, plain: true},
		{name: "start_dark_90x26", w: 90, h: 26},
		{name: "start_done_dark_120x34", w: 120, h: 34, done: true},
		{name: "start_done_nocolor_90x26", w: 90, h: 26, plain: true, done: true},
		{name: "start_many_dark_90x26", w: 90, h: 26, many: true},
		{name: "start_many_done_dark_90x26", w: 90, h: 26, many: true, done: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake().bare().notUsed()
			f.failSetup = map[string]error{"cursor": errors.New("can't write ~/.cursor/hooks.json: permission denied")}
			if tc.many {
				f = manyAgents()
			}
			m := testModel(f, tc.w, tc.h, tc.plain)
			if tc.light {
				m.Update(tea.BackgroundColorMsg{Color: theme.Light().Bg})
			}
			if tc.done {
				press(m, kDown, kDown, kDown, kDown, kSpace, kEnter)
			}
			frame := m.render()
			checkFrame(t, frame, tc.w, tc.h)
			golden(t, tc.name, frame)
		})
	}
}

// runStart runs the app over f as Bubble Tea does, presses keys on Get
// started, quits, and returns the model as it was before q.
func runStart(t *testing.T, f *fake, w, h int, keys ...tea.KeyPressMsg) *model {
	t.Helper()
	tm := teatest.NewTestModel(t, newModel(&app{backend: f, ctx: t.Context(), now: func() time.Time { return now }}, true),
		teatest.WithInitialTermSize(w, h))
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("ctxtra's skills")) })
	for _, k := range keys {
		tm.Send(k)
	}
	tm.Send(kQ)
	m := tm.FinalModel(t, teatest.WithFinalTimeout(5*time.Second)).(*model)
	m.quitting = false
	return m
}

// The label follows the checkboxes, and enter with nothing checked does
// nothing, as Bubble Tea runs the app.
func TestStartRunKeys(t *testing.T) {
	m := runStart(t, newFake().notUsed(), 120, 34, kSpace, kDown, kDown, kDown, kSpace)
	if startLine(m, "enter  Set up 2 agents and 1 skill") == "" {
		t.Errorf("no button for 2 agents and 1 skill:\n%s", startText(m))
	}
	f := newFake().notUsed()
	m = runStart(t, f, 120, 34, kSpace, kDown, kSpace, kDown, kSpace, kDown, kSpace, kDown, kSpace, kEnter)
	if len(f.setups) > 0 || len(f.changes) > 0 || m.screens[Start].(*start).running || startLine(m, "[enter  Nothing checked]") == "" {
		t.Errorf("enter with nothing checked: setups %v, changes %v:\n%s", f.setups, f.changes, startText(m))
	}
}

// manyAgents is a new user with eleven agents found.
func manyAgents() *fake {
	f := newFake().bare().notUsed()
	var as []Agent
	for _, n := range []string{"antigravity", "claude-code", "codex", "cursor", "devin", "dsh", "github-copilot", "hermes-agent", "muse", "opencode", "pi"} {
		as = append(as, Agent{Name: NewLine(n), ID: n})
	}
	f.snap.Agents.Agents = as
	f.failSetup = map[string]error{}
	for _, n := range []string{"cursor", "devin", "pi"} {
		f.failSetup[n] = errors.New("can't write ~/." + n + "/hooks.json: permission denied, and the rest of a long error")
	}
	return f
}

// With many agents at 90×26 the button and the results' help always show:
// the rows scroll, with the selection and, once done, with ↑↓.
func TestStartScroll(t *testing.T) {
	m := testModel(manyAgents(), 90, 26, false)
	if startLine(m, "Set up 11 agents and 2 skills") == "" {
		t.Fatalf("no button at 90×26:\n%s", startText(m))
	}
	for range 12 {
		press(m, kDown)
	}
	if startLine(m, "ctxtra-follow") == "" || startLine(m, "Set up 11 agents and 2 skills") == "" {
		t.Fatalf("the selected last row or the button is cut:\n%s", startText(m))
	}
	press(m, kEnter)
	if startLine(m, "Some steps failed.") == "" || startLine(m, "opens Sources") == "" {
		t.Fatalf("no help line after the run at 90×26:\n%s", startText(m))
	}
	if startLine(m, "antigravity") == "" {
		t.Errorf("the run doesn't show the first rows:\n%s", startText(m))
	}
	for range 30 {
		press(m, kDown)
	}
	if startLine(m, "✓ enabled") == "" || startLine(m, "opens Sources") == "" {
		t.Errorf("↓ doesn't reach the last row:\n%s", startText(m))
	}
	checkFrame(t, m.render(), 90, 26)
}

// An agent whose setup record can't be read is offered.
func TestStartUnknown(t *testing.T) {
	f := newFake().notUsed()
	f.snap.Agents.Agents = []Agent{{Name: NewLine("codex"), ID: "codex", State: AgentUnknown}}
	m := testModel(f, 120, 34, false)
	if startLine(m, "[x] codex") == "" || startLine(m, "Set up 1 agent and 2 skills") == "" {
		t.Errorf("an agent with an unknown setup isn't offered:\n%s", startText(m))
	}
}
