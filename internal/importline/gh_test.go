package importline

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

// Lines from GitHub's documentation and vendor READMEs, as a shell splits
// them.
func TestParseGh(t *testing.T) {
	repo := func(r string, l Line) Line {
		l.Installer, l.GitHub, l.Repo = Gh, r, "https://github.com/"+r+".git"
		return l
	}
	for _, c := range []struct {
		line string
		want Line
	}{
		{"skill install github/awesome-copilot git-commit",
			repo("github/awesome-copilot", Line{Skills: []string{"git-commit"}})},
		{"skills add github/awesome-copilot",
			repo("github/awesome-copilot", Line{})},
		{"skill install github/awesome-copilot --all --agent claude-code --scope user -f",
			repo("github/awesome-copilot", Line{All: true, Dropped: []string{"--agent", "--scope", "-f"}})},
		{"skill install github/awesome-copilot git-commit@v1.2.0",
			repo("github/awesome-copilot", Line{Skills: []string{"git-commit"}, Ref: "v1.2.0", RefFrom: Pin})},
		{"skill install github/awesome-copilot git-commit --pin=abc1234",
			repo("github/awesome-copilot", Line{Skills: []string{"git-commit"}, Ref: "abc1234", RefFrom: Pin})},
		{"skill install --pin refs/tags/v2 github/awesome-copilot git-commit",
			repo("github/awesome-copilot", Line{Skills: []string{"git-commit"}, Ref: "refs/tags/v2", RefFrom: Pin})},
		{"skill install github/awesome-copilot skills/monalisa/code-review --dir ./x",
			repo("github/awesome-copilot", Line{Skills: []string{"skills/monalisa/code-review"}, Dropped: []string{"--dir"}})},
		{"skill install https://github.com/Owner/Repo.git x@",
			repo("Owner/Repo", Line{Skills: []string{"x"}})},
		{"skill install github.com/o/r x", repo("o/r", Line{Skills: []string{"x"}})},
		{"skill install www.github.com/o/r x", repo("o/r", Line{Skills: []string{"x"}})},
		{"skill install git@github.com:o/r.git x", repo("o/r", Line{Skills: []string{"x"}})},
		{"skill install ssh://git@github.com/o/r x", repo("o/r", Line{Skills: []string{"x"}})},
		{"skill install o/r.git", repo("o/r", Line{})},
	} {
		got, err := ParseGh(strings.Fields(c.line), own)
		if err != nil {
			t.Errorf("%s: %v", c.line, err)
			continue
		}
		if !reflect.DeepEqual(*got, c.want) {
			t.Errorf("%s:\n got %+v\nwant %+v", c.line, *got, c.want)
		}
	}
}

func TestParseGhRefused(t *testing.T) {
	for line, msg := range map[string]string{
		"repo clone o/r":        "not `gh repo`",
		"skill":                 "only `gh skill install` lines",
		"skill update":          "use ctxtra source update",
		"skill list":            "use ctxtra binding list",
		"skill search react":    "not `gh skill search`",
		"skill install":         "names no repository",
		"skill install o/r a b": `unexpected word "b"`,
		"skill install o":       "o isn't OWNER/REPO",
		"skill install o/r/x/y": "isn't OWNER/REPO",
		"skill install https://github.com/o/r/tree/main/skills": "names no repository",
		"skill install gitlab.com/o/r x":                        "github.com only, not gitlab.com",
		"skill install https://acme.ghe.com/o/r x":              "github.com only, not acme.ghe.com",
		"skill install o/r x --allow-hidden-dirs":               "doesn't read --allow-hidden-dirs",
		"skill install o/r x --upstream":                        "doesn't read --upstream",
		"skill install ./skills --from-local":                   "ctxtra source add --dir",
		"skill install o/r x --unpin":                           "doesn't read --unpin",
		"skill install o/r x@v1 --pin v2":                       "--pin and a version",
		"skill install o/r x --all":                             "--all and a skill",
		"skill install o/r --all x":                             "--all and a skill",
		"skill install o/r x --pin":                             "--pin needs a value",
		"skill install o/r x --dry-run":                         "put it before gh: ctxtra import --dry-run gh",
	} {
		_, err := ParseGh(strings.Fields(line), own)
		var r *Refusal
		if !errors.As(err, &r) || !strings.Contains(r.Msg, msg) {
			t.Errorf("%s: %v, want %q", line, err, msg)
		}
	}
}

func TestIsGhPath(t *testing.T) {
	for name, want := range map[string]bool{
		"git-commit": false, "monalisa/code-review": false, "": false,
		"skills/x": true, "plugins/p": true, "a/skills/x": true, "a/b/c": true, "x/SKILL.md": true, "skills/x/": true,
	} {
		if got := IsGhPath(name); got != want {
			t.Errorf("IsGhPath(%q) = %v", name, got)
		}
	}
}

