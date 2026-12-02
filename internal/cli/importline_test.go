package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/testenv"
)

// A binding with an exclusion doesn't count as having the skills: the
// exclusion may leave them out.
func TestImportEntriesIn(t *testing.T) {
	e := importEntries{skills: []string{"src:x"}}
	entry := func(text string) config.Entry {
		return config.Entry{Text: text, Not: text[0] == '!'}
	}
	for _, c := range []struct {
		skills []string
		want   bool
	}{
		{[]string{"src:x"}, true},
		{[]string{"src:x", "src:y"}, true},
		{[]string{"src:y"}, false},
		{[]string{"src:x", "!src:x"}, false},
		{[]string{"src:*", "!src:z"}, false},
	} {
		b := &config.Binding{}
		for _, s := range c.skills {
			b.Skills = append(b.Skills, entry(s))
		}
		if got := e.in(b); got != c.want {
			t.Errorf("%v: %v, want %v", c.skills, got, c.want)
		}
	}
}

func TestPlanSaveLoad(t *testing.T) {
	testenv.Home(t)
	p := &importPlan{Line: []string{"npx", "skills", "add", "acme/skills"}, Source: "acme-skills", Commit: strings.Repeat("a", 40),
		Fetch: "https://github.com/acme/skills", Stored: "https://github.com/acme/skills",
		Skills: []importSkill{{Name: "x", Dir: "skills/x", Entry: "acme-skills:x"}}, SkillsKey: []string{"acme-skills:x"},
		Choices: []planChoice{{importPlace: importPlace{Choice: "everywhere"}, Binding: "acme-skills-abcdef"}}}
	if err := p.save(); err != nil {
		t.Fatal(err)
	}
	if !rePlanID.MatchString(p.ID) || time.Until(p.Expires) > planLife || time.Until(p.Expires) < planLife-time.Minute {
		t.Fatalf("ID %q, expires %v", p.ID, p.Expires)
	}
	path := filepath.Join(planDir(), p.ID+".json")
	if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("plan file: %v %v", info, err)
	}
	got, err := loadPlan(p.ID)
	if err != nil || got.Source != p.Source || got.Commit != p.Commit {
		t.Fatalf("loadPlan: %+v %v", got, err)
	}

	for _, id := range []string{"../plans", "ABCDEF012345", "000000000000"} {
		if _, err := loadPlan(id); err == nil {
			t.Errorf("loadPlan(%q) works", id)
		}
	}

	// A plan whose file was changed is refused: it writes what it says, or
	// skills that it doesn't show.
	saved, _ := os.ReadFile(path)
	for _, change := range []func(q *importPlan){
		func(q *importPlan) { q.SkillsKey = []string{"acme-skills:*"} },
		func(q *importPlan) {
			q.SkillsKey = []string{"acme-skills:*"}
			q.Skills[0].Entry = "acme-skills:*"
		},
		func(q *importPlan) { q.Skills, q.SkillsKey = nil, nil },
	} {
		var q importPlan
		_ = json.Unmarshal(saved, &q)
		change(&q)
		data, _ := json.Marshal(&q)
		testenv.Write(t, path, string(data))
		if _, err := loadPlan(p.ID); err == nil {
			t.Errorf("changed plan %+v loads", q)
		}
	}
	testenv.Write(t, path, string(saved))

	// A plan past its time is refused, and the next save deletes its file.
	p.Expires = time.Now().Add(-time.Hour)
	data, _ := json.Marshal(p)
	testenv.Write(t, path, string(data))
	if _, err := loadPlan(p.ID); err == nil || !strings.Contains(err.Error(), "expired") {
		t.Fatalf("expired plan: %v", err)
	}
	old := time.Now().Add(-2 * planLife)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
	if err := (&importPlan{Source: "other"}).save(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("expired plan kept: %v", err)
	}
}

// The JSON plan has exactly the documented keys: the saved plan's own
// fields, such as a skill's reason or the entries a binding held, stay out.
func TestImportPlanJSONKeys(t *testing.T) {
	p := &importPlan{ID: "a737d395a23d", Expires: time.Now(), Form: "npx", Repository: "https://github.com/acme/skills",
		Ref: config.Ref{Kind: config.Branch, Name: "main"}, Commit: strings.Repeat("a", 40), Date: "2026-11-20",
		Source: "acme-skills", Reused: true, ReusedRepo: "https://github.com/acme/skills", Pinned: true,
		Skills:    []importSkill{{Name: "x", Dir: "skills/x", Entry: "acme-skills:skills/x", ConfigKey: "skill-dirs", Files: []string{"SKILL.md"}, Why: "a reason"}},
		Others:    []planOther{{Name: "y", Dir: "skills/y", Selector: "--skill y"}},
		MoreNames: []string{"y"}, SkillsKey: []string{}, DirsKey: []string{"acme-skills:skills/x"},
		Choices: []planChoice{{importPlace: importPlace{Choice: "everywhere", Label: "Everywhere"}, Binding: "acme",
			Extend: true, HeldSkills: []string{"acme-skills:z"}, HeldDirs: []string{"acme-skills:w"}}},
		Diags: []planDiag{{Severity: "notice", Code: "bound_by_folder", Message: "m", Text: "text of the skill"}},
	}
	var out strings.Builder
	writeJSON(&out, p.data("acme-skills:\n", map[string]string{"everywhere": "- name: acme\n"}), p.diagnostics())
	var doc any
	if err := json.Unmarshal([]byte(out.String()), &doc); err != nil {
		t.Fatal(err)
	}
	var got []string
	var walk func(v any, at string)
	walk = func(v any, at string) {
		switch v := v.(type) {
		case map[string]any:
			for k, x := range v {
				got = append(got, at+k)
				walk(x, at+k+".")
			}
		case []any:
			for _, x := range v {
				walk(x, strings.TrimSuffix(at, ".")+"[].")
			}
		}
	}
	walk(doc, "")
	want := []string{
		"schema_version", "data", "diagnostics",
		"data.plan", "data.expires", "data.form", "data.repository", "data.catalog", "data.source_config",
		"data.version", "data.version.follows", "data.version.ref", "data.version.commit", "data.version.date",
		"data.source", "data.source.name", "data.source.reused",
		"data.skills", "data.skills[].name", "data.skills[].dir", "data.skills[].entry", "data.skills[].config_key",
		"data.skills[].files", "data.skills[].files_cnt",
		"data.other_skills", "data.other_skills[].name", "data.other_skills[].dir", "data.other_skills[].selector",
		"data.choices", "data.choices[].bind", "data.choices[].place", "data.choices[].binding", "data.choices[].config",
		"diagnostics[].severity", "diagnostics[].code", "diagnostics[].message",
	}
	slices.Sort(got)
	got = slices.Compact(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("keys:\n got %q\nwant %q", got, want)
	}
	if strings.Contains(out.String(), "text of the skill") || strings.Contains(out.String(), "a reason") {
		t.Errorf("the JSON plan has text it leaves out:\n%s", out.String())
	}
}
