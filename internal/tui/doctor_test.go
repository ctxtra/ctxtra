package tui

import (
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// The fake's doctor issues and failed run, as Doctor's rows start.
const (
	downloadIssue = "~/.config/ctxtra/config.yaml: line 9: source security-kit"
	setupIssue    = "codex: SessionStart has 3 of the 40 ctxtra hooks"
	skillIssue    = "skill ctxtra-follow: its files are missing"
	failedRun     = "Hook run failed · codex in ~/dev/acme/web"
)

// doctorTitles are Doctor's rows, in order.
func doctorTitles(m *model) []string {
	var out []string
	for _, pr := range m.screens[Doctor].(*doctor).rows {
		out = append(out, pr.issue.Message.String())
	}
	return out
}

// onProblem opens Doctor and selects the problem whose message starts
// with title.
func onProblem(t *testing.T, m *model, title string) {
	t.Helper()
	if m.cur != Doctor || !m.onScreen {
		open(m, Doctor)
	}
	i := slices.IndexFunc(doctorTitles(m), func(s string) bool { return strings.HasPrefix(s, title) })
	if i < 0 {
		t.Fatalf("Doctor doesn't list %q:\n%s", title, plainFrame(m))
	}
	m.screens[Doctor].(*doctor).sel = i
}

func TestDoctorFrames(t *testing.T) {
	for _, tc := range []struct {
		name  string
		w, h  int
		plain bool
		none  bool
	}{
		{name: "doctor_dark_120x34", w: 120, h: 34},
		{name: "doctor_dark_90x26", w: 90, h: 26},
		{name: "doctor_nocolor_120x34", w: 120, h: 34, plain: true},
		{name: "doctor_none_dark_120x34", w: 120, h: 34, none: true},
		{name: "doctor_none_dark_90x26", w: 90, h: 26, none: true},
		{name: "doctor_none_nocolor_90x26", w: 90, h: 26, plain: true, none: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFake()
			if tc.none {
				f.snap.Doctor = DoctorData{}
			}
			m := testModel(f, tc.w, tc.h, tc.plain)
			open(m, Doctor)
			frame := m.render()
			checkFrame(t, frame, tc.w, tc.h)
			golden(t, tc.name, frame)
		})
	}
}

// Doctor lists doctor's issues, errors first, and the failed hook runs;
// an issue that another screen counts with its own fix is left out. It
// shows no hook-run list, no paths of ctxtra's files and no command.
func TestDoctorRows(t *testing.T) {
	m := testModel(newFake(), 120, 34, false)
	open(m, Doctor)
	got := doctorTitles(m)
	want := []string{downloadIssue, setupIssue, skillIssue, failedRun}
	if len(got) != len(want) {
		t.Fatalf("rows %q, want %q", got, want)
	}
	for i := range want {
		if !strings.HasPrefix(got[i], want[i]) {
			t.Errorf("row %d %q, want %q", i, got[i], want[i])
		}
	}
	s := plainFrame(m)
	for _, noise := range []string{"RECENT HOOK RUNS", "log.jsonl", "FOLDERS", "~/.cache/ctxtra", "ctxtra doctor", "details"} {
		if strings.Contains(s, noise) {
			t.Errorf("Doctor shows %q:\n%s", noise, s)
		}
	}
	// The selected problem in full, with its agents.
	if !strings.Contains(s, "not downloaded on this machine; it is left out") || !strings.Contains(s, "agents: claude-code, codex") {
		t.Errorf("the selected problem isn't shown in full:\n%s", s)
	}
	f := newFake()
	f.snap.Doctor = DoctorData{}
	m = testModel(f, 120, 34, false)
	open(m, Doctor)
	if s := plainFrame(m); !strings.Contains(s, "✓ Everything looks good.") || m.counts[Doctor] != 0 {
		t.Errorf("no problems:\n%s", s)
	}
}

// An issue whose fix another screen offers as its own item is left out;
// without the item, Doctor lists the issue.
func TestDoctorLeavesOutHandled(t *testing.T) {
	issue := func(f Fix) Issue { return Issue{Error: true, Message: NewLine("issue " + f.Name), Fix: f} }
	f := newFake()
	f.snap.Sources.Sources[1].Missing = true
	f.snap.Doctor.Failed = nil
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
	open(m, Doctor)
	if got, want := doctorTitles(m), []string{"issue team-ctx", "issue obs:grafana", "issue codex"}; !slices.Equal(got, want) {
		t.Errorf("rows %q, want %q", got, want)
	}
	if m.counts[Doctor] != 3 {
		t.Errorf("Doctor's count %d, want 3", m.counts[Doctor])
	}
}

