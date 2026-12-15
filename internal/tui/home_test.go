package tui

import (
	"bytes"
	"encoding/base64"
	"errors"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/exp/teatest/v2"
)

var (
	kD = tea.KeyPressMsg{Code: 'd', Text: "d"}
	kF = tea.KeyPressMsg{Code: 'f', Text: "f"}
	kI = tea.KeyPressMsg{Code: 'i', Text: "i"}
	kN = tea.KeyPressMsg{Code: 'n', Text: "n"}
	kR = tea.KeyPressMsg{Code: 'r', Text: "r"}
	kS = tea.KeyPressMsg{Code: 's', Text: "s"}
	kX = tea.KeyPressMsg{Code: 'x', Text: "x"}
	kY = tea.KeyPressMsg{Code: 'y', Text: "y"}
)

// The titles of the fake's doctor issues and failed run on Home.
const (
	downloadIssue = "~/.config/ctxtra/config.yaml: line 9: source security-kit: the accepted commit 9f8e7d6 is not downloaded on this machine; it is left out"
	setupIssue    = "codex: SessionStart has 3 of the 40 ctxtra hooks (~/.codex/hooks.json)"
	approveIssue  = "~/.config/ctxtra/config.yaml: binding x: MCP server obs:grafana: it isn't approved on this machine; it is left out"
	skillIssue    = "skill ctxtra-follow: its files are missing; sessions don't get it"
	failedRun     = "Hook run failed · codex"
)

// open goes from Home to screen id in the menu and gives it the keyboard.
func open(m *model, id ScreenID) {
	for m.cur != id {
		press(m, kDown)
	}
	press(m, kTab)
}

// homeRow is Home's row of the item whose title starts with title, "" when
// it isn't listed.
func homeRow(m *model, title string) string {
	for _, l := range strings.Split(plainFrame(m), "\n") {
		if strings.Contains(l, " "+title) {
			return l
		}
	}
	return ""
}

// homeTitles are the titles of Home's items, in order.
func homeTitles(m *model) []string {
	var out []string
	for _, it := range m.screens[Home].(*home).items {
		out = append(out, it.Title.String())
	}
	return out
}

// onHomeItem is the model with the keyboard on Home's item titled title.
func onHomeItem(t *testing.T, m *model, title string) {
	t.Helper()
	if !m.onScreen {
		press(m, kEnter)
	}
	h := m.screens[Home].(*home)
	i := slices.Index(homeTitles(m), title)
	if i < 0 {
		t.Fatalf("Home doesn't list %q:\n%s", title, plainFrame(m))
	}
	h.sel = i
}

// Home lists doctor's issues, failed runs and every screen's items, errors
// first, with an icon on those that need attention, the fix of an issue or
// an item's age, and the summary. An issue that another screen lists is
// left out.
func TestHomeItems(t *testing.T) {
	m := testModel(newFake(), 120, 34, false)
	s := plainFrame(m)
	if !strings.Contains(s, "Home   10 things need you") {
		t.Errorf("no count in the title row:\n%s", s)
	}
	want := []string{downloadIssue, setupIssue, failedRun, "Fetch failed · security-kit",
		skillIssue, "Review update · team-ctx", "Trust notes again", "Set up cursor", "Approve obs:grafana", "Sign in to linear"}
	if got := homeTitles(m); !slices.Equal(got, want) {
		t.Errorf("items\n%q, want\n%q", got, want)
	}
	for _, tc := range []struct{ title, icon, detail, end string }{
		{"~/.config/ctxtra/config.yaml: line 9", "✕", "", "download"},
		{setupIssue, "✕", "", "set up codex"},
		{failedRun, "✕", "~/dev/acme/web: 2 errors: binding infra", "1h"},
		{"Fetch failed · security-kit", "✕", "github.com unreachable", "1h"},
		{skillIssue, "!", "", "enable skill"},
		{"Review update · team-ctx", "●", "3f2a91c → 8b01d77", "4m"},
		{"Trust notes again", "!", "its remotes changed", ""},
		{"Set up cursor", "▣", "found since the last setup", ""},
		{"Approve obs:grafana", "◇", "approval needed", ""},
		{"Sign in to linear", "◇", "needs sign-in", "2d"},
	} {
		r := homeRow(m, tc.title)
		if r == "" {
			t.Errorf("Home doesn't list %q:\n%s", tc.title, s)
			continue
		}
		before := strings.Fields(r[:strings.Index(r, tc.title)])
		icon := ""
		if len(before) > 0 && strings.Contains("✕●!▣◇↓", before[len(before)-1]) {
			icon = before[len(before)-1]
		}
		if icon != tc.icon || !strings.Contains(r, tc.detail) || !strings.HasSuffix(strings.TrimSpace(r), tc.end) {
			t.Errorf("row %q, want icon %q, %q and end %q", r, tc.icon, tc.detail, tc.end)
		}
	}
	if homeRow(m, approveIssue) != "" {
		t.Error("Home lists the approve issue beside MCP servers' item")
	}
	for _, want := range []string{
		"ctxtra v0.7.0   installed with Homebrew",
		"↑ ctxtra v0.7.1 is available", "y copy the command   r release notes",
		"Upgrade in your terminal: brew upgrade atelpis/tap/ctxtra",
		"here: 4 instructions, 3 skills, 1 MCP server · 3 of 5 agents set up · 5 sources",
		"github.com/ctxtra/ctxtra   ☆ s star on GitHub   f feedback",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("Home doesn't show %q:\n%s", want, s)
		}
	}
	// At 90 columns the summary takes two lines.
	m = testModel(newFake(), 90, 26, false)
	s = plainFrame(m)
	if !strings.Contains(s, "here: 4 instructions, 3 skills, 1 MCP server ") || !strings.Contains(s, "3 of 5 agents set up · 5 sources ") {
		t.Errorf("no summary at 90×26:\n%s", s)
	}
}

