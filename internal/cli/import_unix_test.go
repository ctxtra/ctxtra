//go:build unix

package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ctxtra/ctxtra/internal/agent"
	"github.com/ctxtra/ctxtra/internal/agent/claude"
	"github.com/ctxtra/ctxtra/internal/setup"
	"github.com/ctxtra/ctxtra/internal/testenv"
)

func TestImportAgentFindsRunningCtxtra(t *testing.T) {
	dir := t.TempDir()
	current := filepath.Join(dir, "ctxtra")
	if err := os.WriteFile(current, []byte("#!/bin/sh\necho current\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	otherDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(otherDir, "ctxtra"), []byte("#!/bin/sh\necho other\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, path := range map[string]string{"missing": t.TempDir(), "shadowed": otherDir, "current": dir} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("PATH", path)
			cmd := exec.Command("/bin/sh", "-c", "ctxtra version")
			cmd.Env = importAgentEnv(current)
			if out, err := cmd.CombinedOutput(); err != nil || string(out) != "current\n" {
				t.Fatalf("import agent picked the wrong ctxtra: %q, %v", out, err)
			}
		})
	}
	t.Run("symlink", func(t *testing.T) {
		link := filepath.Join(t.TempDir(), "ctxtra")
		if err := os.Symlink(current, link); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", otherDir)
		cmd := exec.Command("/bin/sh", "-c", "command -v ctxtra")
		cmd.Env = importAgentEnv(link)
		out, err := cmd.CombinedOutput()
		if real, resolveErr := filepath.EvalSymlinks(current); err != nil || resolveErr != nil || strings.TrimSpace(string(out)) != real {
			t.Fatalf("want ctxtra from the binary directory: %q, %v, %v", out, err, resolveErr)
		}
	})
}

// A FIFO among the rules doesn't block the search for an agent's own
// instruction files: it is listed as a file that can't be read, and import
// doesn't start.
func TestNativeFilesFIFO(t *testing.T) {
	h := testenv.Home(t)
	testenv.Write(t, filepath.Join(h, ".claude", "CLAUDE.md"), "rules\n")
	testenv.Write(t, filepath.Join(h, ".claude", "rules", "go.md"), " \n")
	if err := syscall.Mkfifo(filepath.Join(h, ".claude", "rules", "stuck.md"), 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan []agent.NativeFile)
	go func() { done <- claude.Agent{}.NativeFiles() }()
	select {
	case files := <-done:
		if len(files) != 2 || files[0].Err != nil || files[1].Err == nil || filepath.Base(files[1].Path) != "stuck.md" {
			t.Errorf("files %+v", files)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("blocked on the FIFO")
	}
	binary = func() (string, []string, error) { return "/opt/homebrew/bin/ctxtra", nil, nil }
	t.Cleanup(func() { binary = setup.Binary })
	if code, _, e := run("setup", "--agent", "claude-code"); code != 0 {
		t.Fatalf("setup: %s", e)
	}
	code, out, e := run("import", "native")
	if code != 1 || !strings.Contains(out, "stuck.md (Claude Code; can't read it: ") ||
		!strings.Contains(e, "can't read some of the files above: fix or move them, then run ctxtra import native") {
		t.Errorf("import: %d %q %q", code, out, e)
	}
	if _, err := os.Stat(filepath.Join(h, ".local/state/ctxtra", "backups")); err == nil {
		t.Error("backed up with a file that can't be read")
	}
}

// A symlinked folder of rules that can't be read is listed as a file that
// can't be read; a broken symlink is left out, as Claude leaves it out.
func TestNativeFilesLockedLink(t *testing.T) {
	h := testenv.Home(t)
	testenv.Write(t, filepath.Join(h, "dotfiles", "locked", "rules", "team.md"), "team\n")
	testenv.Write(t, filepath.Join(h, ".claude", "rules", "go.md"), "go\n")
	rules := filepath.Join(h, ".claude", "rules")
	if os.Symlink(filepath.Join(h, "dotfiles", "locked", "rules"), filepath.Join(rules, "shared")) != nil ||
		os.Symlink(filepath.Join(h, "gone"), filepath.Join(rules, "gone.md")) != nil {
		t.Fatal("symlink")
	}
	locked := filepath.Join(h, "dotfiles", "locked")
	if err := os.Chmod(locked, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(locked, 0o755) })
	if _, err := os.Stat(filepath.Join(rules, "shared")); err == nil {
		t.Skip("the locked folder can be read (root?)")
	}
	files := claude.Agent{}.NativeFiles()
	if len(files) != 2 || files[0].Err != nil || filepath.Base(files[0].Path) != "go.md" ||
		files[1].Err == nil || filepath.Base(files[1].Path) != "shared" {
		t.Errorf("files %+v", files)
	}
}
