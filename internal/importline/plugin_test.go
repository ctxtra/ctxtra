package importline

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"
)

func TestParsePlugin(t *testing.T) {
	for _, c := range []struct {
		spec, name string
		want       Line
	}{
		{"deploy@acme/agent-plugins", "deploy",
			Line{Installer: Plugin, Repo: "https://github.com/acme/agent-plugins.git", GitHub: "acme/agent-plugins"}},
		{"document-skills@github/awesome-copilot#marketplace", "document-skills",
			Line{Installer: Plugin, Repo: "https://github.com/github/awesome-copilot.git", GitHub: "github/awesome-copilot", Ref: "marketplace", RefFrom: Fragment}},
		{"box@https://github.com/anthropics/claude-plugins-official", "box",
			Line{Installer: Plugin, Repo: "https://github.com/anthropics/claude-plugins-official.git", GitHub: "anthropics/claude-plugins-official"}},
		{"deploy@git@github.com:acme/plugins.git", "deploy",
			Line{Installer: Plugin, Repo: "git@github.com:acme/plugins.git", GitHub: "acme/plugins"}},
		{"deploy@https://git.example.com/team/plugins.git", "deploy",
			Line{Installer: Plugin, Repo: "https://git.example.com/team/plugins.git"}},
		// A self-hosted server's address needs no .git, as for source add --repo.
		{"deploy@https://git.example.com/team/plugins", "deploy",
			Line{Installer: Plugin, Repo: "https://git.example.com/team/plugins"}},
		{"deploy@https://git.example.com/team/plugins#dist", "deploy",
			Line{Installer: Plugin, Repo: "https://git.example.com/team/plugins", Ref: "dist", RefFrom: Fragment}},
	} {
		name, l, err := ParsePlugin(c.spec)
		if err != nil || name != c.name || !reflect.DeepEqual(*l, c.want) {
			t.Errorf("%s: %q %+v %v", c.spec, name, l, err)
		}
	}
	for spec, want := range map[string]string{
		"deploy":           "write the plugin as NAME@CATALOG",
		"@acme/plugins":    "write the plugin as NAME@CATALOG",
		"a/b@acme/plugins": "is not a plugin's name",
		"deploy@https://example.com/marketplace.json":                                          "a catalog file's address",
		"deploy@https://raw.githubusercontent.com/acme/p/main/.claude-plugin/marketplace.json": "a catalog file's address",
		"deploy@./plugins": "a folder on this machine",
		"deploy@https://github.com/acme/p/archive/main.zip": "a file to download",
		"deploy@acme/plugins/sub":                           "names a folder",
		"deploy@acme/plugins@v1.0.0":                        "write the catalog's ref after #",
	} {
		var r *Refusal
		if _, _, err := ParsePlugin(spec); !errors.As(err, &r) || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", spec, err, want)
		}
	}
}

func skillMD(name string) *fstest.MapFile {
	return &fstest.MapFile{Data: []byte("---\nname: " + name + "\ndescription: d\n---\n")}
}