// Nothing to do: Home says that everything is set up, with the summary
// below it.
func TestHomeNothing(t *testing.T) {
	f := newFake()
	f.snap.Doctor.Issues, f.snap.Doctor.Failed, f.snap.About.Release, f.snap.MCP.Servers = nil, nil, nil, nil
	f.snap.Agents.Agents = slices.DeleteFunc(f.snap.Agents.Agents, func(a Agent) bool { return a.New || a.State == AgentBroken })
	f.snap.Sources.Sources = slices.DeleteFunc(f.snap.Sources.Sources, func(r Source) bool {
		return r.State != SourceUpToDate && r.State != SourceLive
	})
	f.snap.About.Star.Starred = true
	for _, tc := range []struct {
		name  string
		w, h  int
		plain bool
	}{{"home_nothing_dark_120x34", 120, 34, false}, {"home_nothing_dark_90x26", 90, 26, false}, {"home_nothing_nocolor_120x34", 120, 34, true}} {
		t.Run(tc.name, func(t *testing.T) {
			m := testModel(f, tc.w, tc.h, tc.plain)
			frame := m.render()
			checkFrame(t, frame, tc.w, tc.h)
			golden(t, tc.name, frame)
		})
	}
	m := testModel(f, 120, 34, false)
	s := plainFrame(m)
	for _, want := range []string{"✓ Everything is set up.", "here: 4 instructions, 3 skills, 1 MCP server · 3 of 3 agents set up · 2 sources",
		"✓ No newer release, checked 2h ago.", "★ starred, thank you"} {
		if !strings.Contains(s, want) {
			t.Errorf("Home doesn't say %q:\n%s", want, s)
		}
	}
	if m.counts[Home] != 0 || strings.Contains(s, "things need") || strings.Contains(s, "s star") {
		t.Errorf("Home counts %d:\n%s", m.counts[Home], s)
	}
}

// Home with the star request and with the details dialog, at the usual
// sizes.
func TestHomeFrames(t *testing.T) {
	star := func(f *fake) { f.snap.About.Star.Ask = true }
	for _, tc := range []struct {
		name   string
		w, h   int
		plain  bool
		change func(*fake)
		keys   []tea.KeyPressMsg
	}{
		{name: "home_star_dark_120x34", w: 120, h: 34, change: star},
		{name: "home_star_dark_90x26", w: 90, h: 26, change: star},
		{name: "home_star_nocolor_120x34", w: 120, h: 34, plain: true, change: star},
		{name: "home_details_dark_120x34", w: 120, h: 34, keys: []tea.KeyPressMsg{kEnter, kI}},
		{name: "home_details_dark_90x26", w: 90, h: 26, keys: []tea.KeyPressMsg{kEnter, kI}},
		{name: "home_issue_dark_120x34", w: 120, h: 34, keys: []tea.KeyPressMsg{kEnter, kEnter}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake()
			if tc.change != nil {
				tc.change(f)
			}
			m := testModel(f, tc.w, tc.h, tc.plain)
			press(m, tc.keys...)
			frame := m.render()
			checkFrame(t, frame, tc.w, tc.h)
			golden(t, tc.name, frame)
		})
	}
}

// enter on each item opens where it is handled: an issue's dialog, or the
// screen that handles the item.
func TestHomeOpen(t *testing.T) {
	execs := 0
	old := execProcess
	execProcess = func(*exec.Cmd, tea.ExecCallback) tea.Cmd { execs++; return nil }
	t.Cleanup(func() { execProcess = old })
	for _, tc := range []struct {
		title  string
		screen ScreenID
		dialog string
		// sel is the row selected there, as its name.
		sel string
	}{
		{downloadIssue, Home, "Error", ""},
		{skillIssue, Home, "Notice", ""},
		{failedRun, Home, "Error", ""},
		{"Review update · team-ctx", Sources, "Review team-ctx", "team-ctx"},
		{"Fetch failed · security-kit", Sources, "", "security-kit"},
		{"Trust notes again", Sources, "Trust notes", "notes"},
		{"Set up cursor", Agents, "", "cursor"},
		{"Approve obs:grafana", MCP, "Approve obs:grafana", "obs:grafana"},
		{"Sign in to linear", MCP, "", "linear"},
	} {
		f := newFake()
		m := testModel(f, 120, 34, false)
		onHomeItem(t, m, tc.title)
		press(m, kEnter)
		if m.cur != tc.screen || !m.onScreen {
			t.Errorf("%s: on %s, want %s", tc.title, def(m.cur).title, def(tc.screen).title)
		}
		dialog := ""
		if n := len(m.dialogs); n > 0 {
			dialog = m.dialogs[n-1].Title()
		}
		if dialog != tc.dialog {
			t.Errorf("%s: dialog %q, want %q", tc.title, dialog, tc.dialog)
		}
		sel := ""
		switch s := m.screens[m.cur].(type) {
		case *sourcesScreen:
			sel = s.row().Name
		case *agents:
			sel = s.data.Agents[s.sel].ID
		case *mcpScreen:
			sel = s.data.Servers[s.sel].Ref
		}
		if sel != tc.sel {
			t.Errorf("%s: %q selected, want %q", tc.title, sel, tc.sel)
		}
		if calls := f.calls(); slices.ContainsFunc(calls, func(c string) bool { return !strings.HasPrefix(c, "review ") && !strings.HasPrefix(c, "trust-view ") }) {
			t.Errorf("%s: calls %q", tc.title, calls)
		}
		if execs > 0 || len(f.setups) > 0 || len(f.fixes) > 0 || slices.ContainsFunc(f.mcp.calls, func(c string) bool { return !strings.HasPrefix(c, "view ") }) {
			t.Errorf("%s: enter did more than open: %d sign-ins, setups %q, fixes %v, MCP calls %q", tc.title, execs, f.setups, f.fixes, f.mcp.calls)
		}
	}
}

