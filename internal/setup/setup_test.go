package setup

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ctxtra/ctxtra/internal/fsutil"
	"github.com/ctxtra/ctxtra/internal/state"
	"github.com/ctxtra/ctxtra/internal/testenv"
)

func TestRun(t *testing.T) {
	h := testenv.Home(t)
	o := Options{Agents: []string{"vim"}}
	o.Binary, o.DryRun = "/bin/ctxtra", true
	if _, err := Run(o); err == nil {
		t.Error("unknown agent accepted")
	}
	o.Agents, o.Binary = []string{"claude-code"}, "ctxtra"
	if _, err := Run(o); err == nil {
		t.Error("relative binary path accepted")
	}
	// Without --agent: only the agents found on this machine.
	if err := os.MkdirAll(filepath.Join(h, ".cursor"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	o.Agents, o.Binary = nil, "/bin/ctxtra"
	r, err := Run(o)
	if err != nil || len(r.Errors) > 0 || len(r.Agents) != 1 || r.Agents[0].Name() != "cursor" || len(r.Agents[0].Changes) != 2 || len(r.Changes) != 2 {
		t.Fatalf("report %+v, err %v", r, err)
	}
	if _, err := os.Stat(filepath.Join(h, ".cursor", "hooks.json")); !os.IsNotExist(err) {
		t.Error("dry run wrote files")
	}
	if _, err := os.Stat(filepath.Join(h, ".local/state/ctxtra")); !os.IsNotExist(err) {
		t.Error("dry run wrote setup.json or its lock")
	}
}

// A setup waits for another one: the lock covers its config changes and
// setup.json.
func TestRunLocks(t *testing.T) {
	h := testenv.Home(t)
	t.Setenv("PATH", t.TempDir())
	unlock, err := fsutil.Lock(state.SetupsLock())
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error)
	go func() {
		o := Options{Agents: []string{"claude-code"}}
		o.Binary = "/bin/ctxtra"
		_, err := Run(o)
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("setup ran while another held the lock: %v", err)
	case <-time.After(200 * time.Millisecond):
	}
	if _, err := os.Stat(filepath.Join(h, ".claude", "settings.json")); !os.IsNotExist(err) {
		t.Errorf("config changed under another's lock: %v", err)
	}
	unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if s, ok, err := state.LoadSetups(); !ok || err != nil || !s.Known("claude-code", filepath.Join(h, ".claude", "settings.json")) {
		t.Errorf("setup.json %+v, %v, %v", s, ok, err)
	}
}

// A binary from the curl installer is run through its link in
// ~/.local/bin, also before PATH has that folder.
func TestBinaryForInstallerLink(t *testing.T) {
	h := testenv.Home(t)
	installed := filepath.Join(h, ".local", "lib", "ctxtra", "ctxtra")
	testenv.Write(t, installed, "")
	if err := os.Chmod(installed, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(h, ".local", "bin", "ctxtra")
	if err := os.MkdirAll(filepath.Dir(link), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(installed, link); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "ctxtra")
	testenv.Write(t, other, "")
	if err := os.Chmod(other, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, exe, path, warning string
	}{
		{"not in PATH", installed, t.TempDir(), ""},
		{"by its link", link, t.TempDir(), ""},
		{"in PATH", installed, filepath.Dir(link), ""},
		{"another in PATH", installed, filepath.Dir(other), "the hooks will run " + link + ", but ctxtra in PATH is " + other},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PATH", tc.path)
			bin, warnings, err := binaryFor(tc.exe)
			if err != nil || bin != link {
				t.Fatalf("binary = %q, %v, want %s", bin, err, link)
			}
			if got := strings.Join(warnings, "\n"); got != tc.warning {
				t.Errorf("warnings = %q, want %q", got, tc.warning)
			}
		})
	}
	// A binary elsewhere keeps its own path and the warning.
	t.Setenv("PATH", t.TempDir())
	bin, warnings, err := binaryFor(other)
	if err != nil || bin != other || len(warnings) != 1 {
		t.Errorf("other binary: %q, %q, %v", bin, warnings, err)
	}
}

// Setup records when it first set up an agent, and keeps that time. A setup
// from an earlier version, without it, gets the time of the next setup.
func TestRunRecordsFirst(t *testing.T) {
	testenv.Home(t)
	t.Setenv("PATH", t.TempDir())
	o := Options{Agents: []string{"claude-code"}}
	o.Binary = "/bin/ctxtra"
	o.Remove = true
	if _, err := Run(o); err != nil {
		t.Fatal(err)
	}
	if s, _, _ := state.LoadSetups(); !s.First.IsZero() {
		t.Errorf("a removal recorded a first setup: %v", s.First)
	}
	testenv.Write(t, state.SetupsPath(), `{"installed": {}, "detected": []}`)
	o.Remove = false
	before := time.Now()
	if _, err := Run(o); err != nil {
		t.Fatal(err)
	}
	s, _, _ := state.LoadSetups()
	if s.First.Before(before.Add(-time.Second)) || s.First.After(time.Now()) {
		t.Fatalf("first setup %v", s.First)
	}
	first := s.First
	if _, err := Run(o); err != nil {
		t.Fatal(err)
	}
	if s, _, _ := state.LoadSetups(); !s.First.Equal(first) {
		t.Errorf("a later setup changed the first setup from %v to %v", first, s.First)
	}
}
