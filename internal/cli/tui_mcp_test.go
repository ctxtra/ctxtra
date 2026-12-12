package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ctxtra/ctxtra/internal/manifest"
	"github.com/zalando/go-keyring"

	"github.com/ctxtra/ctxtra/internal/mcp/creds"
	sessionstatus "github.com/ctxtra/ctxtra/internal/mcp/status"
	"github.com/ctxtra/ctxtra/internal/mcp/upstream"
	"github.com/ctxtra/ctxtra/internal/source"
	"github.com/ctxtra/ctxtra/internal/state"
	"github.com/ctxtra/ctxtra/internal/testenv"
	"github.com/ctxtra/ctxtra/internal/tui"
	"github.com/ctxtra/ctxtra/internal/update"
)

const obsURL = "https://example.invalid/obs.git"

// obsSource is a home with the source obs, whose manifest declares the
// remote server grafana at each commit with the URL given, and whose lock
// accepts the commit current.
type obsSource struct {
	t      *testing.T
	home   string
	config string
}

func newObsSource(t *testing.T, commits map[string]string) *obsSource {
	h := testenv.Home(t)
	for commit, url := range commits {
		gen := source.GenDir(obsURL, "", commit)
		testenv.Write(t, filepath.Join(gen, manifest.FileName),
			"schema: ctxtra/source/v1\nmcp-servers:\n  grafana: {url: '"+url+"', scopes: [read]}\n")
	}
	o := &obsSource{t: t, home: h}
	o.config = testenv.Config(t, h, "schema: ctxtra/config/v1\nsources:\n  obs: {repo: '"+obsURL+"', branch: main}\n")
	return o
}

// accept makes commit the accepted one, with previous before it.
func (o *obsSource) accept(commit, previous string) {
	o.t.Helper()
	writeLock(o.t, o.config, "  obs:\n    repo: "+obsURL+"\n    branch: main\n    commit: "+commit+"\n")
	src := loadEnv().Catalog.Source("obs")
	id, url, follows := update.StateKey(src.Source)
	if err := state.Update(id, url, follows, func(e *state.Source) { e.Previous = previous }); err != nil {
		o.t.Fatal(err)
	}
}

// decide records a decision about grafana's definition at the accepted
// commit.
func (o *obsSource) decide(allowed bool) {
	o.t.Helper()
	s, ok := findServer("obs:grafana")
	if !ok {
		o.t.Fatal("no obs:grafana")
	}
	if err := creds.Open().DecideApproval(s, allowed); err != nil {
		o.t.Fatal(err)
	}
}

var (
	commitA = strings.Repeat("a", 40)
	commitB = strings.Repeat("b", 40)
	commitC = strings.Repeat("c", 40)
)

const (
	oldURL = "https://grafana.acme.dev/mcp"
	newURL = "https://mcp.grafana-cloud.example/acme"
)

