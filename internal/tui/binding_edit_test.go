package tui

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// fakeEditor makes sh -c SCRIPT FILE the user's editor, and runs it at once
// instead of handing it the terminal.
func fakeEditor(t *testing.T, script string) {
	t.Helper()
	file := filepath.Join(t.TempDir(), "editor")
	if err := os.WriteFile(file, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("VISUAL", "")
	t.Setenv("EDITOR", "sh '"+file+"'")
	t.Setenv("TMPDIR", t.TempDir())
	old := execProcess
	execProcess = func(c *exec.Cmd, fn tea.ExecCallback) tea.Cmd {
		return func() tea.Msg { return fn(c.Run()) }
	}
	t.Cleanup(func() {
		execProcess = old
		if left, _ := os.ReadDir(os.Getenv("TMPDIR")); len(left) > 0 {
			t.Errorf("temporary files left: %v", left)
		}
	})
}

// e opens the binding's YAML in the editor and shows the change; enter
// writes it and keeps the binding selected.
func TestBindingsEdit(t *testing.T) {
	fakeEditor(t, `echo 'agents: [codex]' >> "$1"`)
	f := newFake()
	m := onBindings(f, 120, 34, false)
	press(m, kDown, srcKey("e"))
	s := dialogText(m)
	for _, want := range []string{"Your change to go-repos:", "+ agents: [codex]", "esc Cancel", "e Edit again", "enter Write"} {
		if !strings.Contains(s, want) {
			t.Errorf("edit dialog without %q:\n%s", want, s)
		}
	}
	golden(t, "bindings_edit_dark_120x34", m.render())
	if len(f.bind.edited) > 0 {
		t.Fatal("written before enter")
	}
	press(m, kEnter)
	if want := []string{"go-repos: " + goReposBody + "agents: [codex]\n"}; !slices.Equal(f.bind.edited, want) || len(m.dialogs) > 0 {
		t.Fatalf("edited %q, dialogs %d", f.bind.edited, len(m.dialogs))
	}
	if s := plainFrame(m); !strings.Contains(s, "changed binding go-repos") || !strings.Contains(s, "▌ !  go-repos") {
		t.Errorf("after the edit:\n%s", s)
	}
}

// esc drops the change. No change, and an editor that fails, open no dialog.
func TestBindingsEditNothing(t *testing.T) {
	for _, tc := range []struct{ script, note string }{
		{"exit 0", "no change to binding go-repos"},
		{"echo x >> \"$1\"; exit 1", "the editor failed: exit status 1; nothing changed"},
		{`rm "$1"`, "the edited binding can't be read"},
	} {
		fakeEditor(t, tc.script)
		f := newFake()
		m := onBindings(f, 120, 34, false)
		press(m, kDown, srcKey("e"))
		if s := plainFrame(m); len(m.dialogs) > 0 || !strings.Contains(s, tc.note) {
			t.Errorf("%s: dialogs %d, no note %q:\n%s", tc.script, len(m.dialogs), tc.note, s)
		}
	}
	fakeEditor(t, `echo x >> "$1"`)
	f := newFake()
	m := onBindings(f, 120, 34, false)
	press(m, kDown, srcKey("e"))
	plainFrame(m)
	press(m, kEsc)
	if len(m.dialogs) > 0 || len(f.bind.edited) > 0 {
		t.Errorf("esc: dialogs %d, edited %q", len(m.dialogs), f.bind.edited)
	}
}

// A refused edit shows its error, and e opens the editor with the user's
// text, not the config's.
func TestBindingsEditRefused(t *testing.T) {
	fakeEditor(t, `echo '# again' >> "$1"`)
	f := newFake()
	f.bind.editErr = errors.New("line 4: no such agent")
	m := onBindings(f, 120, 34, false)
	press(m, kDown, srcKey("e"))
	plainFrame(m)
	press(m, kEnter)
	if s := dialogText(m); !strings.Contains(s, "✕ line 4: no such agent") || len(f.bind.edited) > 0 {
		t.Fatalf("refused edit:\n%s", s)
	}
	press(m, srcKey("e"))
	if s := dialogText(m); strings.Contains(s, "no such agent") {
		t.Errorf("the error stays after another edit:\n%s", s)
	}
	press(m, kEnter)
	if want := []string{"go-repos: " + goReposBody + "# again\n# again\n"}; !slices.Equal(f.bind.edited, want) {
		t.Errorf("edited %q, want %q", f.bind.edited, want)
	}
}

// When the binding changed in the config meanwhile, enter writes nothing
// and the dialog shows the change from the binding as it is now.
func TestBindingsEditChanged(t *testing.T) {
	fakeEditor(t, `echo 'agents: [codex]' > "$1"`)
	f := newFake()
	f.bind.editFresh = &BindingEdit{Body: "profiles: [meanwhile]\n"}
	m := onBindings(f, 120, 34, false)
	press(m, kDown, srcKey("e"))
	plainFrame(m)
	press(m, kEnter)
	s := dialogText(m)
	if len(f.bind.edited) > 0 || !strings.Contains(s, "nothing was written") || !strings.Contains(s, "- profiles: [meanwhile]") {
		t.Fatalf("binding changed meanwhile:\n%s", s)
	}
	press(m, kEnter)
	if !slices.Equal(f.bind.edited, []string{"go-repos: agents: [codex]\n"}) {
		t.Errorf("edited %q", f.bind.edited)
	}
}

func TestEditorCommand(t *testing.T) {
	for _, tc := range []struct{ visual, editor, want string }{
		{"code --wait", "nano", "code --wait"}, {"", "nano", "nano"}, {" ", "", "vi"},
	} {
		t.Setenv("VISUAL", tc.visual)
		t.Setenv("EDITOR", tc.editor)
		if got, want := editorCommand("/a b").Args, []string{"sh", "-c", tc.want + ` "$@"`, tc.want, "/a b"}; !slices.Equal(got, want) {
			t.Errorf("args %q, want %q", got, want)
		}
	}
}