// Setup fix: enter in the dialog of codex's setup issue sets up codex
// again, and the issue leaves the list.
func TestHomeRunsFix(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, false)
	onHomeItem(t, m, setupIssue)
	press(m, kEnter, kEnter)
	if len(f.fixes) != 1 || f.fixes[0].Name != "codex" || f.fixes[0].Kind != "setup" {
		t.Fatalf("fixes run: %+v", f.fixes)
	}
	s := plainFrame(m)
	if !strings.Contains(s, "ran set up codex") || !strings.Contains(s, "✓ Done.") {
		t.Errorf("the dialog doesn't show the result:\n%s", s)
	}
	// enter closes the dialog once the fix ran; it runs nothing again.
	press(m, kEnter)
	if len(m.dialogs) != 0 || len(f.fixes) != 1 {
		t.Errorf("%d dialogs, %d fixes", len(m.dialogs), len(f.fixes))
	}
	if homeRow(m, setupIssue) != "" {
		t.Error("the fixed issue is still on Home")
	}

	// A fix that fails shows its error.
	f.fixErr = errors.New("ctxtra source download: fetch failed\x1b[2J")
	onHomeItem(t, m, downloadIssue)
	press(m, kEnter, kEnter)
	if s := plainFrame(m); !strings.Contains(s, `fetch failed\u001b[2J`) || strings.Contains(s, "✓ Done.") {
		t.Errorf("the error isn't shown:\n%s", s)
	}
}

// Decisions open their dialog on the screen where they are made, when that
// screen doesn't list them itself.
func TestHomeRoutesFix(t *testing.T) {
	t.Run("trust", func(t *testing.T) {
		f := newFake()
		name := f.snap.Sources.Sources[0].Name
		f.snap.Doctor.Issues = []Issue{{Message: NewLine(name + " needs a decision"), Fix: Fix{Action: FixTrust, Kind: "source-trust", Name: name, Label: NewLine("decide")}}}
		m := testModel(f, 120, 34, false)
		onHomeItem(t, m, name+" needs a decision")
		press(m, kEnter)
		if s := plainFrame(m); !strings.Contains(s, "enter  Decide") {
			t.Errorf("the dialog doesn't offer the fix:\n%s", s)
		}
		press(m, kEnter)
		if len(f.fixes) != 0 {
			t.Errorf("a decision ran: %+v", f.fixes)
		}
		if _, ok := m.dialogs[len(m.dialogs)-1].(*trustDialog); m.cur != Sources || !m.onScreen || len(m.dialogs) != 1 || !ok {
			t.Errorf("screen %s, on screen %v, dialogs %T", def(m.cur).title, m.onScreen, m.dialogs)
		}
	})
	// Approve and sign-in open on MCP servers, for the server they name.
	// MCP servers lists these as its own items, so the dialog opens here
	// without Home's row.
	for _, tc := range []struct {
		action FixAction
		ref    string
	}{{FixApprove, "obs:grafana"}, {FixSignIn, "linear"}} {
		t.Run(tc.ref, func(t *testing.T) {
			f := newFake().withMCP()
			var ran []string
			execProcess = func(c *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
				ran = append(ran, strings.Join(c.Args, " "))
				return nil
			}
			t.Cleanup(func() { execProcess = tea.ExecProcess })
			m := testModel(f, 120, 34, false)
			press(m, kEnter)
			h := m.screens[Home].(*home)
			run(m, openDialog(&issueDialog{app: m.app, screen: h, loads: h.loads,
				it: Issue{Message: NewLine(tc.ref + " needs you"), Fix: Fix{Action: tc.action, Name: tc.ref, Label: NewLine("decide")}}}))
			press(m, kEnter)
			if m.cur != MCP || !m.onScreen {
				t.Fatalf("screen %s, on screen %v", def(m.cur).title, m.onScreen)
			}
			if r := m.screens[MCP].(*mcpScreen).row(); r == nil || r.Ref != tc.ref {
				t.Errorf("selected %+v", r)
			}
			switch tc.action {
			case FixApprove:
				if len(m.dialogs) != 1 {
					t.Fatalf("dialogs %T", m.dialogs)
				}
				if _, ok := m.dialogs[0].(*approveDialog); !ok {
					t.Errorf("dialog %T", m.dialogs[0])
				}
			case FixSignIn:
				if !slices.Equal(ran, []string{"ctxtra mcp login linear"}) {
					t.Errorf("ran %q", ran)
				}
			}
		})
	}
	t.Run("none", func(t *testing.T) {
		f := newFake()
		f.snap.Doctor.Issues = []Issue{{Error: true, Message: NewLine("binding infra: ~/infra.md is not a file"), Agents: []Line{NewLine("claude-code"), NewLine("codex")}}}
		m := testModel(f, 120, 34, false)
		onHomeItem(t, m, "binding infra: ~/infra.md is not a file")
		press(m, kEnter, kEnter)
		s := dialogText(m)
		if len(f.fixes) != 0 || len(m.dialogs) != 1 || strings.Contains(s, "Fix:") || strings.Contains(s, "ctxtra ") {
			t.Errorf("no fix: %d fixes, %d dialogs\n%s", len(f.fixes), len(m.dialogs), s)
		}
		if !strings.Contains(s, "Agents: claude-code, codex") {
			t.Errorf("the dialog doesn't name the agents:\n%s", s)
		}
	})
}

