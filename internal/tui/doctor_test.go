package tui

import (
	"bytes"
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

// open goes from Home to screen id in the menu and gives it the keyboard.
func open(m *model, id ScreenID) {
	for m.cur != id {
		press(m, kDown)
	}
	press(m, kTab)
}

func TestDoctorFrames(t *testing.T) {
	for _, tc := range []struct {
		name  string
		w, h  int
		plain bool
		keys  []tea.KeyPressMsg
	}{
		{name: "doctor_dark_120x34", w: 120, h: 34},
		{name: "doctor_dark_90x26", w: 90, h: 26},
		{name: "doctor_nocolor_120x34", w: 120, h: 34, plain: true},
		{name: "doctor_details_dark_120x34", w: 120, h: 34, keys: []tea.KeyPressMsg{kDown, kEnter}},
		{name: "doctor_details_dark_90x26", w: 90, h: 26, keys: []tea.KeyPressMsg{kEnter}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := testModel(newFake(), tc.w, tc.h, tc.plain)
			open(m, Doctor)
			press(m, tc.keys...)
			frame := m.render()
			checkFrame(t, frame, tc.w, tc.h)
			golden(t, tc.name, frame)
		})
	}
}

// issue is the Doctor issue whose fix is kind.
func issueOf(t *testing.T, f *fake, kind string) int {
	t.Helper()
	for i, it := range f.snap.Doctor.Issues {
		if it.Fix.Kind == kind {
			return i
		}
	}
	t.Fatalf("no issue with a fix of kind %s", kind)
	return 0
}

// Setup fix: enter in the details of codex's setup issue sets up codex
// again, and the issue leaves the list.
func TestDoctorRunsFix(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, false)
	open(m, Doctor)
	for range issueOf(t, f, "setup") {
		press(m, kDown)
	}
	press(m, kEnter, kEnter)
	if len(f.fixes) != 1 || f.fixes[0].Name != "codex" || f.fixes[0].Kind != "setup" {
		t.Fatalf("fixes run: %+v", f.fixes)
	}
	s := ansi.Strip(m.render())
	if !strings.Contains(s, "ran set up codex") || !strings.Contains(s, "✓ Done.") {
		t.Errorf("the dialog doesn't show the result:\n%s", s)
	}
	if strings.Contains(strings.Join(strings.Split(s, "\n")[6:12], "\n"), "codex: SessionStart") && len(m.snap.Doctor.Issues) != 3 {
		t.Errorf("the issue is still listed: %d issues", len(m.snap.Doctor.Issues))
	}
	// enter closes the dialog once the fix ran; it runs nothing again.
	press(m, kEnter)
	if len(m.dialogs) != 0 || len(f.fixes) != 1 {
		t.Errorf("%d dialogs, %d fixes", len(m.dialogs), len(f.fixes))
	}
	if strings.Contains(ansi.Strip(m.render()), "codex: SessionStart") {
		t.Error("the fixed issue is still on Doctor")
	}

	// A fix that fails shows its error.
	f.fixErr = errors.New("ctxtra source download: fetch failed\x1b[2J")
	press(m, kUp, kUp, kUp, kEnter, kEnter)
	if s := ansi.Strip(m.render()); !strings.Contains(s, `fetch failed\u001b[2J`) || strings.Contains(s, "✓ Done.") {
		t.Errorf("the error isn't shown:\n%s", s)
	}
}

