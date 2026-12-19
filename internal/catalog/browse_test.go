package catalog

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/ctxtra/ctxtra/internal/source"
	"github.com/ctxtra/ctxtra/internal/testenv"
)

func TestMarkdown(t *testing.T) {
	lockFile := fmt.Sprintf("sources:\n  team: {repo: 'https://github.com/acme/team.git', branch: main, commit: '%s'}\n", commitA)
	c, _ := catalog(t, "sources:\n  dotfiles: {dir: ~/dotfiles}\n  team: {repo: 'https://github.com/acme/team.git', branch: main}\n  gone: {dir: ~/gone}\n", lockFile, func(h string) {
		for _, f := range []string{"b.md", "a/z.md", "a/notes.txt", "c/README.MD"} {
			testenv.Write(t, filepath.Join(h, "dotfiles", filepath.FromSlash(f)), "# "+f)
		}
		testenv.Write(t, filepath.Join(source.GenDir("https://github.com/acme/team.git", "", commitA), "go", "style.md"), "# Go style\n")
	})

	items, more, err := c.Markdown("dotfiles", 10)
	if err != nil || more || !slices.Equal(refs(items), []string{"dotfiles:a/z.md", "dotfiles:b.md", "dotfiles:c/README.MD"}) {
		t.Errorf("all files: %v, more %v, %v", refs(items), more, err)
	}
	items, more, err = c.Markdown("dotfiles", 2)
	if err != nil || !more || !slices.Equal(refs(items), []string{"dotfiles:a/z.md", "dotfiles:b.md"}) {
		t.Errorf("the first two: %v, more %v, %v", refs(items), more, err)
	}
	items, _, err = c.Markdown("team", 10)
	if err != nil || !slices.Equal(refs(items), []string{"team:go/style.md"}) {
		t.Fatalf("stored files: %v, %v", refs(items), err)
	}
	data, size, err := c.ReadStart(items[0], 4)
	if err != nil || string(data) != "# Go" || size != 11 {
		t.Errorf("start %q of %d, %v", data, size, err)
	}
	var u *Unavailable
	if _, _, err := c.Markdown("gone", 10); !errors.As(err, &u) {
		t.Errorf("a source not on this machine: %v", err)
	}
}

func TestWellKnown(t *testing.T) {
	for rel, want := range map[string]bool{
		"README.md": true, "docs/readme.MD": true, "LICENSE": true, "AGENTS.md": true, "CLAUDE.md": true,
		"CODE_OF_CONDUCT.md": true, ".github/pull_request_template.md": true, ".GitHub/ISSUE_TEMPLATE/bug.md": true,
		"go/style.md": false, "readme-notes.md": false, "skills/review/SKILL.md": false, "github/x.md": false,
	} {
		if got := WellKnown(rel); got != want {
			t.Errorf("WellKnown(%q) = %v", rel, got)
		}
	}
}