// An issue whose fix another screen offers as its own item is listed once,
// as that item; without the item, Home lists the issue.
func TestHomeLeavesOutHandled(t *testing.T) {
	issue := func(f Fix) Issue { return Issue{Error: true, Message: NewLine("issue " + f.Name), Fix: f} }
	f := newFake()
	f.snap.Sources.Sources[1].Missing = true
	f.snap.Doctor.Issues = []Issue{
		issue(Fix{Action: FixTrust, Name: "notes"}),
		issue(Fix{Action: FixTrust, Name: "team-ctx"}),
		issue(Fix{Action: FixApprove, Name: "obs:grafana"}),
		issue(Fix{Action: FixSignIn, Name: "linear"}),
		issue(Fix{Action: FixSignIn, Name: "obs:grafana"}),
		issue(Fix{Action: FixRun, Kind: "source-download", Name: ""}),
		issue(Fix{Action: FixRun, Kind: "setup", Name: "codex"}),
	}
	m := testModel(f, 120, 34, false)
	var got []string
	for _, it := range m.screens[Home].(*home).items {
		if it.Issue != nil && it.Screen == Home && strings.HasPrefix(it.Title.String(), "issue ") {
			got = append(got, it.Title.String())
		}
	}
	if want := []string{"issue team-ctx", "issue obs:grafana", "issue codex"}; !slices.Equal(got, want) {
		t.Errorf("issues listed %q, want %q", got, want)
	}
}

// A failed hook run is a problem with its folder and error; enter shows
// it in full. Outside text keeps its rows.
func TestHomeFailedRuns(t *testing.T) {
	f := newFake()
	f.snap.Doctor.Failed = []HookRun{{When: now.Add(-time.Minute), Agent: NewLine("codex"), Event: NewLine("SessionStart"),
		Folder: NewLine("~/dev/x\n\x1b[31m"), Error: NewLine("can't read the config\nsecond row")}}
	f.snap.Doctor.Issues[0].Message = NewLine("evil\nrow\x1b]8;;x\x07")
	m := testModel(f, 200, 34, false)
	frame := m.render()
	checkFrame(t, frame, 200, 34)
	s := ansi.Strip(frame)
	for _, want := range []string{`✕  Hook run failed · codex`, `~/dev/x\u000a\u001b[31m: can't read the config\u000asecond row`, `evil\u000arow\u001b]8;;x\u0007`} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	for _, seq := range []string{"\x1b[31m", "\x1b]8", "\x07"} {
		if strings.Contains(frame, seq) {
			t.Errorf("the frame has %q from outside text", seq)
		}
	}
	onHomeItem(t, m, failedRun)
	press(m, kEnter)
	if s := dialogText(m); !strings.Contains(s, `codex SessionStart in ~/dev/x\u000a\u001b[31m`) || strings.Contains(s, "Fix:") {
		t.Errorf("the run's dialog:\n%s", s)
	}
}

// i shows where ctxtra is: the binary, the config file, the hook log and
// the folders.
func TestHomeDetails(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, false)
	press(m, kEnter, kI)
	if len(m.dialogs) != 1 {
		t.Fatalf("i opens %d dialogs", len(m.dialogs))
	}
	s := dialogText(m)
	for _, want := range []string{"ctxtra v0.7.0, installed with Homebrew", "/opt/homebrew/bin/ctxtra", "~/.config/ctxtra/config.yaml",
		"~/.local/state/ctxtra/log.jsonl", "data ~/.local/share/ctxtra", "cache ~/.cache/ctxtra"} {
		if !strings.Contains(s, want) {
			t.Errorf("the details have no %q:\n%s", want, s)
		}
	}
	press(m, kEsc)
	f.snap.Doctor.ConfigMissing = true
	m = testModel(f, 120, 34, false)
	press(m, kEnter, kI)
	if s := dialogText(m); !strings.Contains(s, "not found: nothing is added") {
		t.Errorf("the details don't say that the config is missing:\n%s", s)
	}
}

// esc while a fix runs closes its dialog; the fix's end still reads the
// state again, and no other fix starts meanwhile.
func TestHomeCloseRunningFix(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, false)
	onHomeItem(t, m, downloadIssue)
	_, cmd := m.Update(kEnter)
	run(m, cmd)
	_, fixCmd := m.Update(kEnter)
	if fixCmd == nil {
		t.Fatal("enter runs no fix")
	}
	press(m, kEsc)
	if len(m.dialogs) != 0 {
		t.Fatal("esc doesn't close the dialog")
	}
	// The same fix again while it runs: the dialog offers no enter.
	press(m, kEnter, kEnter)
	if s := plainFrame(m); len(f.fixes) != 0 || !strings.Contains(s, "Another fix is running") {
		t.Errorf("a second fix while one runs: %d fixes run\n%s", len(f.fixes), s)
	}
	press(m, kEsc)
	reads := f.readCount()
	run(m, fixCmd)
	if len(f.fixes) != 1 || f.readCount() != reads+1 {
		t.Errorf("%d fixes, %d reads after the fix ended, want 1 and %d", len(f.fixes), f.readCount(), reads+1)
	}
	if homeRow(m, "~/.config/ctxtra/config.yaml: line 9") != "" {
		t.Error("the fixed issue is still listed")
	}
	onHomeItem(t, m, setupIssue)
	press(m, kEnter)
	if s := plainFrame(m); strings.Contains(s, "Another fix is running") || !strings.Contains(s, "enter  Set up codex") {
		t.Errorf("after the fix ended, the next one can't run:\n%s", s)
	}
}

