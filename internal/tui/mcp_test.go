package tui

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// mcpFake is the MCP part of the fake backend: what the approve dialog
// reads, and the calls of the actions.
type mcpFake struct {
	approval   map[string]*MCPApproval
	approveErr error
	calls      []string
}

func (f *fake) MCPApproval(_ context.Context, ref string) (*MCPApproval, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mcp.calls = append(f.mcp.calls, "view "+ref)
	if v := f.mcp.approval[ref]; v != nil {
		return v, nil
	}
	return nil, fmt.Errorf("no MCP server %q", ref)
}

func (f *fake) Approve(_ context.Context, ref, fingerprint string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mcp.calls = append(f.mcp.calls, "approve "+ref+" "+fingerprint)
	if f.mcp.approveErr != nil {
		return f.mcp.approveErr
	}
	f.setServer(ref, func(s *MCPServer) { s.Approval, s.ApprovalText = Approved, NewLine("approved") })
	return nil
}

func (f *fake) Revoke(_ context.Context, ref string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mcp.calls = append(f.mcp.calls, "revoke "+ref)
	f.setServer(ref, func(s *MCPServer) { s.Approval, s.ApprovalText = ApprovalDeclined, NewLine("approval declined") })
	return nil
}

func (f *fake) Logout(_ context.Context, ref string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mcp.calls = append(f.mcp.calls, "logout "+ref)
	f.setServer(ref, func(s *MCPServer) { s.SignIn, s.SignInText = SignInNotDone, NewLine("not signed in") })
	return nil
}

func (f *fake) LoginCommand(ref string) *exec.Cmd { return exec.Command("ctxtra", "mcp", "login", ref) }

func (f *fake) setServer(ref string, change func(*MCPServer)) {
	servers := slices.Clone(f.snap.MCP.Servers)
	for i := range servers {
		if servers[i].Ref == ref {
			change(&servers[i])
		}
	}
	f.snap.MCP.Servers = servers
}

func (f *fake) mcpCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.mcp.calls)
}

// withMCP is the fake with the previews' MCP servers: obs:grafana changed
// in the accepted commit, linear's sign-in expired, and the last session
// here was Claude Code's.
func (f *fake) withMCP() *fake {
	f.snap.MCP = MCPData{
		Credentials: NewLine("encrypted, the key in the OS keychain"),
		Servers: []MCPServer{
			{Ref: "obs:grafana", ID: NewLine("obs:grafana"), Remote: true, Source: NewLine("obs"), Commit: NewLine("4c2e1aa"),
				Approval: ApprovalChanged, ApprovalText: NewLine("approval needed: its definition changed since it was approved on this machine"),
				SignIn: SignedIn, SignInText: NewLine("signed in with https://grafana.acme.dev"), SignInAt: now.Add(-72 * time.Hour)},
			{Ref: "linear", ID: NewLine("linear"), Remote: true, Approval: ApprovalNotRequired, ApprovalText: NewLine("approval not required"),
				SignIn: SignInNeeded, SignInText: NewLine("needs sign-in: the provider rejected the refresh token"), SignInAt: now.Add(-49 * time.Hour), Here: Served},
			{Ref: "github", ID: NewLine("github"), Remote: true, Approval: ApprovalNotRequired, ApprovalText: NewLine("approval not required"),
				SignIn: SignedIn, SignInText: NewLine("signed in with https://github.com/login/oauth")},
			{Ref: "iam-team:jira", ID: NewLine("iam-team:jira"), Remote: true, Source: NewLine("iam-team"), Commit: NewLine("91be0c2"),
				Approval: Approved, ApprovalText: NewLine("approved"), SignIn: SignedIn, SignInText: NewLine("signed in with https://id.atlassian.com")},
			{Ref: "sentry", ID: NewLine("sentry"), Remote: true, Approval: ApprovalNotRequired, ApprovalText: NewLine("approval not required"),
				SignIn: SignInNotKnown, SignInText: NewLine("not known yet: no session has tried it")},
			{Ref: "pg", ID: NewLine("pg"), Approval: ApprovalNotRequired, ApprovalText: NewLine("approval not required"),
				SignIn: SignInNotNeeded, SignInText: NewLine("none needed"), Here: Served, Notes: NewLine("the dev database\nnot prod")},
		},
		Session: &MCPSession{Agent: NewLine("claude-code"), Started: now.Add(-4 * time.Minute), DeadlineMs: 1500, ListMs: 500, ResolveMs: 40,
			Servers: []MCPSessionServer{
				{Name: NewLine("linear"), State: Missing, Reason: NewLine("needs sign-in: the server rejected the sign-in")},
				{Name: NewLine("pg"), State: Ready, Ms: 300},
			}},
	}
	f.mcp.approval = map[string]*MCPApproval{"obs:grafana": {
		ID: NewLine("obs:grafana"), Source: NewLine("obs"), Commit: NewLine("4c2e1aa"), State: ApprovalChanged, Fingerprint: "fp-new", Known: true,
		Lines: []DefLine{
			{' ', NewLine("origin: https://github.com/acme/obs-ctx.git")},
			{' ', NewLine("type: remote")},
			{'-', NewLine("url: https://grafana.acme.dev/mcp")},
			{'+', NewLine("url: https://mcp.grafana-cloud.example/acme")},
			{' ', NewLine("scopes:")},
			{' ', NewLine("  - read")},
		},
		Hosts: []Line{NewLine("mcp.grafana-cloud.example")},
	}}
	return f
}

