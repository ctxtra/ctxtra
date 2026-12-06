package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/importline"
	"github.com/ctxtra/ctxtra/internal/skillmap"
	"github.com/ctxtra/ctxtra/internal/source"
	"github.com/ctxtra/ctxtra/internal/state"
	"github.com/ctxtra/ctxtra/internal/testenv"
	"github.com/ctxtra/ctxtra/internal/update"
)

func TestImportInventorySharesTraversalBudget(t *testing.T) {
	h := testenv.Home(t)
	repo := testenv.Repo(t, filepath.Join(h, "repo"), "")
	for i := range 100 {
		testenv.Write(t, filepath.Join(repo, "common", fmt.Sprintf("file-%03d.md", i)), "supporting text")
	}
	for _, dir := range []string{"first", "second"} {
		testenv.Skill(t, filepath.Join(repo, dir), "name: "+dir+"\ndescription: A skill.")
		for i := range 60 {
			if err := os.Symlink("../common", filepath.Join(repo, dir, fmt.Sprintf("link-%02d", i))); err != nil {
				t.Fatal(err)
			}
		}
	}
	testenv.Run(t, repo, "git", "add", "-A")
	testenv.Run(t, repo, "git", "commit", "-qm", "add skills")
	r := source.Open(repo)
	ctx := context.Background()
	id, err := r.FetchBranch(ctx, "main")
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := r.Snapshot(ctx, id, "")
	if err != nil {
		t.Fatal(err)
	}
	im := &lineImport{snap: snapshot, selected: []importline.Skill{{Dir: "first"}}}
	if err := im.collectInventory(); err != nil || len(im.inventory["first"].Files) != 6001 {
		t.Fatalf("first skill inventory: %d files, %v", len(im.inventory["first"].Files), err)
	}
	im.selected = append(im.selected, importline.Skill{Dir: "second"})
	if err := im.collectInventory(); err == nil || !strings.Contains(err.Error(), "more than 10000 folder entries") {
		t.Fatalf("aggregate inventory limit: %v", err)
	}
}

