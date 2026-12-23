package testenv

import (
	"os"
	"path/filepath"
	"testing"
)

// QuickProcesses replaces only Apple's git: a git that a test put in PATH
// stays first, no git stays no git, and a GORACE that is set stays.
func TestQuickProcesses(t *testing.T) {
	quick := func(path, race string) (string, string) {
		env := map[string]string{"PATH": path, "GORACE": race}
		QuickProcesses(func(k string) string { return env[k] }, func(k, v string) { env[k] = v })
		return env["PATH"], env["GORACE"]
	}
	fake := t.TempDir()
	if err := os.WriteFile(filepath.Join(fake, "git"), []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{fake + string(os.PathListSeparator) + filepath.Dir(appleGit), t.TempDir(), ""} {
		if got, race := quick(path, "halt_on_error=1"); got != path || race != "halt_on_error=1" {
			t.Errorf("%q: PATH %q, GORACE %q", path, got, race)
		}
	}
	path, race := quick(os.Getenv("PATH"), "")
	if race == "" {
		t.Error("no GORACE")
	}
	if again, _ := quick(path, ""); again != path {
		t.Errorf("a second call changes PATH %q to %q", path, again)
	}
}