// toMCP moves from the menu to MCP servers' rows.
var toMCP = []tea.KeyPressMsg{kDown, kDown, kDown, kDown, kDown, kEnter}

var (
	kV = tea.KeyPressMsg{Code: 'v', Text: "v"}
	kO = tea.KeyPressMsg{Code: 'o', Text: "o"}
	kL = tea.KeyPressMsg{Code: 'l', Text: "l"}
)

func mcpScreenText(m *model) string { return ansi.Strip(m.render()) }

func TestMCPGoldenFrames(t *testing.T) {
	for _, tc := range []struct {
		name  string
		w, h  int
		plain bool
		keys  []tea.KeyPressMsg
	}{
		{name: "mcp_dark_120x34", w: 120, h: 34, keys: toMCP},
		{name: "mcp_dark_90x26", w: 90, h: 26, keys: toMCP},
		{name: "mcp_nocolor_120x34", w: 120, h: 34, plain: true, keys: toMCP},
		{name: "mcp_approve_dark_120x34", w: 120, h: 34, keys: append(slices.Clone(toMCP), kA)},
		{name: "mcp_revoke_dark_120x34", w: 120, h: 34, keys: append(slices.Clone(toMCP), kDown, kDown, kDown, kV)},
		{name: "mcp_signout_dark_90x26", w: 90, h: 26, keys: append(slices.Clone(toMCP), kDown, kO)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := testModel(newFake().withMCP(), tc.w, tc.h, tc.plain)
			press(m, tc.keys...)
			frame := m.render()
			checkFrame(t, frame, tc.w, tc.h)
			golden(t, tc.name, frame)
		})
	}
}