// A dialog opened while a fix runs doesn't run its fix after Home read the
// state again: the issue may be fixed.
func TestHomeStaleDialog(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, false)
	onHomeItem(t, m, downloadIssue)
	press(m, kEnter)
	_, fixCmd := m.Update(kEnter)
	press(m, kEsc, kEnter)
	run(m, fixCmd)
	press(m, kEnter)
	if s := plainFrame(m); len(f.fixes) != 1 || !strings.Contains(s, "open the problem again") || strings.Contains(s, "enter  Download") {
		t.Errorf("%d fixes run; the stale dialog:\n%s", len(f.fixes), s)
	}
	press(m, kEsc)
	onHomeItem(t, m, setupIssue)
	press(m, kEnter)
	if s := plainFrame(m); !strings.Contains(s, "enter  Set up codex") {
		t.Errorf("a dialog opened after the reload can't run its fix:\n%s", s)
	}
}

// A fix that ended keeps the next one waiting until Home read the state
// again: until then, an open issue may be fixed already.
func TestHomeFixWaitsForReload(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, false)
	onHomeItem(t, m, downloadIssue)
	press(m, kEnter)
	_, fixCmd := m.Update(kEnter)
	press(m, kEsc)
	m.Update(fixCmd()) // the reload it returns doesn't run
	onHomeItem(t, m, setupIssue)
	press(m, kEnter)
	if s := plainFrame(m); strings.Contains(s, "enter  Set up codex") {
		t.Errorf("a fix can run before Home read the state again:\n%s", s)
	}
	press(m, kEsc)
	_, read := m.Update(reload())
	run(m, read)
	onHomeItem(t, m, setupIssue)
	press(m, kEnter)
	if s := plainFrame(m); !strings.Contains(s, "enter  Set up codex") {
		t.Errorf("after the reload, no fix can run:\n%s", s)
	}
}

// Home as Bubble Tea runs it: an issue's dialog, and its fix.
func TestHomeFixRun(t *testing.T) {
	tm := teatest.NewTestModel(t, newModel(&app{backend: newFake(), ctx: t.Context(), now: func() time.Time { return now }}, true),
		teatest.WithInitialTermSize(120, 34))
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("things need you")) })
	tm.Send(kEnter)
	tm.Send(kEnter)
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("enter  Download")) })
	tm.Send(kEsc)
	tm.Send(kEsc)
	tm.Send(kQ)
	tm.WaitFinished(t, teatest.WithFinalTimeout(5*time.Second))
}

// a on an update opens its review and accepts nothing; on other items it
// does nothing.
func TestHomeAcceptKey(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, false)
	onHomeItem(t, m, "Fetch failed · security-kit")
	press(m, kA)
	if m.cur != Home || len(m.dialogs) != 0 {
		t.Errorf("a on a failed fetch: on %s, %d dialogs", def(m.cur).title, len(m.dialogs))
	}
	onHomeItem(t, m, "Review update · team-ctx")
	press(m, kA)
	if n := len(m.dialogs); n == 0 || m.dialogs[n-1].Title() != "Review team-ctx" {
		t.Fatalf("a doesn't open the review:\n%s", plainFrame(m))
	}
	if calls := f.calls(); !slices.Equal(calls, []string{"review team-ctx"}) {
		t.Errorf("calls %q, want only the review", calls)
	}
}

// d dismisses the commit Home shows: the item leaves Home and the lock is
// left alone.
func TestHomeDismiss(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, false)
	onHomeItem(t, m, "Review update · team-ctx")
	press(m, kD)
	if calls := f.calls(); !slices.Equal(calls, []string{"dismiss head team-ctx 8b01d77"}) {
		t.Errorf("calls %q", calls)
	}
	s := plainFrame(m)
	if homeRow(m, "Review update · team-ctx") != "" || !strings.Contains(s, "Dismissed 8b01d77 of team-ctx.") {
		t.Errorf("after d:\n%s", s)
	}
	if r := f.snap.Sources.Sources[0]; r.Accepted.String() != "3f2a91c" || r.Dismissed.String() != "8b01d77" {
		t.Errorf("team-ctx accepted %s, dismissed %s", r.Accepted, r.Dismissed)
	}
	if m.counts[Sources] != 2 || m.counts[Home] != 9 {
		t.Errorf("counts %v after d", m.counts)
	}
}

// A newer commit was found meanwhile: Home shows 8b01d77, a check records
// c94e2a0, and d dismisses nothing; Home shows c94e2a0.
func TestHomeDismissNewer(t *testing.T) {
	f := newFake()
	f.src.newer = NewLine("c94e2a0")
	m := testModel(f, 120, 34, false)
	onHomeItem(t, m, "Review update · team-ctx")
	press(m, kD)
	r := homeRow(m, "Review update · team-ctx")
	if !strings.Contains(r, "3f2a91c → c94e2a0") {
		t.Errorf("Home doesn't show the newer commit: %q", r)
	}
	if s := plainFrame(m); !strings.Contains(s, "A check found c94e2a0 of team-ctx since; nothing is dismissed.") {
		t.Errorf("no note:\n%s", s)
	}
	if got := f.snap.Sources.Sources[0].Dismissed; !got.Empty() {
		t.Errorf("dismissed %s", got)
	}
}

// A dismissal that fails says so, and the item stays.
func TestHomeDismissError(t *testing.T) {
	f := newFake()
	f.src.dismissErr = errors.New("team-ctx changed since the update was found; nothing dismissed")
	m := testModel(f, 120, 34, false)
	onHomeItem(t, m, "Review update · team-ctx")
	press(m, kD)
	s := plainFrame(m)
	if !strings.Contains(strings.Join(strings.Fields(s), " "), "Can't dismiss 8b01d77 of team-ctx: team-ctx changed since the update was found; nothing dismissed") ||
		homeRow(m, "Review update · team-ctx") == "" {
		t.Errorf("after a failed d:\n%s", s)
	}
}