func approvalView(t *testing.T) *tui.MCPApproval {
	t.Helper()
	v, err := tuiBackend{}.MCPApproval(t.Context(), "obs:grafana")
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func defLines(v *tui.MCPApproval) []string {
	var out []string
	for _, l := range v.Lines {
		out = append(out, string(l.Op)+l.Text.String())
	}
	return out
}

func hostNames(v *tui.MCPApproval) []string {
	var out []string
	for _, h := range v.Hosts {
		out = append(out, h.String())
	}
	return out
}

// The approve dialog shows the change from the approved earlier
// definition only when the previous commit is in the store and an allowed
// approval record holds its definition; else the whole definition, with
// every host.
func TestMCPApprovalView(t *testing.T) {
	whole := []string{" origin: repo:example.invalid/obs", " type: remote", " url: " + newURL, " scopes:", "   - read"}
	for _, tc := range []struct {
		name  string
		setup func(o *obsSource)
		known bool
	}{
		{"changed host", func(o *obsSource) { o.decide(true) }, true},
		{"previous commit cleaned from the store", func(o *obsSource) {
			o.decide(true)
			if err := os.RemoveAll(source.GenDir(obsURL, "", commitA)); err != nil {
				t.Fatal(err)
			}
		}, false},
		{"never approved", func(*obsSource) {}, false},
		{"declined", func(o *obsSource) { o.decide(false) }, false},
		{"revoked", func(o *obsSource) {
			o.decide(true)
			if _, err := revokeMCP("obs:grafana"); err != nil {
				t.Fatal(err)
			}
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := newObsSource(t, map[string]string{commitA: oldURL, commitB: newURL})
			o.accept(commitA, "")
			tc.setup(o)
			o.accept(commitB, commitA)
			v := approvalView(t)
			if v.Known != tc.known {
				t.Fatalf("known %v, want %v", v.Known, tc.known)
			}
			want, hosts := whole, []string{"mcp.grafana-cloud.example"}
			if tc.known {
				want = []string{" origin: repo:example.invalid/obs", " type: remote", "-url: " + oldURL, "+url: " + newURL, " scopes:", "   - read"}
			}
			if got := defLines(v); !slices.Equal(got, want) {
				t.Errorf("lines\n%q, want\n%q", got, want)
			}
			if got := hostNames(v); !slices.Equal(got, hosts) {
				t.Errorf("hosts %q, want %q", got, hosts)
			}
			if v.Source.String() != "obs" || v.Commit.String() != "bbbbbbb" {
				t.Errorf("source %q at %q", v.Source, v.Commit)
			}
		})
	}
}

// A previous definition that was never approved: the new commit keeps
// its new host, and the dialog still warns about every host.
func TestMCPApprovalViewPreviousNeverApproved(t *testing.T) {
	o := newObsSource(t, map[string]string{commitA: oldURL, commitB: newURL, commitC: newURL + "/v2"})
	o.accept(commitA, "")
	o.decide(true)
	o.accept(commitC, commitB)
	if v := approvalView(t); v.Known || !slices.Contains(hostNames(v), "mcp.grafana-cloud.example") {
		t.Errorf("known %v, hosts %q", v.Known, hostNames(v))
	}
}

// Opening the dialog creates no key and writes no file.
func TestMCPApprovalViewWritesNothing(t *testing.T) {
	o := newObsSource(t, map[string]string{commitA: oldURL, commitB: newURL})
	o.accept(commitA, "")
	o.decide(true)
	o.accept(commitB, commitA)
	before := files(t, o.home)
	approvalView(t)
	if after := files(t, o.home); !slices.Equal(before, after) {
		t.Errorf("files changed:\nbefore %q\nafter  %q", before, after)
	}
	if _, err := os.Stat(filepath.Join(creds.Open().Dir, "key.json")); err == nil {
		t.Error("opening the dialog created a key")
	}
}

// files are the files under dir outside the store, with size and time.
func files(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || strings.HasPrefix(p, source.StoreDir()) {
			return err
		}
		fi, err := d.Info()
		if err != nil {
			return err
		}
		out = append(out, fmt.Sprint(p, " ", fi.ModTime(), " ", fi.Size()))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// Approving saves the approval of the definition shown, and connects to
// nothing: the URLs don't resolve. A definition changed while the dialog
// was open saves nothing, and the dialog shows the new one when it opens
// again.
func TestMCPApproveFromApp(t *testing.T) {
	o := newObsSource(t, map[string]string{commitA: oldURL, commitB: newURL, commitC: newURL + "/v2"})
	o.accept(commitA, "")
	o.decide(true)
	o.accept(commitB, commitA)
	b := tuiBackend{}
	v := approvalView(t)
	o.accept(commitC, commitB)
	err := b.Approve(t.Context(), "obs:grafana", v.Fingerprint)
	if err == nil || !strings.Contains(err.Error(), "changed while you considered approval; nothing saved") {
		t.Fatalf("approve after a change: %v", err)
	}
	if s, _ := findServer("obs:grafana"); approvalState(s) != "approval needed" {
		t.Errorf("after a failed approval: %s", approvalState(s))
	}
	v = approvalView(t)
	if !slices.Contains(defLines(v), " url: "+newURL+"/v2") {
		t.Errorf("the dialog doesn't show the new definition: %q", defLines(v))
	}
	if err := b.Approve(t.Context(), "obs:grafana", v.Fingerprint); err != nil {
		t.Fatal(err)
	}
	if s, _ := findServer("obs:grafana"); approvalState(s) != "approved" {
		t.Errorf("after approving: %s", approvalState(s))
	}
	if err := b.Revoke(t.Context(), "obs:grafana"); err != nil {
		t.Fatal(err)
	}
	if s, _ := findServer("obs:grafana"); approvalState(s) != "approval declined" {
		t.Errorf("after revoking: %s", approvalState(s))
	}
}

func TestDiffLines(t *testing.T) {
	got := definitionDiffLines([]string{"a", "b", "c", "d"}, []string{"a", "x", "c", "d", "e"})
	var s []string
	for _, l := range got {
		s = append(s, string(l.op)+l.text)
	}
	if want := []string{" a", "-b", "+x", " c", " d", "+e"}; !slices.Equal(s, want) {
		t.Errorf("diff %q, want %q", s, want)
	}
}

// The servers' rows: approval as mcp list says it, sign-in from state
// files, "here" for the default agent with bound but unapproved servers
// apart, and the last session's record.
func TestMCPSnapshot(t *testing.T) {
	h := testenv.Home(t)
	for commit, url := range map[string]string{commitA: oldURL, commitB: newURL} {
		testenv.Write(t, filepath.Join(source.GenDir(obsURL, "", commit), manifest.FileName),
			"schema: ctxtra/source/v1\nmcp-servers:\n  grafana: {url: '"+url+"'}\n  build: {command: [build-mcp]}\n")
	}
	dir := filepath.Join(h, "dev", "app")
	testenv.Write(t, filepath.Join(dir, "README.md"), "x")
	cfg := testenv.Config(t, h, `schema: ctxtra/config/v1
sources:
  obs: {repo: '`+obsURL+`', branch: main}
mcp-servers:
  linear: {url: 'https://mcp.linear.example/mcp'}
  github: {url: 'https://api.github.example/mcp'}
  sentry: {url: 'https://mcp.sentry.example/mcp'}
  pg: {command: [pg-mcp], notes: "dev\ndb"}
bindings:
  - name: app
    location: {dirs: [~/dev/app]}
    mcp-servers: [linear, pg, 'obs:grafana']
`)
	writeLock(t, cfg, "  obs:\n    repo: "+obsURL+"\n    branch: main\n    commit: "+commitA+"\n")
	s, _ := findServer("obs:build")
	if err := creds.Open().DecideApproval(s, true); err != nil {
		t.Fatal(err)
	}
	s, _ = findServer("obs:grafana")
	if err := creds.Open().DecideApproval(s, true); err != nil {
		t.Fatal(err)
	}
	writeLock(t, cfg, "  obs:\n    repo: "+obsURL+"\n    branch: main\n    commit: "+commitB+"\n")
	stateDir := filepath.Join(creds.Open().Dir, "state")
	testenv.Write(t, filepath.Join(stateDir, "linear.json"), `{"version":1,"name":"linear","needs_login":true,"reason":"the provider rejected the refresh token","updated":"2026-12-06T12:00:00Z"}`)
	// An access token that expired and can be refreshed: the state file
	// says signed in.
	testenv.Write(t, filepath.Join(stateDir, "github.json"), `{"version":1,"name":"github","signed_in":true,"issuer":"https://github.example","updated":"2026-11-01T12:00:00Z"}`)
	for _, agent := range []string{"codex", "claude-code"} {
		if err := sessionstatus.Write(sessionstatus.Record{Dir: dir, Agent: agent, Started: time.Now().UTC(), DeadlineMs: 10000, ListMs: 10000, ResolveMs: 40,
			Servers: []sessionstatus.Server{{Name: "pg", State: sessionstatus.Late, Reason: "too slow for the first tool list", Ms: 15200}}}); err != nil {
			t.Fatal(err)
		}
		testenv.Write(t, filepath.Join(h, ".local/state/ctxtra/log.jsonl"), `{"ts":"`+time.Now().UTC().Format(time.RFC3339)+`","harness":"`+agent+`","event":"SessionStart","dir":"`+dir+`"}`+"\n")
		d := snapshot(t, dir).MCP
		rows := map[string]tui.MCPServer{}
		for _, r := range d.Servers {
			rows[r.Ref] = r
		}
		for ref, want := range map[string]struct {
			approval tui.Approval
			signIn   tui.SignIn
			here     tui.Here
		}{
			"linear":      {tui.ApprovalNotRequired, tui.SignInNeeded, tui.Served},
			"github":      {tui.ApprovalNotRequired, tui.SignedIn, tui.NotServed},
			"sentry":      {tui.ApprovalNotRequired, tui.SignInNotKnown, tui.NotServed},
			"pg":          {tui.ApprovalNotRequired, tui.SignInNotNeeded, tui.Served},
			"obs:grafana": {tui.ApprovalChanged, tui.SignInNotKnown, tui.BoundUnapproved},
			"obs:build":   {tui.Approved, tui.SignInNotNeeded, tui.NotServed},
		} {
			r, ok := rows[ref]
			if !ok {
				t.Fatalf("no row %s in %v", ref, d.Servers)
			}
			if r.Approval != want.approval || r.SignIn != want.signIn || r.Here != want.here {
				t.Errorf("%s: approval %d, sign-in %d, here %d; want %+v", ref, r.Approval, r.SignIn, r.Here, want)
			}
		}
		if r := rows["linear"]; r.SignInText.String() != "needs sign-in: the provider rejected the refresh token" || !r.SignInAt.Equal(time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)) {
			t.Errorf("linear: %q at %v", r.SignInText, r.SignInAt)
		}
		if r := rows["obs:grafana"]; r.Source.String() != "obs" || r.Commit.String() != "bbbbbbb" || !strings.HasPrefix(r.ApprovalText.String(), "approval needed") {
			t.Errorf("obs:grafana: %+v", r)
		}
		if r := rows["pg"]; r.Notes.String() != `dev\u000adb` {
			t.Errorf("pg's notes %q", r.Notes)
		}
		ss := d.Session
		if ss == nil || ss.Agent.String() != agent || ss.KeepsFirstList != (agent == "codex") || len(ss.Servers) != 1 || ss.Servers[0].State != tui.Late || ss.Servers[0].Ms != 15200 {
			t.Errorf("%s session: %+v", agent, ss)
		}
		// Approval and sign-in say what mcp list says, but for a sign-in
		// that no session has tried yet.
		var out bytes.Buffer
		Run([]string{"mcp", "list", "--json"}, IO{In: strings.NewReader(""), Out: &out, Err: &out}, "test")
		var list struct {
			Results []mcpInfo `json:"data"`
		}
		if err := json.Unmarshal(out.Bytes(), &list); err != nil {
			t.Fatalf("%v: %s", err, &out)
		}
		for _, l := range list.Results {
			r := rows[l.ID]
			if !strings.HasPrefix(r.ApprovalText.String(), l.Approval) || r.SignIn != tui.SignInNotKnown && r.SignInText.String() != l.SignIn {
				t.Errorf("%s: %q, %q; mcp list says %q, %q", l.ID, r.ApprovalText, r.SignInText, l.Approval, l.SignIn)
			}
		}
		if len(list.Results) != len(rows) {
			t.Errorf("%d rows, mcp list has %d", len(rows), len(list.Results))
		}
		if d.Credentials.String() != "none stored yet" {
			t.Errorf("credentials %q", d.Credentials)
		}
	}
}

// Hosts: several URLs in one value, a URL that doesn't parse, user info
// and ports; the source's own address isn't one.
func TestServerHosts(t *testing.T) {
	s := upstream.Server{Origin: "repo:example.invalid/obs", Command: []string{"run", "--allow=https://a.example,https://b.example;wss://user:pw@C.example:8443/x"},
		Env: map[string]string{"X": "https://d.example|https://e.example%2c/x", "Y": "http://[::1]:9/x"}}
	if got, want := serverHosts(s), []string{"::1", "a.example", "b.example", "c.example", "d.example", "e.example%2c"}; !slices.Equal(got, want) {
		t.Errorf("hosts %q, want %q", got, want)
	}
	// A ; or ' in user info: the real host is warned about.
	for _, s := range []upstream.Server{{URL: "https://user;x@real.example/mcp"}, {Command: []string{"run", "https://o'k@real.example/"}}} {
		if got := serverHosts(s); !slices.Contains(got, "real.example") {
			t.Errorf("hosts %q, want real.example among them", got)
		}
	}
}

// Values that differ only in spaces show apart.
func TestDefinitionShowsSpaces(t *testing.T) {
	a := definition(upstream.Server{Command: []string{"run", "a  b", " x", "", "e\x1b", `e\u001b`, "\t", `"\t"`}})
	want := []string{"type: local", "command:", "  - run", `  - "a  b"`, `  - " x"`, `  - ""`, `  - "e\x1b"`, `  - "e\\u001b"`, `  - "\t"`, `  - "\"\\t\""`}
	if !slices.Equal(a, want) {
		t.Errorf("definition %q, want %q", a, want)
	}
}

// A long definition that changes everywhere doesn't build a table past
// the bound.
func TestDiffLinesBound(t *testing.T) {
	a, b := make([]string, 20000), make([]string, 20000)
	for i := range a {
		a[i], b[i] = fmt.Sprint("a", i), fmt.Sprint("b", i)
	}
	a[0], b[0] = "same", "same"
	got := definitionDiffLines(a, b)
	if len(got) != 39999 || got[0] != (defLine{' ', "same"}) || got[1].op != '-' || got[len(got)-1] != (defLine{'+', "b19999"}) {
		t.Errorf("%d lines, %v … %v", len(got), got[:2], got[len(got)-1])
	}
}

// Revoked, then changed: the server isn't "changed since approved", and
// isn't listed on Home.
func TestMCPRevokedThenChanged(t *testing.T) {
	o := newObsSource(t, map[string]string{commitA: oldURL, commitB: newURL})
	o.accept(commitA, "")
	o.decide(true)
	if _, err := revokeMCP("obs:grafana"); err != nil {
		t.Fatal(err)
	}
	o.accept(commitB, commitA)
	s, _ := findServer("obs:grafana")
	if got, _ := approvalOf(s); got != tui.ApprovalNeeded {
		t.Errorf("approval %d, want needed", got)
	}
	if v := approvalView(t); v.State != tui.ApprovalNeeded {
		t.Errorf("dialog state %d", v.State)
	}
}

// A restored approval record without its lock file: reading it creates
// no file.
func TestMCPApprovalReadCreatesNoLock(t *testing.T) {
	o := newObsSource(t, map[string]string{commitA: oldURL, commitB: newURL})
	o.accept(commitA, "")
	o.decide(true)
	o.accept(commitB, commitA)
	locks, _ := filepath.Glob(filepath.Join(creds.Open().Dir, "approval", "*.lock"))
	for _, l := range locks {
		os.Remove(l)
	}
	approvalView(t)
	snapshot(t, o.home)
	if locks, _ := filepath.Glob(filepath.Join(creds.Open().Dir, "approval", "*.lock")); len(locks) > 0 {
		t.Errorf("reading created %q", locks)
	}
	if v := approvalView(t); !v.Known {
		t.Error("the approval record isn't read without its lock file")
	}
}

// Revoking from the app keeps the server's credentials.
func TestMCPRevokeKeepsCredentials(t *testing.T) {
	keyring.MockInit()
	h := testenv.Home(t)
	gen := source.GenDir(obsURL, "", commitA)
	testenv.Write(t, filepath.Join(gen, manifest.FileName), "schema: ctxtra/source/v1\nmcp-servers:\n  build: {command: [build-mcp], secret-env: [TOKEN]}\n")
	cfg := testenv.Config(t, h, "schema: ctxtra/config/v1\nsources:\n  obs: {repo: '"+obsURL+"', branch: main}\n")
	writeLock(t, cfg, "  obs:\n    repo: "+obsURL+"\n    branch: main\n    commit: "+commitA+"\n")
	s, _ := findServer("obs:build")
	store := openStore()
	if err := store.DecideApproval(s, true); err != nil {
		t.Fatal(err)
	}
	if _, err := store.EnsureKey(); err != nil {
		t.Fatal(err)
	}
	if err := store.SetSecrets(s, map[string]string{"TOKEN": "t0k"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := (tuiBackend{}).Revoke(t.Context(), "obs:build"); err != nil {
		t.Fatal(err)
	}
	if env, _, err := openStore().Secrets(s); err != nil || env["TOKEN"] != "t0k" {
		t.Errorf("after revoking: %v, %v", env, err)
	}
	if approvalState(s) != "approval declined" {
		t.Errorf("approval %q", approvalState(s))
	}
}

// A local server whose state file says it needs sign-in counts as such.
func TestMCPLocalNeedsSignIn(t *testing.T) {
	testenv.Home(t)
	s := upstream.Server{ID: "pg", Name: "pg", Command: []string{"pg-mcp"}, SecretEnv: []string{"PGPASSWORD"}}
	testenv.Write(t, filepath.Join(creds.Open().Dir, "state", "pg.json"), `{"version":1,"name":"pg","needs_login":true,"reason":"the key of the credentials is gone"}`)
	if got, text, _ := signInOf(s); got != tui.SignInNeeded || text != signIn(s) {
		t.Errorf("sign-in %d, %q", got, text)
	}
}