// The table says what each server needs, with the CLI's words in the
// selected server's details, and what the last session here got.
func TestMCPScreen(t *testing.T) {
	m := testModel(newFake().withMCP(), 120, 34, false)
	press(m, toMCP...)
	sc := mcpScreenText(m)
	for _, want := range []string{
		"6 servers · 2 used here", "credentials: encrypted, the key in the OS keychain",
		"obs:grafana", "source obs", "approve again",
		"approval needed: its definition changed since it was approved on this machine",
		"needs sign-in · 2d", "not known yet", "none needed",
		"LAST SESSION HERE  claude-code, 4m ago",
		"first tool list after 0.5 s (waits up to 1.5 s) · ctxtra's own start 0.04 s",
		"missing: needs sign-in: the server rejected the sign-in",
	} {
		if !strings.Contains(sc, want) {
			t.Errorf("the screen has no %q:\n%s", want, sc)
		}
	}
	// A line break in the notes stays on its row.
	press(m, kDown, kDown, kDown, kDown, kDown)
	if sc := mcpScreenText(m); !strings.Contains(sc, `the dev database\u000anot prod`) {
		t.Errorf("pg's notes aren't one escaped line:\n%s", sc)
	}
}

// Without servers the screen says so, and names no command to run.
func TestMCPEmpty(t *testing.T) {
	f := newFake().withMCP()
	f.snap.MCP.Servers = nil
	m := testModel(f, 120, 34, false)
	press(m, toMCP...)
	sc := mcpScreenText(m)
	if !strings.Contains(sc, "No MCP servers in the config or the manifests of its sources.") || strings.Contains(sc, "ctxtra mcp") {
		t.Errorf("empty screen:\n%s", sc)
	}
}

// Home lists servers to approve and sign-ins a state file says are needed;
// a server whose sign-in isn't known yet isn't on Home.
func TestMCPAttention(t *testing.T) {
	s, _ := newFake().withMCP().Snapshot(context.Background())
	var got []string
	for _, it := range mcpAttention(s) {
		got = append(got, it.Title.String())
	}
	if want := []string{"Approve obs:grafana", "Sign in to linear"}; !slices.Equal(got, want) {
		t.Errorf("items %q, want %q", got, want)
	}
	m := testModel(newFake().withMCP(), 120, 34, false)
	if m.counts[MCP] != 2 {
		t.Errorf("menu count %d, want 2", m.counts[MCP])
	}
}

// A bound server that isn't approved says so in the here column.
func TestMCPBoundButNotServed(t *testing.T) {
	f := newFake().withMCP()
	f.snap.MCP.Servers[0].Here = BoundUnapproved
	m := testModel(f, 120, 34, false)
	press(m, toMCP...)
	sc := mcpScreenText(m)
	for _, want := range []string{"bound, unapproved", "bound here, but sessions don't get it until it is approved"} {
		if !strings.Contains(sc, want) {
			t.Errorf("no %q:\n%s", want, sc)
		}
	}
}

// A late server: in an agent that keeps the first tool list, the session
// didn't get its tools; in one that takes list changes, they were added.
func TestMCPLateServer(t *testing.T) {
	for _, tc := range []struct {
		agent string
		keeps bool
		want  string
	}{{"codex", true, "this session didn't get its tools"}, {"claude-code", false, "added with a tool list change"}} {
		f := newFake().withMCP()
		f.snap.MCP.Session = &MCPSession{Agent: NewLine(tc.agent), Started: now, DeadlineMs: 10000, ListMs: 10000, ResolveMs: 50, KeepsFirstList: tc.keeps,
			Servers: []MCPSessionServer{{Name: NewLine("pg"), State: Late, Reason: NewLine("too slow for the first tool list"), Ms: 15200}}}
		m := testModel(f, 120, 34, false)
		press(m, toMCP...)
		want := "later: too slow for the first tool list, after 15.2 s; " + tc.want
		if sc := strings.Join(strings.Fields(mcpScreenText(m)), " "); !strings.Contains(sc, want) {
			t.Errorf("%s: no %q:\n%s", tc.agent, want, sc)
		}
	}
}