// d does nothing on a source with no accepted commit of what the config
// says, nor on other items, and the key bar doesn't offer it there.
func TestHomeNoDismiss(t *testing.T) {
	f := newFake()
	f.snap.Sources.Sources = append(f.snap.Sources.Sources, Source{Name: "new-ctx", Follows: NewLine("branch main"), State: SourceToReview})
	m := testModel(f, 120, 34, false)
	for _, title := range []string{"Review new-ctx to use it", "Fetch failed · security-kit", "Set up cursor", setupIssue} {
		onHomeItem(t, m, title)
		if s := plainFrame(m); strings.Contains(s, "d dismiss") {
			t.Errorf("%s: the key bar offers d:\n%s", title, s)
		}
		press(m, kD)
	}
	if calls := f.calls(); len(calls) != 0 {
		t.Errorf("calls %q", calls)
	}
}

// The star request follows the summary when it fits.
func TestHomeStarBelowSummary(t *testing.T) {
	f := newFake()
	f.snap.About.Star.Ask = true
	m := testModel(f, 120, 34, false)
	lines := strings.Split(plainFrame(m), "\n")
	sum := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "here: 4 instructions") })
	star := slices.IndexFunc(lines, func(l string) bool { return strings.Contains(l, "☆ Is ctxtra useful") })
	if sum < 0 || star != sum+2 {
		t.Errorf("the star request isn't right below the summary:\n%s", strings.Join(lines, "\n"))
	}
}

// Home's list scrolls to keep the selected item in view at 90×26, with the
// star request and the footer below it.
func TestHomeScroll(t *testing.T) {
	f := newFake()
	f.snap.About.Star.Ask = true
	for i := range 12 {
		f.snap.Sources.Sources = append(f.snap.Sources.Sources, Source{Name: "new-" + string(rune('a'+i)), Follows: NewLine("branch main"), State: SourceToReview})
	}
	m := testModel(f, 90, 26, false)
	press(m, kEnter)
	for range 30 {
		press(m, kDown)
	}
	frame := m.render()
	checkFrame(t, frame, 90, 26)
	s := ansi.Strip(frame)
	for _, want := range []string{"Sign in to linear", "A star on GitHub", "f feedback", "↑ ctxtra v0.7.1 is available"} {
		if !strings.Contains(s, want) {
			t.Errorf("%q isn't shown:\n%s", want, s)
		}
	}
}

// A body taller than Home's room keeps at least a few rows of the list,
// or the whole list when it is shorter, and the footer.
func TestHomeShort(t *testing.T) {
	for _, n := range []int{1, 10} {
		f := newFake()
		f.snap.About.Star.Ask = true
		m := testModel(f, 90, 26, false)
		h := m.screens[Home].(*home)
		h.items = h.items[:n]
		h.sel = n - 1
		out := h.View(m.palette(), 64, 8)
		if len(out) != 8 || !strings.Contains(ansi.Strip(out[7]), "f feedback") {
			t.Errorf("%d items: %q", n, out)
		}
	}
}

// In a running program: Home opens first, d dismisses the update, and the
// item leaves.
func TestHomeRun(t *testing.T) {
	f := newFake()
	tm := teatest.NewTestModel(t, newModel(&app{backend: f, ctx: t.Context(), now: func() time.Time { return now }}, true),
		teatest.WithInitialTermSize(120, 34))
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("10 things need you")) })
	for _, k := range []tea.KeyPressMsg{kEnter, kDown, kDown, kDown, kDown, kDown, kD} {
		tm.Send(k)
	}
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("Dismissed 8b01d77 of team-ctx.")) })
	tm.Send(kQ)
	tm.WaitFinished(t, teatest.WithFinalTimeout(5*time.Second))
	if calls := f.calls(); !slices.Equal(calls, []string{"dismiss head team-ctx 8b01d77"}) {
		t.Errorf("calls %q", calls)
	}
}

func TestHomeSummaryCountsUsableServers(t *testing.T) {
	for _, tc := range []struct {
		name    string
		entries []ContextEntry
		want    string
	}{
		{name: "unapproved", entries: []ContextEntry{{Kind: Server, Note: NewLine("not approved")}}, want: "nothing applies here"},
		{name: "approved", entries: []ContextEntry{{Kind: Server}}, want: "here: 1 MCP server"},
		{name: "mixed", entries: []ContextEntry{{Kind: Server}, {Kind: Server, Note: NewLine("not approved")}}, want: "here: 1 MCP server"},
		{name: "left out", entries: []ContextEntry{{Kind: Server, Left: NewLine("left out")}}, want: "nothing applies here"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snap := &Snapshot{Context: ContextData{View: ContextView{Entries: tc.entries}}}
			if got := summary(snap); got[0] != tc.want || !slices.Equal(got[1:], []string{"no sources"}) {
				t.Fatalf("summary %q, want %q", got, tc.want)
			}
		})
	}
}

// The summary keeps whole parts on each line.
func TestJoinParts(t *testing.T) {
	got := joinParts([]string{"here: 4 instructions, 3 skills", "4 of 5 agents set up", "5 sources"}, 40)
	if want := []string{"here: 4 instructions, 3 skills", "4 of 5 agents set up · 5 sources"}; !slices.Equal(got, want) {
		t.Errorf("lines %q, want %q", got, want)
	}
}