// Decisions open their dialog on the screen where they are made.
func TestDoctorRoutesFix(t *testing.T) {
	for _, tc := range []struct {
		action FixAction
		kind   string
		open   func(dialog) bool
	}{
		{FixReview, "source-update", func(d dialog) bool { _, ok := d.(*reviewDialog); return ok }},
		{FixTrust, "source-trust", func(d dialog) bool { _, ok := d.(*trustDialog); return ok }},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			f := newFake()
			name := f.snap.Sources.Sources[0].Name
			f.snap.Doctor.Issues = []Issue{{Message: NewLine(name + " needs a decision"), Fix: Fix{Action: tc.action, Kind: tc.kind, Name: name, Label: NewLine("decide")}}}
			m := testModel(f, 120, 34, false)
			open(m, Doctor)
			press(m, kEnter)
			if s := ansi.Strip(m.render()); !strings.Contains(s, "enter  Decide") {
				t.Errorf("the dialog doesn't offer the fix:\n%s", s)
			}
			press(m, kEnter)
			if len(f.fixes) != 0 {
				t.Errorf("a decision ran: %+v", f.fixes)
			}
			if m.cur != Sources || !m.onScreen || len(m.dialogs) != 1 || !tc.open(m.dialogs[0]) {
				t.Errorf("screen %s, on screen %v, dialogs %T", def(m.cur).title, m.onScreen, m.dialogs)
			}
		})
	}
	// Approve and sign-in open on MCP servers, for the server they name.
	for _, tc := range []struct {
		action FixAction
		ref    string
	}{{FixApprove, "obs:grafana"}, {FixSignIn, "linear"}} {
		t.Run(tc.ref, func(t *testing.T) {
			f := newFake().withMCP()
			f.snap.Doctor.Issues = []Issue{{Message: NewLine(tc.ref + " needs you"), Fix: Fix{Action: tc.action, Name: tc.ref, Label: NewLine("decide")}}}
			var ran []string
			execProcess = func(c *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
				ran = append(ran, strings.Join(c.Args, " "))
				return nil
			}
			t.Cleanup(func() { execProcess = tea.ExecProcess })
			m := testModel(f, 120, 34, false)
			open(m, Doctor)
			press(m, kEnter, kEnter)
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
		f.snap.Doctor.Issues = []Issue{{Error: true, Message: NewLine("binding infra: ~/infra.md is not a file")}}
		m := testModel(f, 120, 34, false)
		open(m, Doctor)
		press(m, kEnter, kEnter)
		if s := ansi.Strip(m.render()); len(f.fixes) != 0 || len(m.dialogs) != 1 || strings.Contains(s, "Fix:") || strings.Contains(s, "ctxtra ") {
			t.Errorf("no fix: %d fixes, %d dialogs\n%s", len(f.fixes), len(m.dialogs), s)
		}
	})
}

// Missing file: the error with the binding, the file and line, and the
// agents; Home counts doctor's errors as one item.
func TestDoctorIssue(t *testing.T) {
	f := newFake()
	f.snap.Doctor.Issues = []Issue{{Error: true, Message: NewLine("~/.config/ctxtra/config.yaml: line 13: binding infra: ~/infra.md is not a file; the entry is left out"),
		Agents: []Line{NewLine("claude-code"), NewLine("codex")}}}
	m := testModel(f, 120, 34, false)
	if got := doctorAttention(m.snap); len(got) != 1 || got[0].Title.String() != "Doctor finds 1 error" {
		t.Errorf("Home items %+v", got)
	}
	open(m, Doctor)
	press(m, kEnter)
	s := ansi.Strip(m.render())
	for _, want := range []string{"line 13: binding infra: ~/infra.md is not a file", "Agents: claude-code, codex"} {
		if !strings.Contains(s, want) {
			t.Errorf("no %q:\n%s", want, s)
		}
	}
	f.snap.Doctor.Issues[0].Error = false
	if got := doctorAttention(&f.snap); len(got) != 0 {
		t.Errorf("a notice is a Home item: %+v", got)
	}
}

