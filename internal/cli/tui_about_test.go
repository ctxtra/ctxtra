package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/state"
	"github.com/ctxtra/ctxtra/internal/testenv"
	"github.com/ctxtra/ctxtra/internal/tui"
	"github.com/ctxtra/ctxtra/internal/update"
)

// About shows the release that the last check found, with the notes that
// it stored for that version, cleaned.
func TestAboutRelease(t *testing.T) {
	h := testenv.Home(t)
	testenv.Write(t, state.Path(), `{"ctxtra": {"latest": "v0.7.1", "checked": "2026-12-07T10:00:00Z"}}`)
	notes := state.ReleaseNotes{Version: "v0.7.1", Notes: "- \x1b[31mfaster\n- smaller", URL: "https://github.com/ctxtra/ctxtra/releases/tag/v0.7.1"}
	if err := state.WriteReleaseNotes(notes); err != nil {
		t.Fatal(err)
	}
	d := snapshot(t, h).About
	if d.Version.String() != "v0.7.0" || d.CanUpdate || d.Checks != tui.ChecksOn || !d.Checked.Equal(time.Date(2026, 12, 7, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("about %+v", d)
	}
	r := d.Release
	if r == nil {
		t.Fatal("no release")
	}
	// A test binary has no known install method, so no command.
	if got := strings.Join(r.Notes.Lines(), "|"); r.Version.String() != "v0.7.1" || got != `- \u001b[31mfaster|- smaller` || r.URL.String() != notes.URL || !r.Command.Empty() {
		t.Errorf("release %+v, notes %q", r, got)
	}

	// Notes of another version aren't shown.
	notes.Version = "v0.7.0"
	state.WriteReleaseNotes(notes)
	if r := snapshot(t, h).About.Release; r == nil || len(r.Notes.Lines()) != 0 || !r.URL.Empty() {
		t.Errorf("notes of another version: %+v", r)
	}

	testenv.Config(t, h, "schema: ctxtra/config/v1\ncheck-releases: false\n")
	if d := snapshot(t, h).About; d.Release != nil || d.Checks != tui.ChecksOff {
		t.Errorf("check-releases: false: %+v", d)
	}
	testenv.Config(t, h, "schema: ctxtra/config/v1\n")
	s, err := tuiBackend{version: "dev", dir: h}.Snapshot(t.Context())
	if err != nil || s.About.Release != nil || s.About.Checks != tui.ChecksDev {
		t.Errorf("dev build: %+v, %v", s.About, err)
	}
}

// The star request shows after 7 days and 20 hook runs, not within 30 days
// of "not now", and never after "don't ask again" or a star.
func TestStarDue(t *testing.T) {
	now := time.Date(2026, 12, 8, 12, 0, 0, 0, time.UTC)
	runs := func(n int) func() int { return func() int { return n } }
	week := 7 * 24 * time.Hour
	for _, tc := range []struct {
		name string
		r    state.StarRequest
		runs int
		want bool
	}{
		{"7 days, 20 runs", state.StarRequest{Since: now.Add(-week)}, 20, true},
		{"6 days", state.StarRequest{Since: now.Add(-week + time.Minute)}, 200, false},
		{"6 days exactly", state.StarRequest{Since: now.Add(-6 * 24 * time.Hour)}, 200, false},
		{"19 runs", state.StarRequest{Since: now.Add(-30 * week)}, 19, false},
		{"no first setup", state.StarRequest{}, 200, false},
		{"not now 29 days ago", state.StarRequest{Since: now.Add(-30 * week), Later: now.Add(-29 * 24 * time.Hour)}, 200, false},
		{"not now 30 days ago", state.StarRequest{Since: now.Add(-30 * week), Later: now.Add(-30 * 24 * time.Hour)}, 200, true},
		{"don't ask again", state.StarRequest{Since: now.Add(-30 * week), Later: now.Add(-60 * 24 * time.Hour), Never: true}, 200, false},
		{"starred", state.StarRequest{Since: now.Add(-30 * week), Starred: true}, 200, false},
	} {
		if got := starDue(tc.r, now, runs(tc.runs)); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

// logRuns writes n hook runs of agent to the log at path, and other
// writers' records.
func logRuns(t *testing.T, path, agent string, n, others int) {
	t.Helper()
	var b strings.Builder
	for i := range n {
		fmt.Fprintf(&b, `{"ts":"2026-12-0%dT10:00:00Z","harness":%q,"event":"SessionStart","dir":"/d%d"}`+"\n", 1+i%7, agent, i)
	}
	for range others {
		b.WriteString(`{"ts":"2026-12-01T10:00:00Z","harness":"claude-code","kind":"mcp"}` + "\n")
	}
	b.WriteString("not json\n")
	testenv.Write(t, path, b.String())
}

// ask is whether a new run of the app asks for a star.
func ask(t *testing.T, dir string) bool {
	t.Helper()
	s, err := tuiBackend{version: "v0.7.0", dir: dir, star: &starRun{}}.Snapshot(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return s.About.Star.Ask
}

func setStar(t *testing.T, change func(*state.StarRequest)) {
	t.Helper()
	if err := state.ChangeStarRequest(change); err != nil {
		t.Fatal(err)
	}
}

func TestStarRequest(t *testing.T) {
	month := 30 * 24 * time.Hour
	t.Run("first run", func(t *testing.T) {
		h := testenv.Home(t)
		first := time.Now().Add(-month).UTC().Round(time.Second)
		testenv.Write(t, state.SetupsPath(), `{"installed": {"claude-code": ["/h/.claude/settings.json"]}, "first": "`+first.Format(time.RFC3339)+`"}`)
		// Claude Code's and Pi's runs count alike, in both logs; other
		// writers' records don't.
		logRuns(t, paths.LogPath()+".1", "claude-code", 10, 5)
		logRuns(t, paths.LogPath(), "pi", 10, 5)
		b := tuiBackend{version: "v0.7.0", dir: h, star: &starRun{}}
		for range 2 {
			if s, _ := b.Snapshot(t.Context()); s.About.Star.Ask {
				t.Error("the first run asks for a star")
			}
		}
		if r, _ := state.LoadStarRequest(); !r.Since.Equal(first) {
			t.Errorf("since %v, want setup.json's first %v", r.Since, first)
		}
		if !ask(t, h) {
			t.Error("the second run doesn't ask")
		}
		logRuns(t, paths.LogPath(), "pi", 9, 50)
		if ask(t, h) {
			t.Error("asks after 19 hook runs")
		}
	})
	t.Run("setup from an earlier version", func(t *testing.T) {
		h := testenv.Home(t)
		testenv.Write(t, state.SetupsPath(), `{"installed": {"claude-code": ["/h/.claude/settings.json"]}}`)
		logRuns(t, paths.LogPath(), "claude-code", 200, 0)
		before := time.Now()
		for range 2 {
			if ask(t, h) {
				t.Error("asks before 7 days after the app first saw the setup")
			}
		}
		r, _ := state.LoadStarRequest()
		if r.Since.Before(before.Add(-time.Second)) || r.Since.After(time.Now()) {
			t.Fatalf("since %v, want now", r.Since)
		}
		setStar(t, func(r *state.StarRequest) { r.Since = time.Now().Add(-7 * 24 * time.Hour) })
		if !ask(t, h) {
			t.Error("doesn't ask 7 days after the app first saw the setup")
		}
	})
	t.Run("nothing set up", func(t *testing.T) {
		h := testenv.Home(t)
		testenv.Write(t, state.SetupsPath(), `{"installed": {"claude-code/mcp": ["/h/.claude.json"]}}`)
		ask(t, h)
		if _, err := os.Stat(state.StarRequestPath()); !os.IsNotExist(err) {
			t.Errorf("star-request.json without a setup: %v", err)
		}
	})
	t.Run("answers", func(t *testing.T) {
		h := testenv.Home(t)
		testenv.Write(t, state.SetupsPath(), `{"installed": {"claude-code": ["/h/.claude/settings.json"]}}`)
		logRuns(t, paths.LogPath(), "claude-code", 20, 0)
		setStar(t, func(r *state.StarRequest) { r.Since = time.Now().Add(-month) })
		b := tuiBackend{version: "v0.7.0", dir: h}
		if !ask(t, h) {
			t.Fatal("doesn't ask")
		}
		if err := b.StarLater(t.Context()); err != nil {
			t.Fatal(err)
		}
		if ask(t, h) {
			t.Error("asks right after not now")
		}
		setStar(t, func(r *state.StarRequest) { r.Later = time.Now().Add(-month) })
		if !ask(t, h) {
			t.Error("doesn't ask 30 days after not now")
		}
		if err := b.StarNever(t.Context()); err != nil {
			t.Fatal(err)
		}
		setStar(t, func(r *state.StarRequest) { r.Later = time.Now().Add(-2 * month) })
		// An older binary rewrites state.json and setup.json with its own
		// fields only.
		testenv.Write(t, state.Path(), `{"sources": {}}`)
		testenv.Write(t, state.SetupsPath(), `{"installed": {"claude-code": ["/h/.claude/settings.json"]}, "detected": []}`)
		if ask(t, h) {
			t.Error("asks after don't ask again")
		}
	})
	t.Run("broken file", func(t *testing.T) {
		h := testenv.Home(t)
		testenv.Write(t, state.SetupsPath(), `{"installed": {"claude-code": ["/h/.claude/settings.json"]}}`)
		testenv.Write(t, state.StarRequestPath(), `{"since":`)
		if ask(t, h) {
			t.Error("asks with a broken file")
		}
		if b, _ := os.ReadFile(state.StarRequestPath()); string(b) != `{"since":` {
			t.Errorf("the broken file was rewritten: %s", b)
		}
	})
}

// fakeGH puts a gh on PATH that records its arguments and answers as a gh
// in state does: "out" isn't signed in, "revoked" has a token that GitHub
// refuses, "no" hasn't starred ctxtra, "yes" has, "fails" can't reach
// GitHub. The token it prints must go nowhere.
func fakeGH(t *testing.T, h, state string) (calls func() []string) {
	t.Helper()
	bin := filepath.Join(h, "bin")
	log := filepath.Join(h, "gh.log")
	testenv.Write(t, filepath.Join(bin, "gh"), `#!/bin/sh
echo "$*" >> '`+log+`'
case "$*" in
"auth token --hostname github.com")
	[ '`+state+`' = out ] && { echo "not logged in" >&2; exit 1; }
	echo gho_SECRETTOKEN; exit 0;;
"api --hostname github.com user/starred/ctxtra/ctxtra")
	case '`+state+`' in
	yes) exit 0;;
	no) echo '{"message":"Not Found"}'; echo "gh: Not Found (HTTP 404)" >&2; exit 1;;
	revoked) echo "gh: Bad credentials (HTTP 401)" >&2; exit 1;;
	*) echo "gh: Server Error (HTTP 500)" >&2; exit 1;;
	esac;;
"api --hostname github.com --method PUT user/starred/ctxtra/ctxtra") exit 0;;
esac
exit 2
`)
	if err := os.Chmod(filepath.Join(bin, "gh"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	return func() []string {
		b, _ := os.ReadFile(log)
		return strings.Split(strings.TrimSpace(string(b)), "\n")
	}
}

// fakeBrowser sets BROWSER to a script that records the address it opens.
func fakeBrowser(t *testing.T, h string) (opened func() string) {
	t.Helper()
	log := filepath.Join(h, "browser.log")
	script := filepath.Join(h, "browser")
	testenv.Write(t, script, "#!/bin/sh\necho \"$1\" > '"+log+".tmp'; /bin/mv '"+log+".tmp' '"+log+"'\n")
	if err := os.Chmod(script, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BROWSER", script)
	return func() string {
		for start := time.Now(); time.Since(start) < 5*time.Second; time.Sleep(10 * time.Millisecond) {
			if b, err := os.ReadFile(log); err == nil {
				return strings.TrimSpace(string(b))
			}
		}
		return ""
	}
}

func TestStar(t *testing.T) {
	for _, tc := range []struct {
		gh      string
		want    tui.Starred
		calls   string
		browser bool
		starred bool
		err     string
	}{
		{gh: "out", want: tui.StarOpened, calls: "auth token --hostname github.com", browser: true},
		{gh: "revoked", want: tui.StarOpened, calls: "auth token --hostname github.com|api --hostname github.com user/starred/ctxtra/ctxtra", browser: true},
		{gh: "no", want: tui.StarDone, calls: "auth token --hostname github.com|api --hostname github.com user/starred/ctxtra/ctxtra|api --hostname github.com --method PUT user/starred/ctxtra/ctxtra", starred: true},
		{gh: "yes", want: tui.StarAlready, calls: "auth token --hostname github.com|api --hostname github.com user/starred/ctxtra/ctxtra", starred: true},
		{gh: "fails", calls: "auth token --hostname github.com|api --hostname github.com user/starred/ctxtra/ctxtra", err: "gh: Server Error (HTTP 500)"},
	} {
		t.Run(tc.gh, func(t *testing.T) {
			h := testenv.Home(t)
			testenv.Write(t, state.SetupsPath(), `{"installed": {"claude-code": ["/h/.claude/settings.json"]}}`)
			calls := fakeGH(t, h, tc.gh)
			opened := fakeBrowser(t, h)
			b := tuiBackend{version: "v0.7.0", dir: h, star: &starRun{}}
			// Nothing runs before the key.
			if _, err := b.Snapshot(t.Context()); err != nil {
				t.Fatal(err)
			}
			if c := calls(); len(c) != 1 || c[0] != "" {
				t.Fatalf("gh ran before the key: %q", c)
			}
			got, err := b.Star(t.Context())
			if tc.err != "" {
				if err == nil || err.Error() != tc.err {
					t.Errorf("error %v, want %s", err, tc.err)
				}
			} else if err != nil || got != tc.want {
				t.Errorf("Star = %v, %v, want %v", got, err, tc.want)
			}
			if err != nil && strings.Contains(err.Error(), "SECRET") {
				t.Errorf("the token is in the error: %v", err)
			}
			if c := strings.Join(calls(), "|"); c != tc.calls {
				t.Errorf("gh calls %q, want %q", c, tc.calls)
			}
			if tc.browser {
				if u := opened(); u != "https://github.com/ctxtra/ctxtra" {
					t.Errorf("browser opened %q", u)
				}
			}
			if r, _ := state.LoadStarRequest(); r.Starred != tc.starred {
				t.Errorf("starred %v, want %v", r.Starred, tc.starred)
			}
			if tc.starred && ask(t, h) {
				t.Error("asks after a star")
			}
		})
	}
	t.Run("no gh", func(t *testing.T) {
		h := testenv.Home(t)
		t.Setenv("PATH", t.TempDir())
		opened := fakeBrowser(t, h)
		if got, err := (tuiBackend{version: "v0.7.0", dir: h}).Star(t.Context()); got != tui.StarOpened || err != nil {
			t.Errorf("Star = %v, %v", got, err)
		}
		if u := opened(); u != "https://github.com/ctxtra/ctxtra" {
			t.Errorf("browser opened %q", u)
		}
	})
}

// Feedback opens a new issue whose body has only the version and the OS.
func TestFeedback(t *testing.T) {
	want := "https://github.com/ctxtra/ctxtra/issues/new?body=ctxtra%20v0.7.1%2C%20" + runtime.GOOS
	if got := feedbackURL("v0.7.1"); got != want {
		t.Errorf("feedback URL %q, want %q", got, want)
	}
	h := testenv.Home(t)
	opened := fakeBrowser(t, h)
	if err := (tuiBackend{version: "v0.7.1", dir: h}).Feedback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if u := opened(); u != want {
		t.Errorf("browser opened %q", u)
	}
}

// A setup.json with first keeps it when the app reads it; the file the
// star request is in holds only its own fields.
func TestStarRequestFile(t *testing.T) {
	testenv.Home(t)
	setStar(t, func(r *state.StarRequest) { r.Never = true })
	b, err := os.ReadFile(state.StarRequestPath())
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil || len(got) != 1 || got["never"] != true {
		t.Errorf("star-request.json %s", b)
	}
}

func TestCheckStar(t *testing.T) {
	for _, gh := range []string{"yes", "no", "out", "revoked", "fails"} {
		t.Run(gh, func(t *testing.T) {
			h := testenv.Home(t)
			calls := fakeGH(t, h, gh)
			b := tuiBackend{dir: h, star: &starRun{}}
			starred, err := b.CheckStar(t.Context())
			if starred != (gh == "yes") || (err != nil) != (gh == "fails") {
				t.Fatalf("CheckStar: %v, %v", starred, err)
			}
			if strings.Contains(strings.Join(calls(), "|"), "PUT") {
				t.Fatal("check added a star")
			}
			// The lookup writes nothing: RecordStar records what it found.
			r, err := state.LoadStarRequest()
			if err != nil || r.Starred {
				t.Fatalf("the lookup recorded %+v, %v", r, err)
			}
			if gh == "yes" {
				if err := b.RecordStar(t.Context()); err != nil {
					t.Fatal(err)
				}
				before := strings.Join(calls(), "|")
				if starred, err := b.CheckStar(t.Context()); !starred || err != nil {
					t.Fatal(starred, err)
				}
				if strings.Join(calls(), "|") != before {
					t.Fatal("checked a recorded star again")
				}
				if !(tuiBackend{}).starData(time.Now()).Starred {
					t.Fatal("recorded star lost without run state")
				}
			}
		})
	}
}

// SelfUpdate runs the installer for the latest release, only for a ctxtra
// from the curl installer, and says why it failed in the installer's last
// line.
func TestTUISelfUpdate(t *testing.T) {
	testenv.Home(t)
	oldMethod, oldLatest, oldRun := installMethod, latestVersion, runInstaller
	t.Cleanup(func() { installMethod, latestVersion, runInstaller = oldMethod, oldLatest, oldRun })
	method := update.CurlInstall
	installMethod = func() update.Method { return method }
	latest, lookup := "v0.8.0", error(nil)
	latestVersion = func(context.Context, string) (string, error) { return latest, lookup }
	var installed []string
	var fail error
	runInstaller = func(tag string, io IO) error {
		installed = append(installed, tag)
		if fail != nil {
			fmt.Fprintln(io.Out, "downloading ctxtra "+tag)
			fmt.Fprintln(io.Err, "checksum mismatch")
		}
		return fail
	}
	b := tuiBackend{version: "v0.7.0"}

	if got, err := b.SelfUpdate(t.Context()); err != nil || got.String() != "v0.8.0" || !slices.Equal(installed, []string{"v0.8.0"}) {
		t.Errorf("update: %q, %v, installed %q", got, err, installed)
	}
	if d := snapshot(t, testenv.Home(t)).About; !d.CanUpdate {
		t.Error("a curl install can't update from the app")
	}
	fail = errors.New("exit status 1")
	if _, err := b.SelfUpdate(t.Context()); err == nil || err.Error() != "the installer failed: checksum mismatch" {
		t.Errorf("failed install: %v", err)
	}
	fail, lookup = nil, errors.New("HTTP 503")
	if _, err := b.SelfUpdate(t.Context()); err == nil || !strings.Contains(err.Error(), "HTTP 503") {
		t.Errorf("failed lookup: %v", err)
	}
	lookup, latest = nil, "v0.7.0"
	if _, err := b.SelfUpdate(t.Context()); err == nil {
		t.Error("an update to the running release")
	}
	installed, method, latest = nil, update.Homebrew, "v0.8.0"
	if _, err := b.SelfUpdate(t.Context()); err == nil || len(installed) != 0 {
		t.Errorf("Homebrew: %v, installed %q", err, installed)
	}
}
