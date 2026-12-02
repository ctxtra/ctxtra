package importline

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/ctxtra/ctxtra/internal/config"
)

func skill(name string, extra ...string) *fstest.MapFile {
	return &fstest.MapFile{Data: []byte("---\nname: " + name + "\ndescription: d\n" + strings.Join(extra, "") + "---\nbody\n")}
}

func dirs(skills []Skill) []string {
	var out []string
	for _, s := range skills {
		out = append(out, s.Name+"@"+s.Dir)
	}
	return out
}

func TestSelectNpx(t *testing.T) {
	repo := fstest.MapFS{
		"skills/review/SKILL.md":           skill("review"),
		"skills/core-a/SKILL.md":           skill("core-a"),
		"skills/core-b/SKILL.md":           skill("Core B"),
		"skills/hidden/SKILL.md":           skill("hidden", "metadata:\n  internal: true\n"),
		"skills/group/deep/SKILL.md":       skill("deep"),
		"docs/far/away/x/SKILL.md":         skill("far"),
		"plugins/p/skills/plug/SKILL.md":   skill("plug"),
		"node_modules/m/skills/n/SKILL.md": skill("dep"),
		".claude-plugin/marketplace.json":  {Data: []byte(`{"plugins":[{"source":"./plugins/p"}]}`)},
	}
	for _, c := range []struct {
		line            string
		found, selected []string
	}{
		// Several and none named: the user picks.
		{"skills add o/r", []string{"core-a@skills/core-a", "Core B@skills/core-b", "deep@skills/group/deep", "review@skills/review", "plug@plugins/p/skills/plug"}, nil},
		{"skills add o/r --skill review", nil, []string{"review@skills/review"}},
		{"skills add o/r --skill REVIEW", nil, []string{"review@skills/review"}},
		{"skills add o/r --skill core_b", nil, []string{"Core B@skills/core-b"}},
		{"skills add o/r --skill core*", nil, []string{"core-a@skills/core-a", "Core B@skills/core-b"}},
		// A named internal skill is found; a pattern leaves it out.
		{"skills add o/r --skill hidden", nil, []string{"hidden@skills/hidden"}},
		{"skills add o/r --skill h*", nil, nil},
		// A name the shallow search misses: the whole tree is searched.
		{"skills add o/r --skill far", nil, []string{"far@docs/far/away/x"}},
		{"skills add o/r/skills/review", []string{"review@skills/review"}, []string{"review@skills/review"}},
		{"skills add o/r --all", nil, []string{"core-a@skills/core-a", "Core B@skills/core-b", "deep@skills/group/deep", "review@skills/review", "plug@plugins/p/skills/plug"}},
	} {
		l, err := ParseNpx(strings.Fields(c.line), nil)
		if err != nil {
			t.Fatal(err)
		}
		found, selected, err := SelectNpx(repo, l)
		if c.line == "skills add o/r --skill h*" {
			var nf *NotFoundError
			if !errors.As(err, &nf) || nf.Name != "h*" {
				t.Errorf("%s: %v", c.line, err)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", c.line, err)
			continue
		}
		if c.found != nil && !reflect.DeepEqual(dirs(found), c.found) {
			t.Errorf("%s: found %v, want %v", c.line, dirs(found), c.found)
		}
		if !reflect.DeepEqual(dirs(selected), c.selected) {
			t.Errorf("%s: selected %v, want %v", c.line, dirs(selected), c.selected)
		}
	}
	l, _ := ParseNpx(strings.Fields("skills add o/r/nowhere"), nil)
	if _, _, err := SelectNpx(repo, l); !errors.Is(err, ErrNoPath) {
		t.Errorf("missing path: %v", err)
	}
}

// A skill at the top: the search stops there unless a name is missing.
func TestSelectNpxTop(t *testing.T) {
	repo := fstest.MapFS{"SKILL.md": skill("top"), "skills/other/SKILL.md": skill("other")}
	l, _ := ParseNpx(strings.Fields("skills add o/r"), nil)
	found, selected, err := SelectNpx(repo, l)
	if err != nil || !reflect.DeepEqual(dirs(found), []string{"top@."}) || len(selected) != 1 {
		t.Errorf("top: %v %v %v", dirs(found), dirs(selected), err)
	}
	l, _ = ParseNpx(strings.Fields("skills add o/r --skill other"), nil)
	if _, selected, err := SelectNpx(repo, l); err != nil || !reflect.DeepEqual(dirs(selected), []string{"other@skills/other"}) {
		t.Errorf("below top: %v %v", dirs(selected), err)
	}
}

func TestSourceName(t *testing.T) {
	for _, c := range []struct {
		id   string
		ref  config.Ref
		want string
	}{
		{"github.com/vercel-labs/agent-skills", config.Ref{Kind: config.Branch, Name: "main"}, "vercel-labs-agent-skills"},
		{"github.com/acme/skills", config.Ref{Kind: config.Branch, Name: "release/2"}, "acme-skills-release-2"},
		{"github.com/acme/skills", config.Ref{Kind: config.Tag, Name: "v1.2.3"}, "acme-skills-v1.2.3"},
		{"github.com/acme/skills", config.Ref{Kind: config.Rev, Name: "0123456789abcdef0123456789abcdef01234567"}, "acme-skills-0123456"},
		{"gitlab.com/acme/sub/skills", config.Ref{Kind: config.Branch, Name: "main"}, "gitlab.com-acme-sub-skills"},
		{"github.com/Acme/Skills+X", config.Ref{Kind: config.Branch, Name: "main"}, "acme-skills-x"},
	} {
		if got := SourceName(c.id, c.ref, "main"); got != c.want {
			t.Errorf("%s %v: %q, want %q", c.id, c.ref, got, c.want)
		}
	}
}

func TestBindingName(t *testing.T) {
	long := strings.Repeat("a", config.MaxName)
	n := BindingName(long, func(string) bool { return false })
	if len(n) != config.MaxName || config.CheckName(n) != nil || !strings.HasPrefix(n, strings.Repeat("a", 57)+"-") {
		t.Errorf("long: %q", n)
	}
	tries := 0
	n = BindingName("acme-skills", func(string) bool { tries++; return tries < 3 })
	if tries != 3 || len(n) != len("acme-skills-")+6 {
		t.Errorf("taken: %q after %d", n, tries)
	}
}

// Copies installed for an agent and listed in the repository's
// skills-lock.json are left out, as the skills CLI does.
func TestSelectNpxInstalledCopies(t *testing.T) {
	repo := fstest.MapFS{
		"skills/own/SKILL.md":         skill("own"),
		".agents/skills/dep/SKILL.md": skill("dep"),
		"skills-lock.json":            {Data: []byte(`{"version":1,"skills":{"dep":{}}}`)},
	}
	l, _ := ParseNpx(strings.Fields("skills add o/r --all"), nil)
	if found, _, err := SelectNpx(repo, l); err != nil || !reflect.DeepEqual(dirs(found), []string{"own@skills/own"}) {
		t.Errorf("--all: %v %v", dirs(found), err)
	}
	l, _ = ParseNpx(strings.Fields("skills add o/r --skill dep"), nil)
	var nf *NotFoundError
	if _, _, err := SelectNpx(repo, l); !errors.As(err, &nf) {
		t.Errorf("--skill dep: %v", err)
	}
	// Another lock version lists nothing.
	repo["skills-lock.json"] = &fstest.MapFile{Data: []byte(`{"version":3,"skills":{"dep":{}}}`)}
	l, _ = ParseNpx(strings.Fields("skills add o/r --all"), nil)
	if found, _, _ := SelectNpx(repo, l); len(found) != 2 {
		t.Errorf("version 3: %v", dirs(found))
	}
}
