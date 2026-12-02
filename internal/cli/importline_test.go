package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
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
	p := &importPlan{Line: []string{"npx", "skills", "add", "acme/skills"}, Source: "acme-skills", Commit: strings.Repeat("a", 40)}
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
