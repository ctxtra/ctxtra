package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ctxtra/ctxtra/internal/testenv"
	"github.com/ctxtra/ctxtra/internal/tui"
)

// browseItem is the item of Browse with ref and kind k.
func browseItem(t *testing.T, d *tui.BrowseData, k tui.EntryKind, ref string) tui.BrowseItem {
	t.Helper()
	for _, it := range d.Items {
		if it.Kind == k && it.Ref == ref {
			return it
		}
	}
	t.Fatalf("no item %s", ref)
	return tui.BrowseItem{}
}

// Browse lists a source's collections, skills, servers, repo sets and
// .md files, with their titles and the bindings that use them; the
// repository's own files are marked. An item added to a binding goes at
// the end of the binding's list.
func TestTUIBrowse(t *testing.T) {
	h := testenv.Home(t)
	for f, text := range map[string]string{
		"kit/a.md":               "---\ntitle: x\n---\n```\n# not a heading\n```\n## Style of the kit ##\n",
		"kit/b.md":               "no heading",
		"README.md":              "# Team",
		".github/pr.md":          "# PR",
		"skills/deploy/SKILL.md": "---\nname: deploy\ndescription: Deploy a service.\n---\nSteps.\n",
		"ctxtra-source.yaml": "schema: ctxtra/source/v1\ncollections:\n  essentials: {instructions: ['kit/*.md'], skills: [deploy]}\n" +
			"mcp-servers:\n  build: {command: [build-mcp, --stdio], notes: Builds the services.}\n" +
			"repo-sets:\n  services: [github.com/acme/svc-*]\n",
	} {
		testenv.Write(t, filepath.Join(h, "team", filepath.FromSlash(f)), text)
	}
	conf := testenv.Config(t, h, `schema: ctxtra/config/v1
check-releases: false
sources:
  team: {dir: ~/team}
  gone: {dir: ~/gone}
bindings:
  - name: kit
    location:
      repo-sets: ['team:services']
    instructions: ['team:kit/*.md']
  - name: all
    collections: ['team:essentials']
  - {name: flow, instructions: [~/x.md]}
`)
	b := tuiBackend{dir: t.TempDir()}
	d, err := b.Browse(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range d.Items {
		if it.Source.String() != "team" {
			t.Errorf("an item of %s, a source not on this machine", it.Source)
		}
	}
	a := browseItem(t, d, tui.Instruction, "team:kit/a.md")
	if a.Title.String() != "Style of the kit" || linesText(a.UsedBy) != "kit, all" || a.Hidden {
		t.Errorf("kit/a.md: %+v", a)
	}
	if it := browseItem(t, d, tui.Instruction, "team:kit/b.md"); !it.Title.Empty() {
		t.Errorf("kit/b.md has the title %q", it.Title)
	}
	if !browseItem(t, d, tui.Instruction, "team:README.md").Hidden || !browseItem(t, d, tui.Instruction, "team:.github/pr.md").Hidden {
		t.Error("the repository's own files aren't hidden")
	}
	if it := browseItem(t, d, tui.Instruction, "team:skills/deploy/SKILL.md"); it.Hidden {
		t.Error("a SKILL.md is hidden")
	}
	sk := browseItem(t, d, tui.Skill, "team:deploy")
	if sk.Title.String() != "Deploy a service." || sk.Path.String() != "skills/deploy" || linesText(sk.UsedBy) != "all" {
		t.Errorf("deploy: %+v", sk)
	}
	if c := browseItem(t, d, tui.Collection, "team:essentials"); c.About.String() != "adds 2 files and 1 skill" || linesText(c.UsedBy) != "all" {
		t.Errorf("essentials: %+v", c)
	}
	srv := browseItem(t, d, tui.Server, "team:build")
	if srv.Title.String() != "Builds the services." || srv.About.String() != "local · build-mcp --stdio" || srv.Unapproved || len(srv.UsedBy) != 0 {
		t.Errorf("build: %+v", srv)
	}
	if rs := browseItem(t, d, tui.RepoSet, "team:services"); rs.About.String() != "github.com/acme/svc-*" || linesText(rs.UsedBy) != "kit" {
		t.Errorf("services: %+v", rs)
	}

	file, err := b.BrowseFile(context.Background(), sk)
	if err != nil || !strings.Contains(strings.Join(file.Text.Lines(), "\n"), "Steps.") {
		t.Errorf("SKILL.md: %+v, %v", file, err)
	}

	if err := b.AddToBinding(context.Background(), "kit", srv); err != nil {
		t.Fatal(err)
	}
	if err := b.AddToBinding(context.Background(), "kit", srv); err == nil || !strings.Contains(err.Error(), "already has team:build") {
		t.Errorf("a second add: %v", err)
	}
	if err := b.AddToBinding(context.Background(), "flow", sk); err == nil {
		t.Error("an add to a binding in flow style")
	}
	data, err := os.ReadFile(conf)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "    instructions: ['team:kit/*.md']\n    mcp-servers:\n      - team:build\n  - name: all") {
		t.Errorf("config after the add:\n%s", data)
	}
}

func linesText(ls []tui.Line) string {
	var out []string
	for _, l := range ls {
		out = append(out, l.String())
	}
	return strings.Join(out, ", ")
}

func TestFirstHeading(t *testing.T) {
	for in, want := range map[string]string{
		"# Title":                    "Title",
		"intro\n\n### Deep ###\n":    "Deep",
		"#hashtag\n# Real":           "Real",
		"---\n# in front\n---\n# Up": "Up",
		"```\n# code\n```\n":         "",
		"####### seven":              "",
	} {
		if got := firstHeading([]byte(in)); got != want {
			t.Errorf("firstHeading(%q) = %q, want %q", in, got, want)
		}
	}
}
