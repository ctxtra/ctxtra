package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Bare ctxtra in a real terminal opens the app on Get started, as no agent
// is set up. It draws its own screen with no escapes of its own showing, and
// q quits it with exit code 0, also with a broken config. With --no-input, or with TERM=dumb, it
// prints the help instead.
func TestApp(t *testing.T) {
	tmux := tmuxBin(t)
	t.Run("app", func(t *testing.T) {
		x := startTUI(t, tmux, appScript(t, "xterm-256color", ""))
		sc := until(t, x, func(sc string) bool { return strings.Contains(sc, "Enable 2 skills") })
		for _, want := range []string{"ctxtra_", "Get started", "Sources", "MCP servers", "Doctor", "ctxtra finds no agents on this machine.", "q quit"} {
			if !strings.Contains(sc, want) {
				t.Errorf("the app's screen has no %q:\n%s", want, sc)
			}
		}
		for _, escaped := range []string{`\u00`, "^[", "[38;", "[48;", "\x1b"} {
			if strings.Contains(sc, escaped) {
				t.Errorf("the app's screen shows %q:\n%s", escaped, sc)
			}
		}
		until(t, x, func(sc string) bool { return strings.Contains(sc, "▌") })
		until(t, x, func(sc string) bool { return !strings.Contains(sc, "▌") && strings.Contains(sc, "Enable 2 skills") })
		x.keys("Tab")
		until(t, x, func(sc string) bool { return strings.Contains(sc, "▎ Get started") && strings.Contains(sc, "▌") })
		until(t, x, func(sc string) bool {
			return !strings.Contains(sc, "▎ Get started") && strings.Contains(sc, "▌")
		})
		x.keys("q")
		sc = until(t, x, func(sc string) bool { return strings.Contains(sc, "exit=") })
		if !strings.Contains(sc, "exit=0") {
			t.Errorf("q doesn't quit with exit code 0:\n%s", sc)
		}
		if strings.Contains(sc, "Enable 2 skills") {
			t.Errorf("the terminal isn't restored after q:\n%s", sc)
		}
	})
	// A config that can't be used doesn't stop the app; Doctor lists the
	// error.
	t.Run("broken config", func(t *testing.T) {
		x := startTUI(t, tmux, appScript(t, "xterm-256color", "bindings: [\n"))
		until(t, x, func(sc string) bool { return strings.Contains(sc, "Enable 2 skills") })
		x.keys("Tab")
		toScreen(t, x, "Doctor")
		until(t, x, func(sc string) bool { return strings.Contains(sc, "YAML syntax: did not find expected node content") })
		x.keys("q")
		if sc := until(t, x, func(sc string) bool { return strings.Contains(sc, "exit=") }); !strings.Contains(sc, "exit=0") {
			t.Errorf("q doesn't quit with exit code 0:\n%s", sc)
		}
	})
	for name, script := range map[string]string{
		"--no-input": appScript(t, "xterm-256color", "", "--no-input"),
		"TERM=dumb":  appScript(t, "dumb", ""),
	} {
		t.Run(name, func(t *testing.T) {
			x := startTUI(t, tmux, script)
			sc := until(t, x, func(sc string) bool { return strings.Contains(sc, "exit=") })
			if !strings.Contains(sc, "Help topics (ctxtra help TOPIC)") || !strings.Contains(sc, "exit=0") {
				t.Errorf("ctxtra %s doesn't print the help and exit 0:\n%s", name, sc)
			}
		})
	}
}

// appScript writes a script that runs ctxtra with args and TERM in a home
// with config, or none for "", prints its exit code, and keeps the pane
// open.
func appScript(t *testing.T, term, config string, args ...string) string {
	t.Helper()
	home := t.TempDir()
	if config != "" {
		path := filepath.Join(home, ".config", "ctxtra", "config.yaml")
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(config), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
	var b strings.Builder
	b.WriteString("#!/bin/sh\ncd " + q(home) + " || exit 1\nenv -i")
	for _, e := range []string{"HOME=" + home, "PATH=/usr/bin:/bin", "TERM=" + term, "CTXTRA_NO_UPDATE_CHECK=1"} {
		b.WriteString(" " + q(e))
	}
	b.WriteString(" " + q(ctxtraBin))
	for _, a := range args {
		b.WriteString(" " + q(a))
	}
	b.WriteString("\necho \"exit=$?\"\nexec sleep 600\n")
	path := filepath.Join(t.TempDir(), "ctxtra.sh")
	if err := os.WriteFile(path, []byte(b.String()), 0o755); err != nil {
		t.Fatal(err)
	}
	return path
}

// until returns the screen once ok holds for it.
// toScreen moves down the menu, which has the keyboard, until it is on the
// screen called title.
func toScreen(t *testing.T, x *tui, title string) {
	t.Helper()
	for range 10 {
		lines := strings.Split(x.screen(), "\n")
		if len(lines) > 3 {
			row := []rune(lines[3])
			if len(row) > 20 && strings.HasPrefix(strings.TrimSpace(string(row[20:]))+" ", title+" ") {
				return
			}
		}
		x.keys("Down")
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatalf("the menu doesn't get to %s:\n%s", title, x.screen())
}

func until(t *testing.T, x *tui, ok func(string) bool) string {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if sc := x.screen(); ok(sc) {
			return sc
		}
	}
	t.Fatalf("the screen didn't get there:\n%s", x.screen())
	return ""
}
