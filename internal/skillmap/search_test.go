package skillmap

import (
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/testenv"
)

func TestSearchChargesSkillLinkLookups(t *testing.T) {
	root := t.TempDir()
	testenv.Skill(t, filepath.Join(root, "real"), "name: linked\ndescription: Linked skill.")
	for i := range 40 {
		testenv.Write(t, filepath.Join(root, "real", fmt.Sprintf("extra-%d.md", i)), "supporting text")
	}
	if err := os.Mkdir(filepath.Join(root, "skills"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../real", filepath.Join(root, "skills", "linked")); err != nil {
		t.Fatal(err)
	}
	m := Search(CaseExact(os.DirFS(root)), Options{MaxEntries: 25})
	if len(m.Skills) != 0 || !strings.Contains(m.Failed(), "more than 25 folder entries") {
		t.Fatalf("search after exceeding the limit: %+v", m)
	}
}

// skill is a SKILL.md with name and a description.
func skill(name string) *fstest.MapFile {
	front := "description: does things\n"
	if name != "" {
		front = "name: " + name + "\n" + front
	}
	return &fstest.MapFile{Data: []byte("---\n" + front + "---\nbody\n")}
}

func file(text string) *fstest.MapFile { return &fstest.MapFile{Data: []byte(text)} }

// summary is each skill of m that takes a name as "NAME DIR", then each
// that takes none, in search order, as "NAME DIR WHY": WHY is
// "hidden-by:DIR", or a short tag for its message.
func summary(m *Map) []string {
	var out []string
	for _, s := range m.Skills {
		out = append(out, s.Name+" "+s.Dir)
	}
	for _, d := range m.Diagnostics {
		if d.Dir == "" && d.Name == "" {
			continue // a problem of the source
		}
		why := whyTag(d.Message)
		if d.HiddenBy != "" {
			why = "hidden-by:" + d.HiddenBy
		}
		if why == "outside" {
			continue // checked by the tests of the fallback
		}
		out = append(out, d.Name+" "+d.Dir+" "+why)
	}
	return out
}

func whyTag(msg string) string {
	switch {
	case strings.HasPrefix(msg, "a session would refuse"):
		return "invalid"
	case strings.HasPrefix(msg, "SKILL.md can't be read"):
		return "unreadable"
	case strings.HasPrefix(msg, "a skill at the source's top"):
		return "nameless"
	case strings.HasPrefix(msg, "the name is"):
		return "bad-name"
	case strings.Contains(msg, "metadata.internal"):
		return "internal"
	case strings.HasPrefix(msg, "skills-lock.json"):
		return "installed"
	case strings.HasPrefix(msg, "only the search of the whole source"):
		return "outside"
	}
	return "broken"
}

// warnings are the problems of m's source, and of its skills, as lines.
func warnings(m *Map) []string {
	var out []string
	for _, d := range m.Diagnostics {
		if d.Severity == Warning {
			out = append(out, d.String())
		}
	}
	return out
}

func check(t *testing.T, fsys fstest.MapFS, want ...string) *Map {
	t.Helper()
	m := Search(fsys, Options{})
	if got := summary(m); !slices.Equal(got, want) {
		t.Errorf("skills:\n  %s\nwant:\n  %s", strings.Join(got, "\n  "), strings.Join(want, "\n  "))
	}
	if m.Failed() != "" {
		t.Errorf("failed: %s", m.Failed())
	}
	return m
}

func TestDeclared(t *testing.T) {
	t.Run("a large repository with a manifest", func(t *testing.T) {
		m := check(t, fstest.MapFS{
			"ctxtra-source.yaml":                        file("schema: ctxtra/source/v1\nskills:\n  deploy: packages/app/agent/skills/deploy\n"),
			"packages/app/agent/skills/deploy/SKILL.md": skill("deploy-tool"),
			"skills/other/SKILL.md":                     skill("other"),
		}, "deploy packages/app/agent/skills/deploy")
		if !m.Declared {
			t.Error("not declared")
		}
	})
	t.Run("a manifest without skills", func(t *testing.T) {
		m := check(t, fstest.MapFS{
			"ctxtra-source.yaml":    file("schema: ctxtra/source/v1\ncollections:\n  base:\n    instructions: [a.md]\n"),
			"skills/other/SKILL.md": skill("other"),
		}, "other skills/other")
		if m.Declared {
			t.Error("declared")
		}
	})
	t.Run("a manifest that doesn't parse", func(t *testing.T) {
		m := Search(fstest.MapFS{
			"ctxtra-source.yaml":    file("schema: ctxtra/source/v1\nskills: [\n"),
			"skills/other/SKILL.md": skill("other"),
		}, Options{})
		if !m.Declared || m.Failed() == "" || len(m.Skills) != 0 {
			t.Errorf("map: %+v", m)
		}
	})
	t.Run("an empty declaration", func(t *testing.T) {
		m := check(t, fstest.MapFS{
			"ctxtra-source.yaml":    file("schema: ctxtra/source/v1\nskills: {}\n"),
			"skills/other/SKILL.md": skill("other"),
		})
		if !m.Declared {
			t.Error("not declared")
		}
	})
	t.Run("skills that isn't a map", func(t *testing.T) {
		m := check(t, fstest.MapFS{
			"ctxtra-source.yaml":    file("schema: ctxtra/source/v1\nskills: [skills/other]\n"),
			"skills/other/SKILL.md": skill("other"),
		})
		if !m.Declared {
			t.Error("not declared")
		}
	})
	t.Run("a key that appears twice", func(t *testing.T) {
		check(t, fstest.MapFS{
			"ctxtra-source.yaml":     file("schema: ctxtra/source/v1\nskills:\n  deploy: skills/a\n  review: skills/review\n  deploy: skills/b\n"),
			"skills/a/SKILL.md":      skill("a"),
			"skills/b/SKILL.md":      skill("b"),
			"skills/review/SKILL.md": skill("review"),
		}, "review skills/review")
	})
	t.Run("broken entries", func(t *testing.T) {
		m := check(t, fstest.MapFS{
			"ctxtra-source.yaml": file("schema: ctxtra/source/v1\nskills:\n" +
				"  none: skills/none\n  nomd: skills/nomd\n  file: notes.md\n  out: ../x\n  ok: 'skills/[ok]'\n"),
			"skills/nomd/notes.md":  file("x"),
			"notes.md":              file("x"),
			"skills/[ok]/SKILL.md":  skill("ok"),
			"skills/other/SKILL.md": skill("other"),
		}, "ok skills/[ok]", "none  broken", "nomd  broken", "file  broken", "out  broken")
		if got := warnings(m); len(got) != 4 {
			t.Errorf("warnings: %q", got)
		}
	})
}

func TestNames(t *testing.T) {
	t.Run("name and folder differ", func(t *testing.T) {
		check(t, fstest.MapFS{"skills/react-best-practices/SKILL.md": skill("vercel-react-best-practices")},
			"vercel-react-best-practices skills/react-best-practices")
	})
	t.Run("a name with capitals", func(t *testing.T) {
		check(t, fstest.MapFS{"skills/mine/SKILL.md": skill("My Skill")}, "my-skill skills/mine")
	})
	t.Run("the folder name", func(t *testing.T) {
		check(t, fstest.MapFS{"skills/Deploy_Tool/SKILL.md": skill("")}, "deploy-tool skills/Deploy_Tool")
	})
	t.Run("an empty and a long name", func(t *testing.T) {
		check(t, fstest.MapFS{
			"skills/a/SKILL.md": skill("'!!!'"),
			"skills/b/SKILL.md": skill(strings.Repeat("x", 65)),
			"skills/c/SKILL.md": skill("c"),
		}, "c skills/c", " skills/a bad-name", strings.Repeat("x", 65)+" skills/b bad-name")
	})
}

func TestTop(t *testing.T) {
	t.Run("a one-skill repository", func(t *testing.T) {
		check(t, fstest.MapFS{"SKILL.md": skill("herdr"), "skills/other/SKILL.md": skill("other")}, "herdr .")
	})
	t.Run("a nameless skill at the top", func(t *testing.T) {
		check(t, fstest.MapFS{"SKILL.md": skill(""), "skills/foo/SKILL.md": skill("foo")}, "foo skills/foo", " . nameless")
	})
	t.Run("an internal skill at the top", func(t *testing.T) {
		check(t, fstest.MapFS{
			"SKILL.md":            file("---\nname: dev\ndescription: d\nmetadata:\n  internal: true\n---\n"),
			"skills/foo/SKILL.md": skill("foo"),
		}, "foo skills/foo", "dev . internal")
	})
	t.Run("an invalid skill at the top", func(t *testing.T) {
		check(t, fstest.MapFS{"SKILL.md": file("no frontmatter"), "skills/foo/SKILL.md": skill("foo")}, "foo skills/foo", " . invalid")
	})
}

func TestKnownFolders(t *testing.T) {
	t.Run("the agent folders", func(t *testing.T) {
		want := strings.Fields(".adal/skills/ .agents/skills/ .aider-desk/skills/ .augment/skills/ .autohand/skills/ " +
			".bob/skills/ .claude/skills/ .cline/skills/ .codeartsdoer/skills/ .codebuddy/skills/ .codemaker/skills/ " +
			".codestudio/skills/ .codex/skills/ .commandcode/skills/ .continue/skills/ .cortex/skills/ .crush/skills/ " +
			".devin/skills/ .factory/skills/ .forge/skills/ .github/skills/ .goose/skills/ .grok/skills/ .hermes/skills/ " +
			".iflow/skills/ .inferencesh/skills/ .jazz/skills/ .junie/skills/ .kilo/skills/ .kilocode/skills/ " +
			".kimchi/skills/ .kiro/skills/ .kode/skills/ .lingma/skills/ .mcpjam/skills/ .minimax/skills/ .moxby/skills/ " +
			".mux/skills/ .neovate/skills/ .ona/skills/ .opencode/skills/ .openhands/skills/ .pi/skills/ .pochi/skills/ " +
			".posit/assistant/skills/ .qoder/skills/ .qwen/skills/ .reasonix/skills/ .roo/skills/ .rovodev/skills/ " +
			".tabnine/agent/skills/ .terramind/skills/ .tinycloud/skills/ .trae/skills/ .vibe/skills/ .windsurf/skills/ " +
			".zcode/skills/ .zencoder/skills/ agent/skills/ data/skills/")
		var got []string
		for _, d := range AgentDirs {
			got = append(got, d+"/")
		}
		if !slices.Equal(got, want) || !slices.IsSorted(AgentDirs) {
			t.Errorf("agent folders:\n%q\nwant\n%q", got, want)
		}
		// The search visits them in that order.
		fsys := fstest.MapFS{}
		var order []string
		for i := len(AgentDirs) - 1; i >= 0; i-- {
			fsys[AgentDirs[i]+"/same/SKILL.md"] = skill("same")
		}
		for i, d := range AgentDirs {
			if i == 0 {
				order = append(order, "same "+d+"/same")
				continue
			}
			order = append(order, "same "+d+"/same hidden-by:"+AgentDirs[0]+"/same")
		}
		check(t, fsys, order...)
	})
	t.Run("a skill in an agent folder", func(t *testing.T) {
		check(t, fstest.MapFS{".claude/skills/review/SKILL.md": skill("review")}, "review .claude/skills/review")
	})
	t.Run("the order of skills folders", func(t *testing.T) {
		check(t, fstest.MapFS{
			"skills/.system/a/SKILL.md":       skill("a"),
			"skills/.curated/a/SKILL.md":      skill("a"),
			"skills/.experimental/b/SKILL.md": skill("b"),
			"skills/c/SKILL.md":               skill("c"),
			"c/SKILL.md":                      skill("c"),
		}, "a skills/.curated/a", "b skills/.experimental/b", "c c", "a skills/.system/a hidden-by:skills/.curated/a", "c skills/c hidden-by:c")
	})
	t.Run("a marketplace plugin's skill", func(t *testing.T) {
		check(t, fstest.MapFS{
			".claude-plugin/marketplace.json":        file(`{"plugins": [{"name": "deploy", "source": "./plugins/deploy"}]}`),
			"plugins/deploy/skills/release/SKILL.md": skill("release"),
		}, "release plugins/deploy/skills/release")
	})
	t.Run("a plugin root and a plugin without a source", func(t *testing.T) {
		check(t, fstest.MapFS{
			".claude-plugin/marketplace.json": file(`{"metadata": {"pluginRoot": "./plugins"}, "plugins": [{"name": "a"}, {"name": "b", "source": "./b"}, {"name": "gh", "source": {"source": "github"}}]}`),
			"plugins/skills/one/SKILL.md":     skill("one"),
			"plugins/b/skills/two/SKILL.md":   skill("two"),
		}, "one plugins/skills/one", "two plugins/b/skills/two")
	})
	t.Run("an explicit plugin skill path before the plugin's skills", func(t *testing.T) {
		check(t, fstest.MapFS{
			".claude-plugin/plugin.json": file(`{"name": "kit", "skills": ["./extra/tools/x"]}`),
			"extra/tools/x/SKILL.md":     skill("x"),
			"extra/tools/y/SKILL.md":     skill("y"),
			// Deeper than a plugin folder's one level: not found.
			"extra/tools/deep/z/SKILL.md": skill("z"),
			// skills/ is a known folder too, searched before plugins.
			"skills/x/SKILL.md": skill("x"),
		}, "x skills/x", "y extra/tools/y", "x extra/tools/x hidden-by:skills/x")
	})
	t.Run("plugin paths out of the source", func(t *testing.T) {
		check(t, fstest.MapFS{
			".claude-plugin/marketplace.json": file(`{"plugins": [{"source": "../up"}, {"source": "./a/../../up"}, {"source": "plugins\\w"}, {"source": "./p", "skills": ["../../x/y", "./ok/s"]}]}`),
			"p/ok/s/SKILL.md":                 skill("s"),
			"up/skills/u/SKILL.md":            skill("u"),
		}, "s p/ok/s")
	})
	t.Run("a marketplace that doesn't parse", func(t *testing.T) {
		check(t, fstest.MapFS{
			".claude-plugin/marketplace.json": file(`{"plugins": [`),
			"plugins/x/skills/a/SKILL.md":     skill("a"),
			"skills/b/SKILL.md":               skill("b"),
		}, "b skills/b")
	})
	t.Run("skills.sh.json", func(t *testing.T) {
		check(t, fstest.MapFS{
			"skills.sh.json":               file(`{"paths": ["../other", "./tools/agent", "./", "tools\\x"]}`),
			"tools/agent/a/b/c/SKILL.md":   skill("c"),
			"tools/agent/a/b/c/d/SKILL.md": skill("d"),
		}, "c tools/agent/a/b/c")
	})
	t.Run("skills.sh.json before plugins", func(t *testing.T) {
		check(t, fstest.MapFS{
			"skills.sh.json":             file(`{"paths": ["./pkg"]}`),
			".claude-plugin/plugin.json": file(`{"name": "p"}`),
			"pkg/x/SKILL.md":             skill("x"),
			"skills/y/SKILL.md":          skill("y"),
			".agents/skills/z/SKILL.md":  skill("z"),
		}, "x pkg/x", "y skills/y", "z .agents/skills/z")
	})
}

func TestDepth(t *testing.T) {
	t.Run("a skill hides deeper ones", func(t *testing.T) {
		check(t, fstest.MapFS{"skills/kit/SKILL.md": skill("kit"), "skills/kit/examples/demo/SKILL.md": skill("demo")}, "kit skills/kit")
	})
	t.Run("three levels deep", func(t *testing.T) {
		check(t, fstest.MapFS{"skills/team/infra/deploy/SKILL.md": skill("deploy"), "skills/a/b/c/d/SKILL.md": skill("d")},
			"deploy skills/team/infra/deploy")
	})
	t.Run("the top is one level", func(t *testing.T) {
		check(t, fstest.MapFS{"a/SKILL.md": skill("a"), "b/c/SKILL.md": skill("c")}, "a a")
	})
	t.Run("folders left out", func(t *testing.T) {
		check(t, fstest.MapFS{
			"skills/node_modules/x/SKILL.md": skill("x"),
			"skills/dist/y/SKILL.md":         skill("y"),
			"skills/build/SKILL.md":          skill("build"),
			"skills/ok/SKILL.md":             skill("ok"),
		}, "build skills/build", "ok skills/ok")
	})
	t.Run("byte order", func(t *testing.T) {
		check(t, fstest.MapFS{
			"skills/b/SKILL.md":   skill("same"),
			"skills/B/SKILL.md":   skill("same"),
			"skills/a/z/SKILL.md": skill("same"),
		}, "same skills/B", "same skills/a/z hidden-by:skills/B", "same skills/b hidden-by:skills/B")
	})
}

func TestCandidates(t *testing.T) {
	t.Run("an internal skill", func(t *testing.T) {
		for _, v := range []string{"true", `"true"`, `"1"`, "True"} {
			check(t, fstest.MapFS{
				"skills/dev/SKILL.md": file("---\nname: dev\ndescription: d\nmetadata: {internal: " + v + "}\n---\n"),
				"skills/ok/SKILL.md":  skill("ok"),
			}, "ok skills/ok", "dev skills/dev internal")
		}
		for _, v := range []string{"false", "1", `"yes"`} {
			check(t, fstest.MapFS{"skills/dev/SKILL.md": file("---\nname: dev\ndescription: d\nmetadata: {internal: " + v + "}\n---\n")},
				"dev skills/dev")
		}
	})
	t.Run("an installed copy", func(t *testing.T) {
		check(t, fstest.MapFS{
			"skills-lock.json":                 file(`{"version": 1, "skills": {"Tool_A": {}, "folder-b": {}}}`),
			".agents/skills/a/SKILL.md":        skill("tool-a"),
			".claude/skills/folder-b/SKILL.md": skill("other-name"),
			"skills/tool-a/SKILL.md":           skill("tool-a"),
		}, "tool-a skills/tool-a", "tool-a .agents/skills/a installed", "other-name .claude/skills/folder-b installed")
	})
	t.Run("a lock without a version lists nothing", func(t *testing.T) {
		check(t, fstest.MapFS{
			"skills-lock.json":          file(`{"skills": {"a": {}}}`),
			".agents/skills/a/SKILL.md": skill("a"),
		}, "a .agents/skills/a")
	})
	t.Run("a lock that hides the only known-folder skill", func(t *testing.T) {
		check(t, fstest.MapFS{
			"skills-lock.json":          file(`{"version": 1, "skills": {"a": {}}}`),
			".agents/skills/a/SKILL.md": skill("a"),
			"tools/llm/b/SKILL.md":      skill("b"),
		}, "b tools/llm/b", "a .agents/skills/a installed")
	})
	t.Run("an invalid duplicate", func(t *testing.T) {
		m := check(t, fstest.MapFS{
			"skills/review/SKILL.md":         file("---\nname: review\n---\n"),
			".claude/skills/review/SKILL.md": skill("review"),
		}, "review .claude/skills/review", "review skills/review invalid")
		if m.Lookup("review").Dir != ".claude/skills/review" || m.Unnamed("review") == nil || len(m.Hidden("review")) != 0 {
			t.Errorf("lookup: %+v", m.Lookup("review"))
		}
	})
	t.Run("copies for several agents", func(t *testing.T) {
		m := check(t, fstest.MapFS{
			".agents/skills/impeccable/SKILL.md": skill("impeccable"),
			".claude/skills/impeccable/SKILL.md": skill("impeccable"),
		}, "impeccable .agents/skills/impeccable", "impeccable .claude/skills/impeccable hidden-by:.agents/skills/impeccable")
		if m.Lookup("impeccable").Dir != ".agents/skills/impeccable" {
			t.Error("wrong winner")
		}
	})
	t.Run("names compared as the name rule writes them", func(t *testing.T) {
		check(t, fstest.MapFS{"skills/a/SKILL.md": skill("Deploy Tool"), "skills/b/SKILL.md": skill("deploy_tool")},
			"deploy-tool skills/a", "deploy-tool skills/b hidden-by:skills/a")
	})
	t.Run("a SKILL.md that isn't a file", func(t *testing.T) {
		check(t, fstest.MapFS{"skills/a/SKILL.md/x": file("x"), "skills/b/SKILL.md": skill("b")}, "b skills/b")
	})
	t.Run("a SKILL.md over the size limit", func(t *testing.T) {
		big := strings.Repeat("x", config.MaxFileBytes)
		check(t, fstest.MapFS{"skills/a/SKILL.md": file("---\nname: a\ndescription: d\n---\n" + big), "skills/b/SKILL.md": skill("b")},
			"b skills/b", "a skills/a invalid")
	})
}

func TestFallback(t *testing.T) {
	t.Run("the fallback", func(t *testing.T) {
		check(t, fstest.MapFS{
			"tools/llm/research/SKILL.md":       skill("research"),
			"tools/llm/research/inner/SKILL.md": skill("inner"),
			"a/b/c/d/e/SKILL.md":                skill("five"),
			"a/b/c/d/e/f/SKILL.md":              skill("six"),
			"node_modules/x/SKILL.md":           skill("x"),
		}, "five a/b/c/d/e", "inner tools/llm/research/inner", "research tools/llm/research")
	})
	t.Run("no fallback when a known folder has a skill", func(t *testing.T) {
		m := check(t, fstest.MapFS{"skills/a/SKILL.md": skill("a"), "tools/llm/research/SKILL.md": skill("Research")},
			"a skills/a")
		if m.Lookup("research") != nil || m.Unnamed("research") == nil {
			t.Errorf("beyond the search: %+v", m.Diagnostics)
		}
		limited := Search(fstest.MapFS{"skills/a/SKILL.md": skill("a"), "tools/llm/research/SKILL.md": skill("Research")}, Options{MaxEntries: 1000})
		if len(limited.Skills) != 1 || len(limited.Diagnostics) != 0 {
			t.Errorf("a search with limits looks beyond it: %+v", limited)
		}
	})
	t.Run("candidates seen before are not repeated", func(t *testing.T) {
		check(t, fstest.MapFS{"skills/a/SKILL.md": skill("internal-a"), "skills/a/x": file(""),
			"skills/internal/SKILL.md": file("---\nname: i\ndescription: d\nmetadata: {internal: true}\n---\n"),
			"deep/x/y/z/SKILL.md":      skill("z")},
			"internal-a skills/a", "i skills/internal internal")
	})
	t.Run("the fallback after only internal skills", func(t *testing.T) {
		check(t, fstest.MapFS{
			"skills/internal/SKILL.md": file("---\nname: i\ndescription: d\nmetadata: {internal: true}\n---\n"),
			"deep/x/y/z/SKILL.md":      skill("z"),
		}, "z deep/x/y/z", "i skills/internal internal")
	})
}

func TestLimits(t *testing.T) {
	fsys := fstest.MapFS{}
	for i := range 50 {
		fsys[fmt.Sprintf("skills/s%02d/SKILL.md", i)] = skill(fmt.Sprintf("s%02d", i))
	}
	if m := Search(fsys, Options{MaxEntries: 40}); m.Failed() == "" || len(m.Skills) != 0 {
		t.Errorf("over the entries: %+v", m.Failed())
	}
	if m := Search(fsys, Options{MaxBytes: 200}); m.Failed() == "" || len(m.Skills) != 0 {
		t.Errorf("over the bytes: %+v", m.Failed())
	}
	if m := Search(fsys, Options{MaxEntries: 1000, MaxBytes: 1 << 20}); m.Failed() != "" || len(m.Skills) != 50 {
		t.Errorf("within the limits: %s, %d skills", m.Failed(), len(m.Skills))
	}
}

func TestDeclaredSkillsHaveNoSearchLimits(t *testing.T) {
	fsys := fstest.MapFS{"ctxtra-source.yaml": file("schema: ctxtra/source/v1\nskills:\n  big: big\n  small: small\n"),
		"big/SKILL.md": file("---\nname: big\ndescription: d\n---\n" + strings.Repeat("x", 4000)), "small/SKILL.md": skill("small")}
	m := Search(fsys, Options{MaxEntries: 1, MaxBytes: 1000})
	if m.Failed() != "" || m.Lookup("small") == nil || m.Lookup("big") == nil {
		t.Errorf("declared skills over the search's limits: %+v", m)
	}
	if m.Lookup("small").Description != "" {
		t.Errorf("read past the bytes limit: %+v", m.Lookup("small"))
	}
}

func TestClose(t *testing.T) {
	m := Search(fstest.MapFS{
		"skills/orca-cli/SKILL.md":  skill("orca-cli"),
		"skills/orca/SKILL.md":      skill("orca"),
		"skills/unrelated/SKILL.md": skill("unrelated"),
	}, Options{})
	if got := m.Close("orca-clii"); !slices.Equal(got, []string{"orca-cli", "orca"}) {
		t.Errorf("close to orca-clii: %q", got)
	}
	if got := m.Close("orca-legacy"); !slices.Equal(got, []string{"orca"}) {
		t.Errorf("close to orca-legacy: %q", got)
	}
	if got := m.Close("orca" + strings.Repeat("x", 200)); got != nil {
		t.Errorf("close to a long name: %q", got)
	}
}

func TestEdgeCases(t *testing.T) {
	t.Run("an alias doesn't hide internal", func(t *testing.T) {
		check(t, fstest.MapFS{
			"SKILL.md":            file("---\nname: dev\ndescription: d\nflag: &hidden true\nmetadata: {internal: *hidden}\n---\n"),
			"skills/foo/SKILL.md": skill("foo"),
		}, "foo skills/foo", "dev . internal")
	})
	t.Run("a skills key that is there twice", func(t *testing.T) {
		m := check(t, fstest.MapFS{
			"ctxtra-source.yaml":    file("schema: ctxtra/source/v1\nskills: {}\nskills: {}\n"),
			"skills/other/SKILL.md": skill("other"),
		})
		if !m.Declared || len(warnings(m)) == 0 {
			t.Errorf("declared %v, warnings %q", m.Declared, warnings(m))
		}
	})
	t.Run("errors of the skills key are kept", func(t *testing.T) {
		for _, body := range []string{"skills: [skills/other]\n", "skills:\n  a: skills/other\n  a: skills/other\n"} {
			m := check(t, fstest.MapFS{"ctxtra-source.yaml": file("schema: ctxtra/source/v1\n" + body), "skills/other/SKILL.md": skill("other")})
			if len(warnings(m)) == 0 {
				t.Errorf("%q: no warnings", body)
			}
		}
	})
	t.Run("a declared skill a session would refuse", func(t *testing.T) {
		m := check(t, fstest.MapFS{
			"ctxtra-source.yaml":     file("schema: ctxtra/source/v1\nskills:\n  deploy: skills/deploy\n"),
			"skills/deploy/SKILL.md": file("---\nname: deploy\n---\n"),
		}, "deploy  invalid")
		if m.Lookup("deploy") != nil || len(warnings(m)) != 1 {
			t.Errorf("lookup %v, warnings %q", m.Lookup("deploy"), warnings(m))
		}
	})
	t.Run("names count as written on a disk that ignores case", func(t *testing.T) {
		fsys := foldFS{fstest.MapFS{"Skills/a/SKILL.md": skill("a"), "tools/b/SKILL.md": skill("b")}}
		if got := summary(Search(fsys, Options{})); !slices.Equal(got, []string{"a skills/a"}) {
			t.Fatalf("the fake disk doesn't ignore case: %q", got)
		}
		got := summary(Search(CaseExact(fsys), Options{}))
		if want := []string{"a Skills/a", "b tools/b"}; !slices.Equal(got, want) {
			t.Errorf("skills %q, want %q", got, want)
		}
	})
}

// foldFS is a disk that ignores case: a name opens the entry whose name is
// the same but for case.
type foldFS struct{ m fstest.MapFS }

func (f foldFS) real(name string) string {
	if name == "." {
		return name
	}
	dir := "."
	for part := range strings.SplitSeq(name, "/") {
		entries, err := fs.ReadDir(f.m, dir)
		if err != nil {
			return name
		}
		next := ""
		for _, e := range entries {
			if strings.EqualFold(e.Name(), part) {
				next = e.Name()
			}
		}
		if next == "" {
			return name
		}
		dir = path.Join(dir, next)
	}
	return dir
}

func (f foldFS) Open(name string) (fs.File, error) { return f.m.Open(f.real(name)) }