// A failed hook run: Doctor shows it with its error. Outside text keeps
// its rows.
func TestDoctorRuns(t *testing.T) {
	f := newFake()
	f.snap.Doctor.Runs = []HookRun{{When: now.Add(-time.Minute), Agent: NewLine("codex"), Event: NewLine("SessionStart"),
		Folder: NewLine("~/dev/x\n\x1b[31m"), Result: NewLine("can't read the config\nsecond row"), Failed: true}}
	f.snap.Doctor.Issues[0].Message = NewLine("evil\nrow\x1b]8;;x\x07")
	m := testModel(f, 200, 34, false)
	open(m, Doctor)
	frame := m.render()
	checkFrame(t, frame, 200, 34)
	s := ansi.Strip(frame)
	for _, want := range []string{`1m     codex         SessionStart   ~/dev/x\u000a\u001b[31m`, `can't read the config\u000asecond row`, `evil\u000arow\u001b]8;;x\u0007`} {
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

// Doctor as Bubble Tea runs it: the issues, then the details of one.
func TestDoctorRun(t *testing.T) {
	tm := teatest.NewTestModel(t, newModel(&app{backend: newFake(), ctx: t.Context(), now: func() time.Time { return now }}, true),
		teatest.WithInitialTermSize(120, 34))
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("Home isn't built yet")) })
	tm.Send(kDown)
	tm.Send(kTab)
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("RECENT HOOK RUNS")) })
	tm.Send(kEnter)
	teatest.WaitFor(t, tm.Output(), func(b []byte) bool { return bytes.Contains(b, []byte("enter  Download")) })
	tm.Send(kEsc)
	tm.Send(kEsc)
	tm.Send(kQ)
	tm.WaitFinished(t, teatest.WithFinalTimeout(5*time.Second))
}

// esc while a fix runs closes its dialog; the fix's end still reads the
// state again, and no other fix starts meanwhile.
func TestDoctorCloseRunningFix(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, false)
	open(m, Doctor)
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
	if len(f.fixes) != 0 || !strings.Contains(ansi.Strip(m.render()), "Another fix is running") {
		t.Errorf("a second fix while one runs: %d fixes run\n%s", len(f.fixes), ansi.Strip(m.render()))
	}
	press(m, kEsc)
	reads := f.readCount()
	run(m, fixCmd)
	if len(f.fixes) != 1 || f.readCount() != reads+1 {
		t.Errorf("%d fixes, %d reads after the fix ended, want 1 and %d", len(f.fixes), f.readCount(), reads+1)
	}
	if strings.Contains(ansi.Strip(m.render()), "~/.config/ctxtra/config.yaml: line 9") {
		t.Error("the fixed issue is still listed")
	}
	press(m, kEnter)
	if s := ansi.Strip(m.render()); strings.Contains(s, "Another fix is running") || !strings.Contains(s, "enter  Set up codex") {
		t.Errorf("after the fix ended, the next one can't run:\n%s", s)
	}
}

// A dialog opened while a fix runs doesn't run its fix after Doctor read
// the state again: the issue may be fixed.
func TestDoctorStaleDialog(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, false)
	open(m, Doctor)
	press(m, kEnter)
	_, fixCmd := m.Update(kEnter)
	press(m, kEsc, kEnter)
	run(m, fixCmd)
	press(m, kEnter)
	if s := ansi.Strip(m.render()); len(f.fixes) != 1 || !strings.Contains(s, "open the issue again") || strings.Contains(s, "enter  Download") {
		t.Errorf("%d fixes run; the stale dialog:\n%s", len(f.fixes), s)
	}
	press(m, kEsc, kEnter)
	if s := ansi.Strip(m.render()); !strings.Contains(s, "enter  Set up codex") {
		t.Errorf("a dialog opened after the reload can't run its fix:\n%s", s)
	}
}

// A fix that ended keeps the next one waiting until Doctor read the state
// again: until then, an open issue may be fixed already.
func TestDoctorFixWaitsForReload(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, false)
	open(m, Doctor)
	press(m, kEnter)
	_, fixCmd := m.Update(kEnter)
	press(m, kEsc)
	m.Update(fixCmd()) // the reload it returns doesn't run
	press(m, kEnter)
	if s := ansi.Strip(m.render()); strings.Contains(s, "enter  Download") {
		t.Errorf("a fix can run before Doctor read the state again:\n%s", s)
	}
	press(m, kEsc)
	_, read := m.Update(reload())
	run(m, read)
	press(m, kEnter)
	if s := ansi.Strip(m.render()); !strings.Contains(s, "enter  Set up codex") {
		t.Errorf("after the reload, no fix can run:\n%s", s)
	}
}