// a opens the approve dialog with the change and the new host; esc saves
// nothing; a in the dialog approves the definition shown.
func TestMCPApprove(t *testing.T) {
	f := newFake().withMCP()
	m := testModel(f, 120, 34, false)
	press(m, toMCP...)
	press(m, kA)
	sc := mcpScreenText(m)
	for _, want := range []string{"Approve obs:grafana", "from source obs at 4c2e1aa", "- url: https://grafana.acme.dev/mcp",
		"+ url: https://mcp.grafana-cloud.example/acme", "⚠ new host: mcp.grafana-cloud.example", "Approving connects to nothing",
		"Accepting the commit, this approval and the sign-in are separate"} {
		if !strings.Contains(sc, want) {
			t.Errorf("the dialog has no %q:\n%s", want, sc)
		}
	}
	press(m, kEsc)
	if len(m.dialogs) != 0 || slices.ContainsFunc(f.mcpCalls(), func(c string) bool { return strings.HasPrefix(c, "approve") }) {
		t.Fatalf("esc: dialogs %d, calls %q", len(m.dialogs), f.mcpCalls())
	}
	reads := f.readCount()
	press(m, kA, kA)
	if calls := f.mcpCalls(); !slices.Contains(calls, "approve obs:grafana fp-new") {
		t.Errorf("calls %q, want an approval of the fingerprint shown", calls)
	}
	if len(m.dialogs) != 0 || f.readCount() == reads {
		t.Errorf("after approving: dialogs %d, reads %d → %d", len(m.dialogs), reads, f.readCount())
	}
	sc = mcpScreenText(m)
	if !strings.Contains(sc, "approved obs:grafana on this machine; no connection or command started") || strings.Contains(sc, "approve again") {
		t.Errorf("after approving:\n%s", sc)
	}
}

// Definition changed while the dialog was open: the TUI says so and the
// row still needs approval.
func TestMCPApproveChanged(t *testing.T) {
	f := newFake().withMCP()
	f.mcp.approveErr = errors.New("obs:grafana changed while you considered approval; nothing saved")
	m := testModel(f, 120, 34, false)
	press(m, toMCP...)
	press(m, kA, kA)
	sc := mcpScreenText(m)
	if !strings.Contains(sc, "✕ obs:grafana changed while you considered approval; nothing saved") || !strings.Contains(sc, "approve again") {
		t.Errorf("after a changed definition:\n%s", sc)
	}
}

// Long definition: at 90×26, scrolling reaches every line, every change
// and every warning.
func TestMCPLongDefinition(t *testing.T) {
	f := newFake().withMCP()
	v := f.mcp.approval["obs:grafana"]
	v.Lines, v.Hosts = []DefLine{{' ', NewLine("type: local")}, {' ', NewLine("command:")}}, nil
	var want []string
	for i := range 20 {
		op := byte('+')
		if i%2 == 1 {
			op = '-'
		}
		v.Lines = append(v.Lines, DefLine{op, NewLine(fmt.Sprintf("  - --arg-%02d=https://h%02d.example/x", i, i))})
		v.Hosts = append(v.Hosts, NewLine(fmt.Sprintf("h%02d.example", i)))
		want = append(want, fmt.Sprintf("%c   - --arg-%02d", op, i), fmt.Sprintf("⚠ new host: h%02d.example", i))
	}
	v.Lines = append(v.Lines, DefLine{' ', NewLine("env:")})
	for i := range 20 {
		v.Lines = append(v.Lines, DefLine{' ', NewLine(fmt.Sprintf("  VAR_%02d: value", i))})
		want = append(want, fmt.Sprintf("VAR_%02d", i))
	}
	want = append(want, "are separate")
	m := testModel(f, 90, 26, false)
	press(m, toMCP...)
	press(m, kA)
	seen := ""
	for range 120 {
		frame := m.render()
		checkFrame(t, frame, 90, 26)
		seen += ansi.Strip(frame)
		press(m, kDown)
	}
	for _, w := range want {
		if !strings.Contains(seen, w) {
			t.Errorf("scrolling never shows %q", w)
		}
	}
}