// enter runs a fix that needs no decision, in the background, and shows
// what it said; the fixed problem leaves the list. A fix that fails shows
// its error.
func TestDoctorRunsFix(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, false)
	onProblem(t, m, setupIssue)
	_, cmd := m.Update(kEnter)
	if len(f.fixes) != 0 || len(m.app.writes) != 1 {
		t.Fatalf("the fix didn't stay in a write: %d fixes, %d writes", len(f.fixes), len(m.app.writes))
	}
	if s := plainFrame(m); !strings.Contains(s, "Fixing: set up codex…") || !strings.Contains(s, "fixing…") {
		t.Errorf("the fix's progress isn't shown:\n%s", s)
	}
	run(m, cmd)
	if len(f.fixes) != 1 || f.fixes[0].Name != "codex" || f.fixes[0].Kind != "setup" {
		t.Fatalf("fixes run: %+v", f.fixes)
	}
	s := plainFrame(m)
	if !strings.Contains(s, "ran set up codex") || !strings.Contains(s, "✓ Done: set up codex.") {
		t.Errorf("the result isn't shown:\n%s", s)
	}
	if slices.ContainsFunc(doctorTitles(m), func(s string) bool { return strings.HasPrefix(s, setupIssue) }) {
		t.Error("the fixed issue is still listed")
	}
	f.fixErr = errors.New("ctxtra source download: fetch failed\x1b[2J")
	onProblem(t, m, downloadIssue)
	press(m, kEnter)
	if s := plainFrame(m); !strings.Contains(s, `✕ ctxtra source download: fetch failed\u001b[2J`) || strings.Contains(s, "✓ Done") {
		t.Errorf("the error isn't shown:\n%s", s)
	}
}

// One fix runs at a time, each on the state the last one left: the next
// waits until Doctor read the state after the fix ended.
func TestDoctorFixWaitsForReload(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, false)
	onProblem(t, m, downloadIssue)
	_, fixCmd := m.Update(kEnter)
	// A snapshot read while the fix runs doesn't end the wait.
	_, read := m.Update(reload())
	run(m, read)
	onProblem(t, m, setupIssue)
	if _, cmd := m.Update(kEnter); cmd != nil || len(m.app.writes) != 1 {
		t.Fatalf("a second fix started while one runs: %d writes", len(m.app.writes))
	}
	m.Update(fixCmd()) // the reload it returns doesn't run
	onProblem(t, m, setupIssue)
	if _, cmd := m.Update(kEnter); cmd != nil {
		t.Fatal("a fix can run before Doctor read the state again")
	}
	_, read = m.Update(reload())
	run(m, read)
	onProblem(t, m, setupIssue)
	if _, cmd := m.Update(kEnter); cmd == nil {
		t.Error("after the reload, no fix can run")
	}
}

// Decisions open on the screen where they are made: trust on Sources,
// approve and sign-in on MCP servers. A problem without a fix runs
// nothing.
func TestDoctorRoutesFix(t *testing.T) {
	t.Run("trust", func(t *testing.T) {
		f := newFake()
		name := f.snap.Sources.Sources[0].Name
		f.snap.Doctor.Issues = []Issue{{Message: NewLine(name + " needs a decision"), Fix: Fix{Action: FixTrust, Kind: "source-trust", Name: name, Label: NewLine("trust")}}}
		m := testModel(f, 120, 34, false)
		onProblem(t, m, name+" needs a decision")
		press(m, kEnter)
		if len(f.fixes) != 0 {
			t.Errorf("a decision ran: %+v", f.fixes)
		}
		if _, ok := m.dialogs[len(m.dialogs)-1].(*trustDialog); m.cur != Sources || !m.onScreen || len(m.dialogs) != 1 || !ok {
			t.Errorf("screen %s, on screen %v, dialogs %T", def(m.cur).title, m.onScreen, m.dialogs)
		}
	})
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
			open(m, Doctor)
			run(m, m.screens[Doctor].(*doctor).open(Fix{Action: tc.action, Name: tc.ref, Label: NewLine("decide")}))
			if m.cur != MCP || !m.onScreen {
				t.Fatalf("screen %s, on screen %v", def(m.cur).title, m.onScreen)
			}
			if r := m.screens[MCP].(*mcpScreen).row(); r == nil || r.Ref != tc.ref {
				t.Errorf("selected %+v", r)
			}
			switch tc.action {
			case FixApprove:
				if _, ok := m.dialogs[0].(*approveDialog); len(m.dialogs) != 1 || !ok {
					t.Errorf("dialogs %T", m.dialogs)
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
		m := testModel(f, 120, 34, false)
		onProblem(t, m, failedRun)
		if _, cmd := m.Update(kEnter); cmd != nil || len(m.dialogs) != 0 {
			t.Errorf("enter on a failed run does something: %d dialogs", len(m.dialogs))
		}
		if slices.ContainsFunc(m.screens[Doctor].Keys(), func(k key.Binding) bool { return k.Help().Key == "enter" }) {
			t.Error("the key bar offers enter on a failed run")
		}
	})
}

