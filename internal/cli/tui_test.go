package cli

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ctxtra/ctxtra/internal/state"
	"github.com/ctxtra/ctxtra/internal/testenv"
	"github.com/ctxtra/ctxtra/internal/tui"
	"github.com/ctxtra/ctxtra/internal/update"
)

func TestTUIWanted(t *testing.T) {
	for _, tc := range []struct {
		name      string
		args      []string
		noInput   bool
		terminals bool
		term      string
		want      bool
	}{
		{"terminal", nil, false, true, "xterm-256color", true},
		{"no TERM", nil, false, true, "", true},
		{"not a terminal", nil, false, false, "xterm-256color", false},
		{"--no-input", nil, true, true, "xterm-256color", false},
		{"dumb terminal", nil, false, true, "dumb", false},
		{"an argument", []string{"doctor"}, false, true, "xterm-256color", false},
		{"--", []string{"--"}, false, true, "xterm-256color", false},
		{"a flag", []string{"--no-input=false"}, false, true, "xterm-256color", false},
	} {
		if got := tuiWanted(tc.args, tc.noInput, tc.terminals, tc.term); got != tc.want {
			t.Errorf("%s: tuiWanted = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// NoAgentSetUp is set only while setup set up no agent, with a config or
// without.
func TestNoAgentSetUp(t *testing.T) {
	for _, tc := range []struct {
		name, config, setups string
		want                 bool
	}{
		{name: "nothing", want: true},
		{name: "only an MCP entry", setups: `{"installed": {"claude-code/mcp": ["/h/.claude.json"]}, "detected": ["claude-code"]}`, want: true},
		{name: "an empty entry", setups: `{"installed": {"claude-code": []}}`, want: true},
		{name: "broken setup.json", setups: `{"installed":`, want: true},
		{name: "an agent set up", setups: `{"installed": {"claude-code": ["/h/.claude/settings.json"]}}`},
		{name: "a config", config: "schema: ctxtra/config/v1\n", want: true},
		{name: "a config and an agent", config: "schema: ctxtra/config/v1\n", setups: `{"installed": {"codex": ["/h/.codex/hooks.json"]}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := testenv.Home(t)
			if tc.config != "" {
				testenv.Config(t, h, tc.config)
			}
			if tc.setups != "" {
				testenv.Write(t, state.SetupsPath(), tc.setups)
			}
			s := snapshot(t, h)
			if s.NoAgentSetUp != tc.want {
				t.Errorf("NoAgentSetUp = %v, want %v", s.NoAgentSetUp, tc.want)
			}
		})
	}
}

func snapshot(t *testing.T, dir string) *tui.Snapshot {
	t.Helper()
	s, err := tuiBackend{version: "v0.7.0", dir: dir}.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// The default agent is the agent of the latest hook run in the folder,
// else the first agent that setup set up.
func TestDefaultAgent(t *testing.T) {
	h := testenv.Home(t)
	dir := filepath.Join(h, "dev", "api")
	if got := snapshot(t, dir).Agent.String(); got != "" {
		t.Errorf("no runs and no setup: agent %q", got)
	}
	testenv.Write(t, state.SetupsPath(), `{"installed": {"pi": ["`+h+`/.pi/agent/extensions/ctxtra.ts"], "codex": ["`+h+`/.codex/hooks.json"]}}`)
	if got := snapshot(t, dir).Agent.String(); got != "codex" {
		t.Errorf("no runs: agent %q, want codex, the first set-up agent", got)
	}
	runs := `{"ts":"2026-12-07T10:00:00Z","harness":"pi","event":"SessionStart","dir":"` + dir + `"}
{"ts":"2026-12-07T09:00:00Z","harness":"claude-code","event":"SessionStart","dir":"` + dir + `"}
{"ts":"2026-12-07T11:00:00Z","harness":"opencode","event":"SessionStart","dir":"` + h + `/dev/web"}
{"ts":"2026-12-07T12:00:00Z","harness":"nobody","event":"SessionStart","dir":"` + dir + `"}
not json
`
	testenv.Write(t, filepath.Join(h, ".local/state/ctxtra/log.jsonl.1"), runs)
	testenv.Write(t, filepath.Join(h, ".local/state/ctxtra/log.jsonl"),
		`{"ts":"2026-12-07T09:30:00Z","harness":"claude-code","event":"UserPromptSubmit","dir":"`+dir+`"}`+"\n")
	if got := snapshot(t, dir).Agent.String(); got != "pi" {
		t.Errorf("agent %q, want pi, the latest run in the folder", got)
	}
	// Runs end out of order: the one that started last counts, whatever
	// its line.
	testenv.Write(t, filepath.Join(h, ".local/state/ctxtra/log.jsonl"),
		`{"ts":"2026-12-07T13:00:02Z","harness":"pi","event":"SessionStart","dir":"`+dir+`"}
{"ts":"2026-12-07T13:00:01Z","harness":"codex","event":"SessionStart","dir":"`+dir+`"}
{"ts":"2026-12-07T13:00:00Z","harness":"pi","event":"SessionStart","dir":"`+dir+`"}
`)
	if got := snapshot(t, dir).Agent.String(); got != "pi" {
		t.Errorf("runs out of order: agent %q, want pi", got)
	}
	// The hook logs the folder without symlinks.
	link := filepath.Join(h, "link")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(h, "dev"), link); err != nil {
		t.Fatal(err)
	}
	if got := snapshot(t, filepath.Join(link, "api")).Agent.String(); got != "pi" {
		t.Errorf("through a symlink: agent %q, want pi", got)
	}
}

// The header: the folder with ~, its repository, the active profiles, the
// version and a newer release that the last check found.
func TestTUIHeader(t *testing.T) {
	h := testenv.Home(t)
	dir := testenv.Repo(t, filepath.Join(h, "dev", "api"), "git@github.com:Acme/API.git")
	t.Setenv("CTXTRA_PROFILES", "iam, oncall")
	testenv.Write(t, state.Path(), `{"ctxtra": {"latest": "v0.7.1"}}`)
	got := snapshot(t, dir).Header
	want := []string{"~/dev/api", "github.com/acme/api", "iam,oncall", "v0.7.0", "v0.7.1"}
	var names []string
	for _, p := range got.Profiles {
		names = append(names, p.String())
	}
	if g := []string{got.Folder.String(), got.Repo.String(), strings.Join(names, ","), got.Version.String(), got.Release.String()}; !slices.Equal(g, want) {
		t.Errorf("header %q, want %q", g, want)
	}

	testenv.Config(t, h, "schema: ctxtra/config/v1\ncheck-releases: false\n")
	if r := snapshot(t, dir).Header.Release; !r.Empty() {
		t.Errorf("release %q with check-releases: false", r)
	}
	if r := snapshot(t, h).Header.Repo; !r.Empty() {
		t.Errorf("repository %q outside git", r)
	}
}

// Text from the folder's name and its remote reaches the terminal as
// escapes: an ANSI and an OSC sequence and a line break.
func TestTUIOutsideText(t *testing.T) {
	h := testenv.Home(t)
	evil := "x\x1b[31mred\x1b]8;;https:x.example\x07\nz"
	dir := filepath.Join(h, evil)
	testenv.Repo(t, dir, "https://example.com/"+evil)
	out := runApp(t, dir, "q")
	for _, want := range []string{`~/x\u001b[31mred\u001b]8;;https:x.example\u0007\u000az`, `example.com/x\u001b[31mred\u001b]8;;https:x.example\u0007\u000az`} {
		if !strings.Contains(out, want) {
			t.Errorf("the app doesn't show %q:\n%q", want, out)
		}
	}
	for _, raw := range []string{"\x1b[31mred", "\x1b]8;;https", "\nz"} {
		if strings.Contains(out, raw) {
			t.Errorf("the app writes %q from outside text", raw)
		}
	}
}

// runApp runs the app in dir on a pipe instead of a terminal, presses down
// through the whole menu and then keys, and returns what it wrote.
func runApp(t *testing.T, dir, keys string) string {
	t.Helper()
	// About's star check runs gh in the background; a real gh would write
	// its state into the test's home after the test.
	bin := t.TempDir()
	testenv.Write(t, filepath.Join(bin, "gh"), "#!/bin/sh\nexit 1\n")
	if err := os.Chmod(filepath.Join(bin, "gh"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	in, typed := io.Pipe()
	out := &syncBuffer{}
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- tui.Run(ctx, tuiBackend{version: "v0.7.0", dir: dir, star: &starRun{}}, tui.Options{In: in, Out: out, NoColor: true, Width: 200, Height: 34})
	}()
	// Sources is drawn, or Get started while no agent is set up.
	for s := out.String(); !strings.Contains(s, "checks run in the background") && !strings.Contains(s, "No sources in the config.") && !strings.Contains(s, "ctxtra's skills"); s = out.String() {
		if ctx.Err() != nil {
			t.Fatalf("the app didn't start:\n%q", out.String())
		}
		time.Sleep(20 * time.Millisecond)
	}
	if strings.Contains(out.String(), "ctxtra's skills") {
		// Get started has the keyboard: tab gives it to the menu.
		io.WriteString(typed, "\t")
	}
	io.WriteString(typed, strings.Repeat("\x1b[B", 12)+keys)
	if err := <-done; err != nil {
		t.Fatalf("app: %v", err)
	}
	return out.String()
}

type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// Opening the app and visiting screens without signed-in gh uses no network:
// git may only read local repositories, gh API calls and proxy connections are
// recorded, and so are the process's own HTTP requests. A source has an
// update check due, and a newer release was found earlier.
func TestTUINoNetwork(t *testing.T) {
	h := testenv.Home(t)
	log := filepath.Join(h, "network.log")
	record := func(what string) {
		f, err := os.OpenFile(log, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err == nil {
			f.WriteString(what + "\n")
			f.Close()
		}
	}

	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(h, "bin")
	testenv.Write(t, filepath.Join(bin, "git"), `#!/bin/sh
for a in "$@"; do
	case "$a" in fetch|ls-remote|clone|push|pull) echo "git $*" >> '`+log+`'; exit 1;; esac
done
exec '`+git+`' "$@"
`)
	testenv.Write(t, filepath.Join(bin, "gh"), "#!/bin/sh\n[ \"$*\" = \"auth token --hostname github.com\" ] && exit 1\necho \"gh $*\" >> '"+log+"'\nexit 1\n")
	for _, f := range []string{"git", "gh"} {
		if err := os.Chmod(filepath.Join(bin, f), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	proxy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { proxy.Close() })
	go func() {
		for {
			c, err := proxy.Accept()
			if err != nil {
				return
			}
			record("proxy connection")
			c.Close()
		}
	}()
	for _, k := range []string{"HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "https_proxy", "http_proxy", "all_proxy"} {
		t.Setenv(k, "http://"+proxy.Addr().String())
	}
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")
	old := http.DefaultTransport
	t.Cleanup(func() { http.DefaultTransport = old })
	http.DefaultTransport = roundTrip(func(r *http.Request) (*http.Response, error) {
		record("request " + r.URL.String())
		return nil, errors.New("no network in this test")
	})

	dir := testenv.Repo(t, filepath.Join(h, "dev", "api"), "https://github.com/acme/api.git")
	testenv.Config(t, h, `schema: ctxtra/config/v1
sources:
  team-ctx: {repo: https://github.com/acme/team-ctx.git, branch: main}
mcp-servers:
  linear: {url: 'https://mcp.linear.example/mcp'}
bindings:
  - name: team
    location: {repos: [github.com/acme/api]}
    instructions: ['team-ctx:AGENTS.md']
    mcp-servers: [linear]
`)
	testenv.Write(t, state.Path(), `{"ctxtra": {"latest": "v0.7.1", "check": {"at": "2026-01-01T00:00:00Z"}}}`)
	testenv.Write(t, state.SetupsPath(), `{"installed": {"claude-code": ["`+h+`/.claude/settings.json"]}}`)
	testenv.Write(t, filepath.Join(h, ".local/state/ctxtra/log.jsonl"),
		`{"ts":"2026-12-07T10:00:00Z","harness":"claude-code","event":"SessionStart","dir":"`+dir+`"}`+"\n")

	files := []string{state.SetupsPath(), filepath.Join(h, ".config/ctxtra/config.yaml")}
	before := readAll(t, files)
	s := snapshot(t, dir)
	if s.Header.Repo.String() != "github.com/acme/api" || s.Header.Release.String() != "v0.7.1" || s.Agent.String() != "claude-code" {
		t.Errorf("snapshot header %+v, agent %q", s.Header, s.Agent)
	}
	if src := s.Sources.Sources; len(src) != 1 || src[0].State != tui.SourceToReview {
		t.Errorf("Sources %+v, want team-ctx to review", src)
	}
	runApp(t, dir, "q")
	// Context's pickers read another session.
	if _, err := (tuiBackend{version: "v0.7.0", dir: dir}).Context(t.Context(), "codex", nil); err != nil {
		t.Error(err)
	}
	time.Sleep(100 * time.Millisecond) // a connection the proxy is still accepting
	if b, err := os.ReadFile(log); err == nil {
		t.Errorf("the app used the network:\n%s", b)
	}
	if after := readAll(t, files); !slices.Equal(before, after) {
		t.Errorf("the app changed its setup records or config:\nbefore %q\nafter  %q", before, after)
	}
	// The app starts the due checks in another process, as a session does:
	// it records their attempts, and no results. A check in the app's own
	// process would record a result even when it fails, as it does in a
	// test binary before any request.
	st := state.Load()
	if r := st.Ctxtra; r.Attempt.IsZero() || !r.Checked.IsZero() || r.Error != "" || r.Latest != "v0.7.1" {
		t.Errorf("release check state %+v, want an attempt and no result", r)
	}
	for k, e := range st.Sources {
		if e.Attempt.IsZero() || !e.Checked.IsZero() || e.Error != "" || e.Head != "" {
			t.Errorf("source check state %s: %+v, want an attempt and no result", k, e)
		}
	}
	if len(st.Sources) != 1 {
		t.Errorf("source check states %+v, want team-ctx's", st.Sources)
	}
	if _, err := os.Stat(filepath.Join(h, ".cache/ctxtra")); err == nil {
		t.Error("the app wrote to the cache")
	}
}

func readAll(t *testing.T, files []string) []string {
	t.Helper()
	out := make([]string, len(files))
	for i, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		out[i] = string(b)
	}
	return out
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTUISnapshotCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := (tuiBackend{}).Snapshot(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled snapshot: %v", err)
	}
}

func TestTUICheckUpdates(t *testing.T) {
	h := testenv.Home(t)
	t.Setenv(update.EnvOff, "")
	testenv.Config(t, h, "schema: ctxtra/config/v1\n")
	old := updatePoll
	updatePoll = 10 * time.Millisecond
	t.Cleanup(func() { updatePoll = old })
	b := tuiBackend{version: "v0.7.0", dir: h}
	wait := func(seen tui.UpdatesSeen, change func(), d time.Duration) (tui.UpdatesSeen, bool) {
		t.Helper()
		if change != nil {
			go func() {
				time.Sleep(100 * time.Millisecond)
				change()
			}()
		}
		ctx, cancel := context.WithTimeout(t.Context(), d)
		defer cancel()
		return b.CheckUpdates(ctx, seen)
	}
	record := func(c func(s *state.State)) func() {
		return func() {
			if err := state.ChangeWithin(time.Second, c); err != nil {
				t.Error(err)
			}
		}
	}

	// After quitting, the app starts no check.
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, ok := b.CheckUpdates(ctx, checkResults()); ok || !state.Load().Ctxtra.Attempt.IsZero() {
		t.Errorf("after quitting: %v, %+v", ok, state.Load().Ctxtra)
	}

	// A result that a check recorded after the snapshot, before the wait
	// started, is new.
	snap, err := b.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	record(func(s *state.State) { s.Ctxtra.Checked, s.Ctxtra.Latest = time.Now(), "v0.7.1" })()
	seen, ok := wait(snap.UpdatesSeen, nil, 5*time.Second)
	if !ok {
		t.Fatal("a result before the wait isn't new")
	}
	if state.Load().Ctxtra.Attempt.IsZero() {
		t.Error("the app started no check")
	}

	// A new attempt is no result.
	if again, ok := wait(seen, record(func(s *state.State) { s.Ctxtra.Attempt = time.Now() }), 500*time.Millisecond); ok || again != seen {
		t.Errorf("only a new attempt: %v", ok)
	}

	// The release notes, which a check records after the state, are new too.
	notes := func() { testenv.Write(t, state.ReleaseNotesPath(), `{"version": "v0.7.1"}`) }
	if _, ok := wait(seen, notes, 5*time.Second); !ok {
		t.Error("release notes recorded later aren't new")
	}
}