// v asks first, saying what revoking keeps; confirming revokes.
func TestMCPRevoke(t *testing.T) {
	f := newFake().withMCP()
	m := testModel(f, 120, 34, false)
	press(m, toMCP...)
	press(m, kDown, kDown, kDown, kV)
	sc := mcpScreenText(m)
	for _, want := range []string{"Revoke iam-team:jira", "Its credentials and the provider's grants stay", "keep their connections"} {
		if !strings.Contains(sc, want) {
			t.Errorf("no %q:\n%s", want, sc)
		}
	}
	press(m, kEsc)
	if len(f.mcpCalls()) != 0 {
		t.Fatalf("esc called %q", f.mcpCalls())
	}
	press(m, kV, kV)
	if calls := f.mcpCalls(); !slices.Equal(calls, []string{"revoke iam-team:jira"}) {
		t.Errorf("calls %q", calls)
	}
	if sc := mcpScreenText(m); !strings.Contains(sc, "approval declined") {
		t.Errorf("the row doesn't show the revoke:\n%s", sc)
	}
}

// Quitting waits for a revoke, a sign-out or an approval that runs.
func TestMCPQuitWaits(t *testing.T) {
	for _, keys := range [][]tea.KeyPressMsg{{kDown, kDown, kDown, kV, kV}, {kDown, kDown, kDown, kO, kO}, {kA, kA}} {
		m := testModel(newFake().withMCP(), 120, 34, false)
		m.quitWait = 0
		press(m, toMCP...)
		press(m, keys[:len(keys)-1]...)
		_, write := m.Update(keys[len(keys)-1])
		if _, cmd := m.Update(kCtrlC); quits(cmd) || !m.quitting {
			t.Fatalf("%v: the app quits while the write runs", keys)
		}
		if _, cmd := m.Update(write()); !quits(cmd) {
			t.Errorf("%v: the app doesn't quit when the write ends", keys)
		}
	}
}

// o asks first, saying what signing out deletes and keeps.
func TestMCPSignOut(t *testing.T) {
	f := newFake().withMCP()
	m := testModel(f, 120, 34, false)
	press(m, toMCP...)
	press(m, kDown, kO)
	sc := mcpScreenText(m)
	for _, want := range []string{"Sign out of linear", "deletes the tokens and secret values of linear", "The provider isn't told"} {
		if !strings.Contains(sc, want) {
			t.Errorf("no %q:\n%s", want, sc)
		}
	}
	press(m, kO)
	if calls := f.mcpCalls(); !slices.Equal(calls, []string{"logout linear"}) {
		t.Errorf("calls %q", calls)
	}
}

// l runs ctxtra mcp login REF in the terminal, and reads the state again
// when it ends, whatever its exit code.
func TestMCPSignIn(t *testing.T) {
	for _, exit := range []error{nil, errors.New("exit status 130")} {
		var ran []string
		old := execProcess
		execProcess = func(c *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
			ran = append(ran, strings.Join(c.Args, " "))
			return func() tea.Msg { return fn(exit) }
		}
		f := newFake().withMCP()
		m := testModel(f, 120, 34, false)
		press(m, toMCP...)
		reads := f.readCount()
		if exit == nil {
			// The sign-in in the terminal worked.
			f.setServer("linear", func(s *MCPServer) {
				s.SignIn, s.SignInText = SignedIn, NewLine("signed in with https://linear.example")
			})
		}
		press(m, kDown, kL)
		execProcess = old
		if !slices.Equal(ran, []string{"ctxtra mcp login linear"}) {
			t.Errorf("ran %q", ran)
		}
		if f.readCount() == reads {
			t.Errorf("exit %v: the state wasn't read again", exit)
		}
		if sc := mcpScreenText(m); exit == nil && !strings.Contains(sc, "signed in with https://linear.example") {
			t.Errorf("linear's row doesn't say signed in:\n%s", sc)
		}
	}
}

