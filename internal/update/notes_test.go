package update

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/ctxtra/ctxtra/internal/state"
	"github.com/ctxtra/ctxtra/internal/testenv"
)

// answer is GitHub's answer about a release.
func answer(tag, body string) string {
	b, _ := json.Marshal(map[string]string{"tag_name": tag, "body": body, "html_url": "https://github.com/ctxtra/ctxtra/releases/tag/" + tag})
	return string(b)
}

// The release check stores the notes and the page of the release it
// found, next to state.json, which keeps only the version.
func TestReleaseNotesStored(t *testing.T) {
	testenv.Home(t)
	cfg := Config{Releases: true}
	release(t, 200, answer("v0.3.0", "## Changes\n- \x1b[31mfaster\n"))
	if _, err := Run(context.Background(), cfg, "v0.2.3", nil); err != nil {
		t.Fatal(err)
	}
	if got := state.Load().Ctxtra.Latest; got != "v0.3.0" {
		t.Errorf("latest %q", got)
	}
	want := state.ReleaseNotes{Version: "v0.3.0", Notes: "## Changes\n- \x1b[31mfaster\n", URL: "https://github.com/ctxtra/ctxtra/releases/tag/v0.3.0"}
	if got := state.LoadReleaseNotes(); got != want {
		t.Errorf("notes %+v, want %+v", got, want)
	}
	b, err := os.ReadFile(state.Path())
	if err != nil || strings.Contains(string(b), "faster") {
		t.Errorf("state.json has the notes: %s, %v", b, err)
	}

	// A failed check keeps the notes of the release it found before.
	release(t, 500, "")
	Run(context.Background(), cfg, "v0.2.3", nil)
	if got := state.LoadReleaseNotes(); got != want {
		t.Errorf("after a failed check: %+v", got)
	}
	if n := ReleaseNotice(cfg, state.Load(), "v0.2.3"); n != "ctxtra update v0.3.0 is available - "+Releases {
		t.Errorf("notice %q", n)
	}
}

// Notes are kept up to 16 KiB, cut at the start of a character.
func TestReleaseNotesCut(t *testing.T) {
	testenv.Home(t)
	// 3-byte characters, so that 16 KiB falls inside one.
	body := strings.Repeat("€", 40<<10/3)
	release(t, 200, answer("v0.3.0", body))
	if _, err := Run(context.Background(), Config{Releases: true}, "v0.2.3", nil); err != nil {
		t.Fatal(err)
	}
	got := state.LoadReleaseNotes().Notes
	if len(got) > 16<<10 || len(got) < 16<<10-2 || !utf8.ValidString(got) || !strings.HasPrefix(body, got) {
		t.Errorf("notes of %d bytes, valid %v", len(got), utf8.ValidString(got))
	}
}

// When the notes can't be written, the version is still recorded.
func TestReleaseNotesWriteFails(t *testing.T) {
	testenv.Home(t)
	if err := os.MkdirAll(filepath.Join(state.ReleaseNotesPath(), "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	release(t, 200, answer("v0.3.0", "notes"))
	if _, err := Run(context.Background(), Config{Releases: true}, "v0.2.3", nil); err != nil {
		t.Fatal(err)
	}
	if r := state.Load().Ctxtra; r.Latest != "v0.3.0" || r.Error != "" {
		t.Errorf("release state %+v", r)
	}
}

// The ctxtra-rc formula stores the notes of the version it offers: the
// newest release candidate, or a newer release.
func TestReleaseNotesCandidates(t *testing.T) {
	h := testenv.Home(t)
	rc := filepath.Join(h, "Cellar", "ctxtra-rc", "0.3.0-rc.1", "bin", "ctxtra")
	testenv.Write(t, rc, "")
	old := executable
	executable = func() string { return rc }
	t.Cleanup(func() { executable = old })
	var list string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, list) }))
	t.Cleanup(srv.Close)
	oldURL := releasesURL
	releasesURL = srv.URL
	t.Cleanup(func() { releasesURL = oldURL })

	for _, c := range []struct{ latest, list, want string }{
		{"v0.2.3", "[" + answer("v0.3.0-rc.2", "rc 2") + "," + answer("v0.3.0-rc.1", "rc 1") + "," + answer("v0.2.3", "stable") + "]", "v0.3.0-rc.2 rc 2"},
		{"v0.3.0", "[" + answer("v0.3.0", "final") + "," + answer("v0.3.0-rc.2", "rc 2") + "]", "v0.3.0 final"},
	} {
		release(t, 200, answer(c.latest, map[string]string{"v0.2.3": "stable", "v0.3.0": "final"}[c.latest]))
		list = c.list
		if _, err := Run(context.Background(), Config{Releases: true}, "v0.3.0-rc.1", nil); err != nil {
			t.Fatal(err)
		}
		n := state.LoadReleaseNotes()
		if got := n.Version + " " + n.Notes; got != c.want || state.Load().Ctxtra.Latest != n.Version || !strings.HasSuffix(n.URL, n.Version) {
			t.Errorf("latest %s: notes %+v, want %q", c.latest, n, c.want)
		}
	}
}

func TestInstalled(t *testing.T) {
	h := testenv.Home(t)
	brew := filepath.Join(h, "brew", "Cellar", "ctxtra", "0.2.3", "bin", "ctxtra")
	testenv.Write(t, brew, "")
	link := filepath.Join(h, "brew", "bin", "ctxtra")
	os.MkdirAll(filepath.Dir(link), 0o755)
	if err := os.Symlink(brew, link); err != nil {
		t.Fatal(err)
	}
	rc := filepath.Join(h, "brew", "Cellar", "ctxtra-rc", "0.3.0-rc.1", "bin", "ctxtra")
	testenv.Write(t, rc, "")
	gobin := filepath.Join(h, "gobin", "ctxtra")
	testenv.Write(t, gobin, "")
	other := filepath.Join(h, "opt", "ctxtra")
	testenv.Write(t, other, "")
	t.Setenv("GOBIN", filepath.Dir(gobin))
	old := executable
	t.Cleanup(func() { executable = old })
	for _, c := range []struct {
		exe, path string
		want      Method
	}{{link, brew, Homebrew}, {rc, rc, HomebrewRC}, {gobin, gobin, GoInstall}, {other, other, Other}} {
		executable = func() string { return c.exe }
		m, path := Installed()
		want, _ := filepath.EvalSymlinks(c.path)
		if m != c.want || path != want {
			t.Errorf("%s: %v %s, want %v %s", c.exe, m, path, c.want, want)
		}
	}
}

// When state.json can't be written, the notes of the version it still
// records stay.
func TestReleaseNotesStateWriteFails(t *testing.T) {
	testenv.Home(t)
	old := state.ReleaseNotes{Version: "v0.3.0", Notes: "old"}
	if err := state.WriteReleaseNotes(old); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(state.Path(), "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	release(t, 200, answer("v0.4.0", "new"))
	if _, err := Run(context.Background(), Config{Releases: true}, "v0.2.3", nil); err == nil {
		t.Fatal("no error writing state.json")
	}
	if got := state.LoadReleaseNotes(); got != old {
		t.Errorf("notes %+v, want %+v", got, old)
	}
}