func TestFindPlugin(t *testing.T) {
	fsys := fstest.MapFS{
		".claude-plugin/marketplace.json": {Data: []byte(`{
  "metadata": {"pluginRoot": "./plugins"},
  "renames": {"old": "deploy", "older": "old", "gone": null, "lost": "nowhere"},
  "plugins": [
    {"name": "deploy", "source": "./plugins/deploy"},
    {"name": "bare", "source": "bare"},
    {"name": "ext", "source": {"source": "git-subdir", "url": "https://github.com/acme/ext.git", "path": "./tools/ext", "ref": "dev", "sha": "0123456789abcdef0123456789abcdef01234567"}},
    {"name": "self", "source": {"source": "url", "url": "https://github.com/acme/catalog"}},
    {"name": "pkg", "source": {"source": "npm", "package": "x"}},
    {"name": "up", "source": "../elsewhere"}
  ]}`)},
		".agents/plugins/marketplace.json": {Data: []byte(`{"plugins": [
    {"name": "deploy", "source": {"source": "local", "path": "./codex/deploy"}},
    {"name": "codex-only", "source": {"source": "local", "path": "./codex/only"}}]}`)},
		".github/plugin/marketplace.json": {Data: []byte(`{"plugins": [
    {"name": "gh", "source": {"source": "github", "repo": "acme/gh", "path": "plugins/gh"}}]}`)},
	}
	for name, want := range map[string]PluginEntry{
		"deploy":     {Name: "deploy", File: ".claude-plugin/marketplace.json", Kind: "path", Folder: "plugins/deploy"},
		"old":        {Name: "deploy", Asked: "old", File: ".claude-plugin/marketplace.json", Kind: "path", Folder: "plugins/deploy"},
		"older":      {Name: "deploy", Asked: "older", File: ".claude-plugin/marketplace.json", Kind: "path", Folder: "plugins/deploy"},
		"bare":       {Name: "bare", File: ".claude-plugin/marketplace.json", Kind: "path", Folder: "plugins/bare"},
		"codex-only": {Name: "codex-only", File: ".agents/plugins/marketplace.json", Kind: "local", Folder: "codex/only"},
		"gh": {Name: "gh", File: ".github/plugin/marketplace.json", Kind: "github", Repo: "https://github.com/acme/gh.git", GitHub: "acme/gh",
			Folder: "plugins/gh"},
		"ext": {Name: "ext", File: ".claude-plugin/marketplace.json", Kind: "git-subdir", Repo: "https://github.com/acme/ext.git", GitHub: "acme/ext",
			Folder: "tools/ext", Ref: "dev", Sha: "0123456789abcdef0123456789abcdef01234567"},
	} {
		e, err := FindPlugin(fsys, name)
		if err != nil || !reflect.DeepEqual(*e, want) {
			t.Errorf("%s: %+v %v", name, e, err)
		}
	}
	e, err := FindPlugin(fsys, "self")
	if err != nil {
		t.Fatal(err)
	}
	e.SelfReference("https://github.com/acme/catalog.git")
	if e.Repo != "" || !e.CatalogRoot() {
		t.Errorf("self: %+v", e)
	}
	for name, want := range map[string]string{
		"gone": "the plugin gone was removed from the catalog",
		"lost": "renames the plugin lost, but lists no plugin of the new name",
		"pkg":  "comes as npm, not in a git repository",
		"up":   "points outside its repository",
		"nope": "nope",
	} {
		if _, err := FindPlugin(fsys, name); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", name, err, want)
		}
	}
	var nf *NotFoundError
	if _, err := FindPlugin(fsys, "nope"); !errors.As(err, &nf) || len(nf.Found) != 8 {
		t.Errorf("nope: %v", err)
	}
	if _, err := FindPlugin(fstest.MapFS{"README.md": {}}, "x"); err == nil || !strings.Contains(err.Error(), "has no plugin catalog") {
		t.Errorf("no catalog: %v", err)
	}
}

// A plugin's skills by Claude Code's rule: skills/*, plus what plugin.json
// and the entry list; only the entry's list at the catalog's top.
func TestPluginSkills(t *testing.T) {
	fsys := fstest.MapFS{
		"p/skills/a/SKILL.md":          skillMD("a"),
		"p/skills/b/SKILL.md":          skillMD("b"),
		"p/skills/notes.md":            {},
		"p/extra/c/SKILL.md":           skillMD("c"),
		"p/more/d/SKILL.md":            skillMD("d"),
		"p/more/e/SKILL.md":            skillMD("e"),
		"p/.claude-plugin/plugin.json": {Data: []byte(`{"skills": ["./extra/c"]}`)},
		"one/SKILL.md":                 skillMD("one"),
		"skills/top/SKILL.md":          skillMD("top"),
		"skills/other/SKILL.md":        skillMD("other"),
		"cmds/commands/x.md":           {},
		"cmds/.mcp.json":               {},
	}
	for _, c := range []struct {
		entry PluginEntry
		dirs  []string
		only  bool
	}{
		{PluginEntry{Folder: "p"}, []string{"p/extra/c", "p/skills/a", "p/skills/b"}, false},
		{PluginEntry{Folder: "p", Skills: []string{"./more"}}, []string{"p/extra/c", "p/more/d", "p/more/e", "p/skills/a", "p/skills/b"}, false},
		{PluginEntry{Folder: "p", Skills: []string{"./skills/a"}}, []string{"p/extra/c", "p/skills/a", "p/skills/b"}, false},
		{PluginEntry{Folder: "one"}, []string{"one"}, false},
		{PluginEntry{Folder: ".", Skills: []string{"./skills/top"}}, []string{"skills/top"}, false},
		{PluginEntry{Folder: "."}, []string{"skills/other", "skills/top"}, true},
		{PluginEntry{Folder: "p", Skills: []string{"../../x"}}, []string{"p/extra/c", "p/skills/a", "p/skills/b"}, false},
		{PluginEntry{Folder: "cmds"}, nil, false},
	} {
		dirs, only := PluginSkills(fsys, &c.entry)
		if !reflect.DeepEqual(dirs, c.dirs) || only != c.only {
			t.Errorf("%+v: %q %v", c.entry, dirs, only)
		}
	}
	fsys["q/skills/a/SKILL.md"] = skillMD("a")
	if dirs, only := PluginSkills(fsys, &PluginEntry{Folder: "q"}); len(dirs) != 1 || !only {
		t.Errorf("only skills/*: %q %v", dirs, only)
	}
	if got := PluginParts(fsys, &PluginEntry{Folder: "cmds"}); !reflect.DeepEqual(got, []string{"commands", "MCP servers"}) {
		t.Errorf("parts: %q", got)
	}
}