// gh finds skills by its path rules and names them by their folders, not
// their frontmatter.
func TestSelectGh(t *testing.T) {
	repo := fstest.MapFS{
		"skills/react-best-practices/SKILL.md":         skill("vercel-react-best-practices"),
		"skills/monalisa/code-review/SKILL.md":         skill("code-review"),
		"skills/octocat/code-review/SKILL.md":          skill("code-review"),
		"terraform/skills/style/SKILL.md":              skill("style"),
		"plugins/p/skills/plug/SKILL.md":               skill("plug"),
		"top/SKILL.md":                                 skill("top"),
		"docs/far/away/SKILL.md":                       skill("far"),
		".claude/skills/hidden/SKILL.md":               skill("hidden"),
		"plugins/p/extra/skills/not-a-plugin/SKILL.md": skill("np"),
	}
	l := func(skills ...string) *Line { return &Line{Installer: Gh, Skills: skills} }
	found, sel, err := SelectGh(repo, l())
	if err != nil || sel != nil {
		t.Fatalf("no skill: %v %v", sel, err)
	}
	var names []string
	for _, s := range found {
		names = append(names, s.DisplayName()+"@"+s.Dir)
	}
	want := []string{
		"[plugins] p/plug@plugins/p/skills/plug", "[root] top@top", "monalisa/code-review@skills/monalisa/code-review",
		"octocat/code-review@skills/octocat/code-review", "react-best-practices@skills/react-best-practices",
		"style@terraform/skills/style",
	}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("found:\n got %v\nwant %v", names, want)
	}
	for _, c := range []struct {
		skill, dir, err string
	}{
		{"react-best-practices", "skills/react-best-practices", ""},
		{"vercel-react-best-practices", "", "finds no skill"},
		{"monalisa/code-review", "skills/monalisa/code-review", ""},
		{"code-review", "", "several skills named code-review: monalisa/code-review, octocat/code-review"},
		{"plug", "plugins/p/skills/plug", ""},
		{"top", "top", ""},
		{"hidden", "", "finds no skill"},
		{"skills/octocat/code-review", "skills/octocat/code-review", ""},
		{"docs/far/away/SKILL.md", "docs/far/away", ""},
		{".claude/skills/hidden", ".claude/skills/hidden", ""},
		{"skills/nope/x", "", "finds no skill"},
		{"skills/../top/SKILL.md", "", "finds no skill"},
	} {
		_, sel, err := SelectGh(repo, l(c.skill))
		switch {
		case c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)):
			t.Errorf("%s: %v, want %q", c.skill, err, c.err)
		case c.err == "" && (err != nil || len(sel) != 1 || sel[0].Dir != c.dir):
			t.Errorf("%s: %v %v, want %s", c.skill, sel, err, c.dir)
		}
	}
	// --all: gh refuses two skills that install into one folder.
	if _, _, err := SelectGh(repo, &Line{Installer: Gh, All: true}); err == nil || !strings.Contains(err.Error(), "code-review (monalisa/code-review, octocat/code-review)") {
		t.Errorf("--all: %v", err)
	}
	// Only hidden skills: gh needs --allow-hidden-dirs.
	if _, _, err := SelectGh(fstest.MapFS{".agents/skills/x/SKILL.md": skill("x")}, l()); err == nil || !strings.Contains(err.Error(), "hidden folders") {
		t.Errorf("hidden only: %v", err)
	}
	// A lone skill is selected.
	if _, sel, err := SelectGh(fstest.MapFS{"skills/solo/SKILL.md": skill("solo")}, l()); err != nil || len(sel) != 1 {
		t.Errorf("lone: %v %v", sel, err)
	}
}

// The selector gh takes leads back to the same folder.
func TestGhSelector(t *testing.T) {
	found := []Skill{
		{Name: "code-review", Namespace: "monalisa", Convention: "skills-namespaced", Dir: "skills/monalisa/code-review"},
		{Name: "code-review", Dir: "a/skills/code-review", Convention: "skills"},
		{Name: "code-review", Dir: "b/skills/code-review", Convention: "skills"},
		{Name: "lint", Dir: "skills/lint", Convention: "skills"},
		{Name: "plug", Namespace: "p", Convention: "plugins", Dir: "plugins/p/skills/plug"},
		{Name: "plug", Dir: "skills/plug", Convention: "skills"},
		{Name: "top", Dir: "top", Convention: "root"},
	}
	for i, want := range []string{"monalisa/code-review", "code-review", "b/skills/code-review", "lint", "[plugins] p/plug", "plug", "top"} {
		got := GhSelector(found, found[i])
		if got != want {
			t.Errorf("%s: %q, want %q", found[i].Dir, got, want)
		}
		if m, err := MatchGh(found, got); !IsGhPath(got) && (err != nil || m.Dir != found[i].Dir) {
			t.Errorf("%s: %q doesn't select it", found[i].Dir, got)
		}
	}
}
