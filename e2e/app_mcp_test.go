package e2e

import (
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

// Sign-in from the app's MCP servers screen runs ctxtra mcp login in the
// terminal. ctrl+c ends it, before or after it saved the approval that it
// asks for first; the app comes back with the terminal restored, the
// approval as it was then, and no sign-in state.
func TestAppSignInInterrupted(t *testing.T) {
	tmux := tmuxBin(t)
	var requests atomic.Int64
	// The server doesn't answer until the test ends, so the sign-in waits
	// after the approval.
	stop := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		select {
		case <-r.Context().Done():
		case <-stop:
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(stop) })
	for _, approve := range []bool{false, true} {
		name := "before approving"
		if approve {
			name = "after approving"
		}
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			pkg := filepath.Join(home, "pkg")
			if err := os.MkdirAll(pkg, 0o755); err != nil {
				t.Fatal(err)
			}
			manifest := "schema: ctxtra/source/v1\nmcp-servers:\n  web: {url: '" + srv.URL + "/mcp'}\n"
			if err := os.WriteFile(filepath.Join(pkg, "ctxtra-source.yaml"), []byte(manifest), 0o644); err != nil {
				t.Fatal(err)
			}
			env := []string{"HOME=" + home, "PATH=/usr/bin:/bin", "CTXTRA_NO_UPDATE_CHECK=1"}
			for _, args := range [][]string{
				{"git", "-C", pkg, "init", "-q", "-b", "main"},
				{"git", "-C", pkg, "add", "."},
				{"git", "-C", pkg, "-c", "user.name=e2e", "-c", "user.email=e2e@example.invalid", "commit", "-q", "-m", "initial"},
				{ctxtraBin, "source", "add", "--repo", pkg, "--name", "work"},
			} {
				cmd := exec.Command(args[0], args[1:]...)
				cmd.Dir, cmd.Env = home, env
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("%v: %v\n%s", args, err, out)
				}
			}
			x := startTUI(t, tmux, mcpAppScript(t, home, env))
			// No agent is set up: the app opens Get started, above Home.
			until(t, x, func(sc string) bool { return strings.Contains(sc, "Enable 2 skills") })
			x.keys("Tab")
			x.keys("Down", "Down", "Down", "Down", "Down", "Down", "Enter")
			until(t, x, func(sc string) bool { return strings.Contains(sc, "work:web") && strings.Contains(sc, "l sign in") })
			x.keys("l")
			until(t, x, func(sc string) bool { return strings.Contains(sc, "Allow this server? [y/N]") })
			if approve {
				seen := requests.Load()
				x.keys("y", "Enter")
				until(t, x, func(string) bool { return requests.Load() > seen })
			}
			x.keys("C-c")
			sc := until(t, x, func(sc string) bool { return strings.Contains(sc, "signing in to work:web ended") })
			if strings.Contains(sc, "Allow this server?") || !strings.Contains(sc, "SERVER") {
				t.Errorf("the app isn't back with its own screen:\n%s", sc)
			}
			mcp := filepath.Join(home, ".local/state/ctxtra/mcp")
			approval, err := os.ReadFile(filepath.Join(mcp, "approval", "work%3Aweb.json"))
			switch {
			case approve && !strings.Contains(string(approval), `"allowed":true`):
				t.Errorf("the approval isn't kept: %s, %v", approval, err)
			case !approve && err == nil:
				t.Errorf("an approval was saved: %s", approval)
			}
			if _, err := os.Stat(filepath.Join(mcp, "state", "work%3Aweb.json")); err == nil {
				t.Error("the interrupted sign-in left a sign-in state")
			}
			// The SIGINT that ctrl+c in a child also sends to the app can
			// reach it after the child ended; the app goes on.
			interruptForeground(t, x)
			time.Sleep(time.Second)
			x.keys("q")
			if sc := until(t, x, func(sc string) bool { return strings.Contains(sc, "exit=") }); !strings.Contains(sc, "exit=0") {
				t.Errorf("q after the sign-in doesn't exit 0:\n%s", sc)
			}
		})
	}
}

// mcpAppScript writes a script that runs bare ctxtra in home with env,
// prints its exit code, and keeps the pane open. Job control (set -m) gives
// ctxtra a process group of its own, as an interactive shell does, so ctrl+c
// reaches ctxtra and its children but not the script.
func mcpAppScript(t *testing.T, home string, env []string) string {
	t.Helper()
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	var b strings.Builder
	b.WriteString("#!/bin/sh\nset -m\ncd " + q(home) + " || exit 1\nenv -i")
	for _, e := range append(env, "TERM=xterm-256color") {
		b.WriteString(" " + q(e))
	}
	b.WriteString(" " + q(ctxtraBin) + "\necho \"exit=$?\"\nexec sleep 600\n")
	path := filepath.Join(t.TempDir(), "ctxtra.sh")
	if err := os.WriteFile(path, []byte(b.String()), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// interruptForeground sends SIGINT to the pane's foreground process group.
func interruptForeground(t *testing.T, x *tui) {
	t.Helper()
	out, err := exec.Command(x.tmux, "display-message", "-p", "-t", x.name, "#{pane_pid}").Output()
	if err != nil {
		t.Fatalf("tmux: %v", err)
	}
	pid := strings.TrimSpace(string(out))
	var tpgid string
	if runtime.GOOS == "linux" {
		// The e2e image has no ps. tpgid is the fifth field after the
		// command, which is in parentheses.
		stat, err := os.ReadFile("/proc/" + pid + "/stat")
		if err != nil {
			t.Fatal(err)
		}
		if f := strings.Fields(string(stat[strings.LastIndexByte(string(stat), ')')+1:])); len(f) > 5 {
			tpgid = f[5]
		}
	} else {
		out, err := exec.Command("ps", "-o", "tpgid=", "-p", pid).Output()
		if err != nil {
			t.Fatalf("ps: %v", err)
		}
		tpgid = strings.TrimSpace(string(out))
	}
	pgid, err := strconv.Atoi(tpgid)
	if err != nil || pgid <= 1 {
		t.Fatalf("no foreground process group: %q", tpgid)
	}
	if err := syscall.Kill(-pgid, syscall.SIGINT); err != nil {
		t.Fatal(err)
	}
}