// Keys apply only where the CLI command does something: no approve for a
// server of the config, no sign-in for a local server without secrets.
func TestMCPKeys(t *testing.T) {
	f := newFake().withMCP()
	m := testModel(f, 120, 34, false)
	press(m, toMCP...)
	press(m, kDown, kA, kV)
	press(m, kDown, kDown, kDown, kDown, kL, kO)
	if calls := f.mcpCalls(); len(calls) != 0 || len(m.dialogs) != 0 {
		t.Errorf("calls %q, dialogs %d", calls, len(m.dialogs))
	}
}

// At 90×26, down past the last row scrolls to every line of the last
// session.
func TestMCPScrollBelow(t *testing.T) {
	f := newFake().withMCP()
	ss := f.snap.MCP.Session
	var want []string
	for i := range 16 {
		ss.Servers = append(ss.Servers, MCPSessionServer{Name: NewLine(fmt.Sprintf("late%02d", i)), State: Late, Reason: NewLine("too slow"), Ms: 15000})
		want = append(want, fmt.Sprintf("late%02d", i))
	}
	m := testModel(f, 90, 26, false)
	press(m, toMCP...)
	seen := ""
	for range 60 {
		seen += mcpScreenText(m)
		press(m, kDown)
	}
	for _, w := range want {
		if !strings.Contains(seen, w) {
			t.Errorf("scrolling never shows %s", w)
		}
	}
	for range 60 {
		press(m, kUp)
	}
	if r := m.screens[MCP].(*mcpScreen); r.sel != 0 || r.more != 0 {
		t.Errorf("up doesn't come back: row %d, scrolled %d", r.sel, r.more)
	}
}

// a pressed twice before the dialog's data comes opens one dialog.
func TestMCPApproveOnce(t *testing.T) {
	f := newFake().withMCP()
	m := testModel(f, 120, 34, false)
	press(m, toMCP...)
	_, c1 := m.Update(kA)
	_, c2 := m.Update(kA)
	run(m, c1)
	run(m, c2)
	if len(m.dialogs) != 1 {
		t.Errorf("%d dialogs", len(m.dialogs))
	}
}

// A key pressed before the dialog's data comes, such as esc to leave the
// screen or a move to another row, cancels the dialog.
func TestMCPApproveCanceled(t *testing.T) {
	for _, k := range []tea.KeyPressMsg{kEsc, kDown, kV} {
		f := newFake().withMCP()
		m := testModel(f, 120, 34, false)
		press(m, toMCP...)
		_, c := m.Update(kA)
		press(m, k)
		dialogs := len(m.dialogs)
		run(m, c)
		if len(m.dialogs) != dialogs {
			t.Errorf("%s: the approve dialog opened after it", k)
		}
	}
}

// Signing out of a remote server says what stays.
func TestMCPSignOutSaysWhatStays(t *testing.T) {
	f := newFake().withMCP()
	m := testModel(f, 120, 34, false)
	press(m, toMCP...)
	press(m, kDown, kO)
	if sc := strings.Join(strings.Fields(mcpScreenText(m)), " "); !strings.Contains(sc, "client registration and callback port stay") {
		t.Errorf("the dialog doesn't say what stays:\n%s", mcpScreenText(m))
	}
}

// A long server ID fits the dialogs' titles at 90×26.
func TestMCPLongID(t *testing.T) {
	f := newFake().withMCP()
	id := "a_very_long_source_name_for_obs:grafana_with_a_long_server_name"
	f.snap.MCP.Servers[0].ID = NewLine(id)
	f.mcp.approval["obs:grafana"].ID = NewLine(id)
	m := testModel(f, 90, 26, false)
	press(m, toMCP...)
	press(m, kA)
	frame := m.render()
	checkFrame(t, frame, 90, 26)
	if !strings.Contains(ansi.Strip(frame), "Approve a_very_long_source_name_for_obs:grafana…") {
		t.Errorf("title:\n%s", ansi.Strip(frame))
	}
}