// Home shows the version, how ctxtra was installed, the new release and
// the command to upgrade; without a command, how to upgrade; without a
// release, why there is none.
func TestHomeRelease(t *testing.T) {
	f := newFake()
	f.snap.About.Release.Command, f.snap.About.Install = Line{}, Line{}
	m := testModel(f, 120, 34, false)
	s := plainFrame(m)
	for _, want := range []string{"installed another way", "Upgrade ctxtra the way you installed it: ctxtra can't tell how.", "r release notes"} {
		if !strings.Contains(s, want) {
			t.Errorf("Home without a command has no %q:\n%s", want, s)
		}
	}
	press(m, kEnter)
	if strings.Contains(s, "copy the command") {
		t.Error("Home offers to copy no command")
	}
	if _, cmd := m.Update(kY); cmd != nil {
		t.Error("y does something without a command")
	}
	for _, tc := range []struct {
		checks ReleaseChecks
		want   string
	}{
		{ChecksOff, "Release checks are off: the config has check-releases: false."},
		{ChecksDev, "This build isn't a release: it isn't compared with new releases."},
		{ChecksOn, "✓ No newer release, checked 2h ago."},
	} {
		f.snap.About.Release, f.snap.About.Checks = nil, tc.checks
		m = testModel(f, 120, 34, false)
		if s := plainFrame(m); !strings.Contains(s, tc.want) || strings.Contains(s, "release notes") {
			t.Errorf("Home doesn't say %q:\n%s", tc.want, s)
		}
	}
}

// A long upgrade command is shown whole, at every size.
func TestHomeLongCommand(t *testing.T) {
	for _, size := range [][2]int{{120, 34}, {90, 26}} {
		f := newFake()
		f.snap.About.Release.Command = NewLine("go install github.com/ctxtra/ctxtra/cmd/ctxtra@latest")
		m := testModel(f, size[0], size[1], false)
		frame := m.render()
		checkFrame(t, frame, size[0], size[1])
		if s := ansi.Strip(frame); !strings.Contains(s, "go install github.com/ctxtra/ctxtra/cmd/ctxtra@latest") {
			t.Errorf("%dx%d: the command isn't whole:\n%s", size[0], size[1], s)
		}
	}
}

// Copy the upgrade command: y puts it on the clipboard through the
// terminal, keeps it on screen, and runs nothing.
func TestHomeCopy(t *testing.T) {
	f := newFake()
	tm := teatest.NewTestModel(t, newModel(&app{backend: f, ctx: t.Context(), now: func() time.Time { return now }}, true),
		teatest.WithInitialTermSize(120, 34))
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("things need you")) })
	tm.Send(kEnter)
	tm.Send(kY)
	osc := "\x1b]52;c;" + base64.StdEncoding.EncodeToString([]byte("brew upgrade atelpis/tap/ctxtra"))
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool {
		return bytes.Contains(b, []byte(osc)) && bytes.Contains(b, []byte("Sent to the clipboard"))
	})
	tm.Send(kQ)
	m := tm.FinalModel(t, teatest.WithFinalTimeout(5*time.Second)).(*model)
	if s := ansi.Strip(m.render()); !strings.Contains(s, "brew upgrade atelpis/tap/ctxtra") {
		t.Errorf("the command isn't on screen after copying:\n%s", s)
	}
	if calls := f.callList(); len(calls) != 0 {
		t.Errorf("copying called the backend: %q", calls)
	}
}

// r shows all the notes, scrolled, with escape sequences shown escaped.
func TestHomeNotes(t *testing.T) {
	f := newFake()
	var b strings.Builder
	b.WriteString("- \x1b[31mred\x1b[0m and \x1b]8;;https://x.example\x07link\x1b]8;;\x07\n")
	for i := range 60 {
		b.WriteString("- change " + strings.Repeat("x", i%7) + " number " + string(rune('A'+i%26)) + "\n")
	}
	b.WriteString("- the last change\n")
	f.snap.About.Release.Notes = NewText(b.String())
	m := testModel(f, 90, 26, false)
	press(m, kEnter, kR)
	if len(m.dialogs) != 1 {
		t.Fatal("r opens no dialog")
	}
	frame := m.render()
	if !strings.Contains(frame, `\u001b[31mred\u001b[0m`) || strings.Contains(frame, "\x1b[31mred") || strings.Contains(frame, "\x1b]8;;https://x.example") {
		t.Errorf("the notes aren't escaped:\n%s", ansi.Strip(frame))
	}
	for range 80 {
		press(m, kDown)
	}
	frame = m.render()
	checkFrame(t, frame, 90, 26)
	if s := ansi.Strip(frame); !strings.Contains(s, "the last change") || !strings.Contains(s, "releases/tag/v0.7.1") {
		t.Errorf("the notes dialog doesn't scroll to the end:\n%s", s)
	}
	press(m, kEsc)
	if len(m.dialogs) != 0 {
		t.Error("esc doesn't close the notes")
	}
}

// Home checks for an existing star once a run, in the background, and the
// footer then shows the star; a recorded star isn't checked.
func TestHomeExistingStar(t *testing.T) {
	for _, recorded := range []bool{false, true} {
		f := newFake()
		f.snap.About.Star.Starred, f.checkedStar = recorded, true
		m := newModel(&app{backend: f, ctx: t.Context(), now: func() time.Time { return now }}, true)
		m.Update(tea.WindowSizeMsg{Width: 120, Height: 34})
		s, _ := f.Snapshot(t.Context())
		_, cmd := m.Update(snapshotMsg{s, nil})
		if f.starChecks != 0 || len(m.app.writes) != 0 {
			t.Fatal("the check didn't stay in a command, or is a write")
		}
		run(m, cmd)
		wantChecks := 1
		if recorded {
			wantChecks = 0
		}
		if f.starChecks != wantChecks {
			t.Fatalf("checks %d, want %d", f.starChecks, wantChecks)
		}
		text := plainFrame(m)
		if !strings.Contains(text, "★ starred, thank you") || strings.Contains(text, "s star") {
			t.Fatalf("the footer doesn't show the star:\n%s", text)
		}
		press(m, kEnter, kS, kCtrlR)
		if f.starChecks != wantChecks || len(f.aboutCalls) != 0 {
			t.Fatal("existing star checked or added again")
		}
	}
}