// A binding has the import's skills when its entries select their folders,
// by name, pattern or folder. A binding with an exclusion doesn't count:
// the exclusion may leave them out.
func TestSourceFoldersCovers(t *testing.T) {
	skill := func(name string) *fstest.MapFile {
		return &fstest.MapFile{Data: []byte("---\nname: " + name + "\ndescription: d\n---\n")}
	}
	fsys := fstest.MapFS{
		"skills/x/SKILL.md": skill("x"),
		"skills/y/SKILL.md": skill("y"),
		"other/x/SKILL.md":  skill("x"),
	}
	f := &sourceFolders{fsys: fsys, m: skillmap.Search(fsys, skillmap.Options{}), src: "src"}
	entry := func(text string) config.Entry {
		e := config.Entry{Text: text, Not: text[0] == '!'}
		src, value, _ := strings.Cut(strings.TrimPrefix(text, "!"), ":")
		e.InSource, e.Source, e.Value = true, src, value
		return e
	}
	for _, c := range []struct {
		skills, dirs []string
		want         bool
	}{
		{[]string{"src:x"}, nil, true},
		{[]string{"src:x", "src:y"}, nil, true},
		{[]string{"src:*"}, nil, true},
		{[]string{"src:?"}, nil, true},
		{nil, []string{"src:skills/x"}, true},
		{nil, []string{"src:skills"}, true},
		{nil, []string{"src:skills/*"}, true},
		{[]string{"src:y"}, nil, false},
		{[]string{"other:x"}, nil, false},
		{nil, []string{"src:other/x"}, false},
		{[]string{"src:x", "!src:x"}, nil, false},
		{[]string{"src:*", "!src:y"}, nil, false},
	} {
		b := &config.Binding{}
		for _, s := range c.skills {
			b.Skills = append(b.Skills, entry(s))
		}
		for _, s := range c.dirs {
			b.SkillDirs = append(b.SkillDirs, entry(s))
		}
		if got := f.covers(b, []string{"skills/x"}); got != c.want {
			t.Errorf("%v %v: %v, want %v", c.skills, c.dirs, got, c.want)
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
	if strings.Contains(string(saved), "already_added") {
		t.Fatal("a new binding choice must keep the original saved plan format")
	}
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
		"data.choices[].already_added",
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

// A saved plan's fetch is the new source's first update check, at the time
// the plan fetched: applied an hour or more later, the next check is due at
// once, and the branch's new commits are found then.
func TestSavedPlanRecordsItsFetch(t *testing.T) {
	h := testenv.Home(t)
	url, dir := teamRepo(t, h, "skills.git", map[string]string{"skills/review/SKILL.md": "---\nname: review\ndescription: R.\n---\nR.\n"})
	testenv.Config(t, h, "schema: ctxtra/config/v1\ncheck-releases: false\n")
	code, out, errOut := run("import", "--dry-run", "--json", "npx", "skills", "add", url, "--skill", "review")
	if code != 0 {
		t.Fatalf("plan: %s%s", out, errOut)
	}
	var res struct {
		Data struct{ Plan string }
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatal(err)
	}
	p, err := loadPlan(res.Data.Plan)
	if err != nil {
		t.Fatal(err)
	}
	if p.Head != p.Commit || p.Fetched.IsZero() {
		t.Fatalf("the plan's fetch: head %q at %v, commit %q", p.Head, p.Fetched, p.Commit)
	}
	p.Fetched = p.Fetched.Add(-2 * time.Hour)
	if err := p.save(); err != nil {
		t.Fatal(err)
	}
	testenv.Write(t, filepath.Join(dir, "skills/review/new.md"), "new")
	commitAll(t, dir)
	if code, out, errOut := run("import", "--plan", p.ID, "--bind", "everywhere"); code != 0 {
		t.Fatalf("apply: %s%s", out, errOut)
	}
	e := state.Load().Get(update.StateKey(&config.Source{Repo: url, Ref: p.Ref}))
	if e.Head != p.Commit || !e.Checked.Equal(p.Fetched) || !e.Attempt.Equal(p.Fetched) || !e.LastCheck.Equal(p.Fetched) {
		t.Fatalf("state: %+v, want head %s checked at %v", e, p.Commit, p.Fetched)
	}
}

// The words that plan again put the picked skills' options before a -- in
// the line, where the installer reads them as options.
func TestAgainWordsBeforeSeparator(t *testing.T) {
	lint, review := importline.Skill{Name: "lint", Dir: "skills/lint"}, importline.Skill{Name: "review", Dir: "skills/review"}
	for _, c := range []struct {
		words    []string
		selected []importline.Skill
		want     string
	}{
		{[]string{"npx", "skills", "add", "--", "acme/example"}, []importline.Skill{lint, review},
			"--name n npx skills add --skill lint --skill review -- acme/example"},
		{[]string{"gh", "skill", "install", "--", "acme/example"}, []importline.Skill{lint, review},
			"--name n gh skill install --all -- acme/example"},
		{[]string{"gh", "skill", "install", "--", "acme/example"}, []importline.Skill{lint},
			"--name n gh skill install -- acme/example lint"},
	} {
		parse := importline.ParseNpx
		if c.words[0] == "gh" {
			parse = importline.ParseGh
		}
		l, err := parse(c.words[1:], importOwnFlags)
		if err != nil {
			t.Fatal(err)
		}
		im := &lineImport{o: importOpts{name: "n"}, words: c.words, line: l, picked: true,
			found: []importline.Skill{lint, review}, selected: c.selected}
		w := im.againWords()
		if got := strings.Join(w, " "); got != c.want {
			t.Errorf("%q, want %q", got, c.want)
			continue
		}
		again, err := parse(w[3:], importOwnFlags)
		if err != nil {
			t.Errorf("%v: %v", w, err)
			continue
		}
		if len(again.Skills) == 0 && !again.All {
			t.Errorf("%v selects no skill", w)
		}
	}
}