// Parts declared inline, in plugin.json or the catalog's entry, are named
// too; empty ones aren't.
func TestPluginPartsDeclared(t *testing.T) {
	fsys := fstest.MapFS{
		"p/skills/a/SKILL.md": skillMD("a"),
		"p/.claude-plugin/plugin.json": {Data: []byte(`{"name": "p", "skills": "./skills",
  "hooks": {"PreToolUse": [{"hooks": [{"type": "command", "command": "x"}]}]},
  "mcpServers": {"api": {"url": "https://example.com/mcp"}}, "commands": []}`)},
		".claude-plugin/marketplace.json": {Data: []byte(`{"plugins": [
  {"name": "p", "source": "./p", "agents": ["./agents/review.md"], "lspServers": {}}]}`)},
	}
	e, err := FindPlugin(fsys, "p")
	if err != nil {
		t.Fatal(err)
	}
	if got := PluginParts(fsys, e); !reflect.DeepEqual(got, []string{"agents", "hooks", "MCP servers"}) {
		t.Errorf("parts: %q", got)
	}
}

func TestMatchPlugin(t *testing.T) {
	skills := []Skill{{Name: "vercel-deploy", Dir: "p/skills/deploy"}, {Name: "Review Code", Dir: "p/skills/review"},
		{Name: "deploy-api", Dir: "p/skills/api"}, {Name: "deploy-web", Dir: "p/skills/web"}}
	for sel, want := range map[string][]string{
		"vercel-deploy": {"p/skills/deploy"},
		"deploy":        {"p/skills/deploy"},
		"review-code":   {"p/skills/review"},
		// A pattern selects every skill it matches.
		"deploy-*": {"p/skills/api", "p/skills/web"},
		"nope":     nil,
	} {
		var dirs []string
		for _, s := range MatchPlugin(skills, sel) {
			dirs = append(dirs, s.Dir)
		}
		if !reflect.DeepEqual(dirs, want) {
			t.Errorf("%s: %q", sel, dirs)
		}
	}
}

// Each skill's selector selects it alone, also a skill directly in a
// top-level plugin folder whose name another skill has.
func TestPluginSelector(t *testing.T) {
	md := func(name string) *fstest.MapFile {
		return &fstest.MapFile{Data: []byte("---\nname: " + name + "\ndescription: d\n---\n")}
	}
	fsys := fstest.MapFS{
		"p/SKILL.md":          md("p"),
		"p/extra/SKILL.md":    md("p"),
		"q/skills/a/SKILL.md": md("twin"),
		"q/more/a/SKILL.md":   md("twin"),
	}
	for _, e := range []*PluginEntry{
		{Folder: "p", Skills: []string{"./", "./extra"}},
		{Folder: "q", Skills: []string{"./more"}},
	} {
		dirs, _ := PluginSkills(fsys, e)
		var skills []Skill
		for _, d := range dirs {
			skills = append(skills, PluginSkill(fsys, d))
		}
		if len(skills) != 2 {
			t.Fatalf("%s: skills %v", e.Folder, dirs)
		}
		for _, s := range skills {
			sel := PluginSelector(skills, s)
			if m := MatchPlugin(skills, sel); len(m) != 1 || m[0].Dir != s.Dir {
				t.Errorf("%s: the selector %q selects %v", s.Dir, sel, m)
			}
		}
	}
}