// A failed hook run shows its agent, folder, age and error; outside text
// keeps its rows.
func TestDoctorFailedRun(t *testing.T) {
	f := newFake()
	f.snap.Doctor.Failed = []HookRun{{When: now.Add(-time.Hour), Agent: NewLine("codex"), Event: NewLine("SessionStart"),
		Folder: NewLine("~/dev/x\n\x1b[31m"), Errors: []Line{NewLine("can't read the config\nsecond row"), NewLine("can't start the update check")}}}
	f.snap.Doctor.Issues[0].Message = NewLine("evil\nrow\x1b]8;;x\x07")
	m := testModel(f, 200, 34, false)
	onProblem(t, m, "Hook run failed")
	frame := m.render()
	checkFrame(t, frame, 200, 34)
	s := ansi.Strip(frame)
	for _, want := range []string{`✕  Hook run failed · codex in ~/dev/x\u000a\u001b[31m`, `codex SessionStart in ~/dev/x\u000a\u001b[31m, 1h ago:`,
		`can't read the config\u000asecond row`, "can't start the update check", `evil\u000arow\u001b]8;;x\u0007`} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	for _, seq := range []string{"\x1b[31m", "\x1b]8", "\x07"} {
		if strings.Contains(frame, seq) {
			t.Errorf("the frame has %q from outside text", seq)
		}
	}
}

// A fix's long output keeps its outcome in view, and a long problem is cut;
// e shows all of both.
func TestDoctorLongText(t *testing.T) {
	for _, size := range [][2]int{{90, 26}, {120, 34}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			t.Parallel()
			f := newFake()
			f.snap.Doctor = DoctorData{Issues: []Issue{{Error: true, Message: NewLine("An agent needs setup"), Fix: Fix{Action: FixRun, Kind: "setup-all", Label: NewLine("set up agents")}}}}
			for i := range 12 {
				f.snap.Doctor.Issues = append(f.snap.Doctor.Issues, Issue{Error: true, Message: NewLine(fmt.Sprintf("Problem %d", i))})
			}
			f.snap.Doctor.Issues[0].Details = []Line{NewLine(strings.Repeat("The instruction file is unavailable and has a long source and binding name. ", 30) + "END OF PROBLEM")}
			f.fixOut = NewText(strings.Repeat("Set up an agent and changed its hooks file.\n", 30) + "LAST OUTPUT")
			f.fixErr = errors.New("FINAL FAILURE: permission denied while writing setup.json")
			m := testModel(f, size[0], size[1], false)
			open(m, Doctor)
			press(m, kEnter)
			frame := m.render()
			checkFrame(t, frame, size[0], size[1])
			s := ansi.Strip(frame)
			if !strings.Contains(s, "✕ FINAL FAILURE") || !strings.Contains(s, "… e shows all of it") || !strings.Contains(s, "e the whole text") {
				t.Errorf("%v: the outcome isn't in view, or the cut isn't marked:\n%s", size, s)
			}
			if strings.Contains(s, "END OF PROBLEM") || strings.Contains(s, "LAST OUTPUT") {
				t.Errorf("%v: nothing is cut:\n%s", size, s)
			}
			press(m, tea.KeyPressMsg{Code: 'e', Text: "e"})
			if len(m.dialogs) != 1 {
				t.Fatal("e opens no dialog")
			}
			var text string
			for range 100 {
				text += strings.Join(strings.Fields(dialogText(m)), " ")
				press(m, kDown)
			}
			for _, want := range []string{"An agent needs setup", "END OF PROBLEM", "LAST OUTPUT", "FINAL FAILURE: permission denied while writing setup.json"} {
				if !strings.Contains(text, want) {
					t.Errorf("%v: the dialog has no %q:\n%s", size, want, text)
				}
			}
		})
	}
}
