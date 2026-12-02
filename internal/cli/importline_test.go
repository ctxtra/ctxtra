package cli

import (
	"slices"
	"testing"

	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/resolve"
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

// A new source's name may be in the config already, also through
// collections and declared skills: those bindings start using it.
func TestImportNaming(t *testing.T) {
	cfg := config.Parse([]byte(`schema: ctxtra/config/v1
skills:
  dep: 'gone:skills/dep'
collections:
  inner:
    skills: ['gone:*']
  outer:
    collections: [inner]
  plain:
    instructions: [notes.md]
bindings:
  - {name: direct, skill-dirs: ['gone:skills/x']}
  - {name: nested, collections: [outer]}
  - {name: alias, skills: [dep]}
  - {name: other, collections: [plain]}
  - {name: excluded, collections: ['!outer', plain]}
`), config.Options{})
	im := &lineImport{srcName: "gone", env: &resolve.Env{Config: cfg}}
	if got, want := im.naming(), []string{"direct", "nested", "alias"}; !slices.Equal(got, want) {
		t.Errorf("naming: %v, want %v", got, want)
	}
}