// The star check doesn't keep the app from quitting.
func TestHomeStarCheckDoesNotDelayQuit(t *testing.T) {
	m := newModel(&app{backend: newFake(), ctx: t.Context(), now: func() time.Time { return now }}, true)
	f := newFake()
	s, _ := f.Snapshot(t.Context())
	m.Update(snapshotMsg{s, nil})
	if _, ok := m.quit()().(tea.QuitMsg); !ok {
		t.Fatal("quit waited for the background star lookup")
	}
}

// s stars and f opens the feedback issue, only on the key; each says what
// it did.
func TestHomeStarAndFeedback(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, false)
	if calls := f.callList(); len(calls) != 0 {
		t.Fatalf("opening the app called %q", calls)
	}
	press(m, kEnter, kS)
	if s := plainFrame(m); !strings.Contains(s, "Opened github.com/ctxtra/ctxtra in your browser.") {
		t.Errorf("no result of the star:\n%s", s)
	}
	f.starRes = StarDone
	press(m, kS)
	if s := plainFrame(m); !strings.Contains(s, "Starred ctxtra through gh. Thank you!") || !strings.Contains(s, "★ starred, thank you") {
		t.Errorf("no result of the star through gh:\n%s", s)
	}
	f.starErr = errors.New("gh: HTTP 500\x1b[31m")
	f.snap.About.Star = StarData{}
	press(m, kCtrlR)
	press(m, kS)
	if s := m.render(); !strings.Contains(s, `Can't star ctxtra: gh: HTTP 500\u001b[31m`) {
		t.Errorf("no error of the star:\n%s", ansi.Strip(s))
	}
	press(m, kF)
	if s := plainFrame(m); !strings.Contains(s, "Opened a new issue in your browser.") {
		t.Errorf("no result of the feedback:\n%s", s)
	}
	if got, want := f.callList(), []string{"star", "star", "star", "feedback"}; !slices.Equal(got, want) {
		t.Errorf("calls %q, want %q", got, want)
	}
}

// Home asks for a star only when the snapshot says so; n, x and s answer.
func TestHomeStar(t *testing.T) {
	ask := "Is ctxtra useful to you? A star on GitHub helps others find it."
	m := testModel(newFake(), 120, 34, false)
	if s := plainFrame(m); strings.Contains(s, ask) {
		t.Errorf("Home asks for a star without real use:\n%s", s)
	}
	for _, tc := range []struct {
		key  tea.KeyPressMsg
		res  Starred
		call string
		note string
		gone bool
	}{
		{kN, 0, "later", "", true},
		{kX, 0, "never", "", true},
		{kS, StarDone, "star", "Starred ctxtra through gh. Thank you!", true},
		{kS, StarAlready, "star", "You starred ctxtra already. Thank you!", true},
		{kS, StarOpened, "star", "Opened github.com/ctxtra/ctxtra in your browser.", false},
	} {
		f := newFake()
		f.snap.About.Star.Ask, f.starRes = true, tc.res
		m := testModel(f, 120, 34, false)
		frame := m.render()
		checkFrame(t, frame, 120, 34)
		if s := ansi.Strip(frame); !strings.Contains(s, ask) || !strings.Contains(s, "s star   n not now   x don't ask again") {
			t.Fatalf("Home doesn't ask for a star:\n%s", s)
		}
		press(m, kEnter, tc.key)
		s := plainFrame(m)
		if got := f.callList(); !slices.Equal(got, []string{tc.call}) {
			t.Errorf("%s: calls %q", tc.key, got)
		}
		if strings.Contains(s, ask) == tc.gone || tc.note != "" && !strings.Contains(s, tc.note) {
			t.Errorf("%s: after the answer:\n%s", tc.key, s)
		}
	}
	// Without the request, n and x do nothing.
	f := newFake()
	m = testModel(f, 120, 34, false)
	press(m, kEnter, kN, kX)
	if calls := f.callList(); len(calls) != 0 {
		t.Errorf("n and x without the request: calls %q", calls)
	}
}

// Home's star request, as Bubble Tea runs the app.
func TestHomeStarRun(t *testing.T) {
	f := newFake()
	f.snap.About.Star.Ask = true
	tm := teatest.NewTestModel(t, newModel(&app{backend: f, ctx: t.Context(), now: func() time.Time { return now }}, true),
		teatest.WithInitialTermSize(120, 34))
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("A star on GitHub helps others find it.")) })
	tm.Send(kEnter)
	tm.Send(kN)
	// The answer reads a new snapshot; q waits for it.
	for start := time.Now(); f.readCount() < 2 && time.Since(start) < 5*time.Second; {
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(50 * time.Millisecond)
	tm.Send(kQ)
	m := tm.FinalModel(t, teatest.WithFinalTimeout(5*time.Second)).(*model)
	if strings.Contains(ansi.Strip(m.render()), "A star on GitHub") || !slices.Equal(f.callList(), []string{"later"}) {
		t.Errorf("not now: calls %q\n%s", f.callList(), ansi.Strip(m.render()))
	}
}
