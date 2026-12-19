package config

import (
	"strings"
	"testing"
)

// removeSource is the config text after removing source name, and the
// uses that went.
func removeSource(t *testing.T, data, name string) (string, *SourceUses) {
	t.Helper()
	u := Parse([]byte(data), Options{Agents: agents}).SourceUses(name)
	e := editor(t, data)
	if err := u.Remove(e); err != nil {
		t.Fatalf("remove: %v", err)
	}
	c := check(t, e)
	for _, err := range c.Errors {
		t.Errorf("error after the remove: %v", err)
	}
	return string(e.Bytes()), u
}

// usesText is u as one line a part, for comparing.
func usesText(u *SourceUses) string {
	var b strings.Builder
	for _, p := range u.Parts {
		b.WriteString(p.Section.Kind() + " " + p.Name)
		if p.Gone {
			b.WriteString(": goes, " + p.Why)
		}
		for _, e := range p.Entries {
			b.WriteString(" | " + e.Key + " " + e.Text)
		}
		b.WriteString("\n")
	}
	return b.String()
}

const usesConfig = `schema: ctxtra/config/v1
sources:
  team: {repo: 'https://github.com/acme/team', branch: main}
  other: {dir: ~/other}
skills:
  review: team:skills/review
  mine: ./skills/mine
mcp-servers:
  jira_local: {use: 'team:jira'}
  git: {command: [git-mcp]}
collections:
  # Only the team's kit.
  kit:
    collections: ['team:kit']
  wrap:
    collections: [kit]
  mixed:
    instructions: [team:a.md, other:b.md]
bindings:
  # Keeps its other entries.
  - name: keep
    location:
      dirs: ['~/dev/**']
    instructions:
      - team:a.md   # the team's notes
      - other:b.md
      - '!team:c.md'
    skills: [review, mine, 'team:*']
    mcp-servers: [jira_local, git]

  - name: only-team
    instructions: [team:a.md]
    skills: [review]

  - name: through-kit
    collections: [wrap]

  - name: through-mixed
    collections: [mixed]

  - name: in-set
    location:
      repo-sets: ['team:go']
    instructions: [~/notes.md]

  - name: in-two-sets
    location:
      repo-sets: ['team:go', 'other:go']
    instructions: [~/notes.md]

  - name: work-or-set
    location:
      dirs: ['~/work/**']
      repos: ['!github.com/acme/old']
      repo-sets: ['team:go']
    instructions: [~/local.md]

  - name: not-in-set
    location:
      dirs: ['~/dev/**']
      repo-sets: ['!team:go']
    instructions: [~/notes.md]

  - name: excludes
    collections: ['team:kit']
    instructions: [~/notes.md, '!team:c.md']
    skills: ['!team:x', '!other:y']

  - name: untouched
    instructions: [other:b.md, '~/notes.md']
`

func TestSourceUses(t *testing.T) {
	got, u := removeSource(t, usesConfig, "team")
	want := `skill review: goes, its folder is team:skills/review
MCP server jira_local: goes, it is team:jira
collection kit: goes, nothing else is left in it
collection wrap: goes, nothing else is left in it
collection mixed | instructions team:a.md
binding keep | instructions team:a.md | instructions !team:c.md | skills review | skills team:* | mcp-servers jira_local
binding only-team: goes, nothing else is left in it
binding through-kit: goes, nothing else is left in it
binding in-set: goes, it applies only in team:go
binding in-two-sets | location.repo-sets team:go
binding work-or-set | location.repo-sets team:go | location.repos !github.com/acme/old
binding not-in-set | location.repo-sets !team:go
binding excludes | collections team:kit | instructions !team:c.md | skills !team:x | skills !other:y
`
	if s := usesText(u); s != want {
		t.Errorf("uses:\n%s\nwant:\n%s", s, want)
	}
	if b := strings.Join(u.Bindings, ","); b != "keep,only-team,through-kit,through-mixed,in-set,in-two-sets,work-or-set,not-in-set,excludes" {
		t.Errorf("bindings %s", b)
	}
	wantText := `schema: ctxtra/config/v1
sources:
  other: {dir: ~/other}
skills:
  mine: ./skills/mine
mcp-servers:
  git: {command: [git-mcp]}
collections:
  mixed:
    instructions: [other:b.md]
bindings:
  # Keeps its other entries.
  - name: keep
    location:
      dirs: ['~/dev/**']
    instructions:
      - other:b.md
    skills: [mine]
    mcp-servers: [git]

  - name: through-mixed
    collections: [mixed]

  - name: in-two-sets
    location:
      repo-sets: ['other:go']
    instructions: [~/notes.md]

  - name: work-or-set
    location:
      dirs: ['~/work/**']
    instructions: [~/local.md]

  - name: not-in-set
    location:
      dirs: ['~/dev/**']
    instructions: [~/notes.md]

  - name: excludes
    instructions: [~/notes.md]

  - name: untouched
    instructions: [other:b.md, '~/notes.md']
`
	if got != wantText {
		t.Errorf("config:\n%s\nwant:\n%s", got, wantText)
	}
}

// A source that nothing names takes out only itself.
func TestSourceUsesNone(t *testing.T) {
	data := strings.Replace(usesConfig, "  other: {dir: ~/other}\n", "  other: {dir: ~/other}\n  lone: {dir: ~/lone}\n", 1)
	got, u := removeSource(t, data, "lone")
	if len(u.Parts) > 0 || len(u.Bindings) > 0 {
		t.Errorf("uses %+v", u)
	}
	if got != usesConfig {
		t.Errorf("config:\n%s", got)
	}
}

// A source that the config doesn't have but still names loses the same
// parts, and the sources stay as they are.
func TestSourceUsesMissing(t *testing.T) {
	want, wantUses := removeSource(t, usesConfig, "team")
	data := strings.Replace(usesConfig, "  team: {repo: 'https://github.com/acme/team', branch: main}\n", "", 1)
	c := Parse([]byte(data), Options{Agents: agents})
	if got := strings.Join(c.MissingSources(), ","); got != "team" {
		t.Errorf("missing sources %q", got)
	}
	got, u := removeSource(t, data, "team")
	if !u.Missing {
		t.Error("not missing")
	}
	if usesText(u) != usesText(wantUses) {
		t.Errorf("uses:\n%s\nwant:\n%s", usesText(u), usesText(wantUses))
	}
	if got != want {
		t.Errorf("config:\n%s\nwant:\n%s", got, want)
	}
}

func TestMissingSources(t *testing.T) {
	data := `schema: ctxtra/config/v1
sources:
  here: {dir: ~/here}
skills:
  s: zeta:skills/s
mcp-servers:
  m: {use: 'beta:m'}
collections:
  k:
    instructions: [here:a.md, alpha:a.md]
bindings:
  - name: b
    location:
      repo-sets: ['!gamma:go']
    instructions: [':colon.md', 'bad name:x.md', alpha:b.md]
`
	c := Parse([]byte(data), Options{Agents: agents})
	if got := strings.Join(c.MissingSources(), ","); got != "alpha,beta,gamma,zeta" {
		t.Errorf("missing sources %q", got)
	}
}

// A name that can't be a source's names nothing, also not the MCP servers
// that use no source.
func TestSourceUsesBadName(t *testing.T) {
	c := Parse([]byte(usesConfig), Options{Agents: agents})
	for _, name := range []string{"", "bad name"} {
		if u := c.SourceUses(name); len(u.Parts) > 0 || len(u.Bindings) > 0 || !u.Missing {
			t.Errorf("%q: uses %+v", name, u)
		}
	}
}

func TestRemoveItems(t *testing.T) {
	for _, tc := range []struct {
		name, data, want string
		path             []string
		texts            []string
	}{
		{"block list keeps comments", "bindings:\n  - name: a\n    instructions:\n      # first\n      - x.md\n      # second\n      - y.md # why\n",
			"bindings:\n  - name: a\n    instructions:\n      # first\n      - x.md\n", []string{"instructions"}, []string{"y.md"}},
		{"flow list", "bindings:\n  - name: a\n    instructions: [x.md, 'y.md', z.md] # c\n",
			"bindings:\n  - name: a\n    instructions: [x.md, z.md] # c\n", []string{"instructions"}, []string{"y.md"}},
		{"flow binding", "bindings:\n  - {name: a, instructions: [x.md, y.md], skills: [s]}\n",
			"bindings:\n  - {name: a, instructions: [x.md], skills: [s]}\n", []string{"instructions"}, []string{"y.md"}},
		{"last item takes its key", "bindings:\n  - name: a\n    instructions: [x.md]\n    skills: [s]\n",
			"bindings:\n  - name: a\n    skills: [s]\n", []string{"instructions"}, []string{"x.md"}},
		{"last key of a nested map takes the map", "bindings:\n  - name: a\n    location:\n      repo-sets:\n        - s:go\n    skills: [s]\n",
			"bindings:\n  - name: a\n    skills: [s]\n", []string{"location", "repo-sets"}, []string{"s:go"}},
		{"every copy", "collections:\n  c:\n    skills: [a, b, a]\n",
			"collections:\n  c:\n    skills: [b]\n", []string{"skills"}, []string{"a"}},
		{"multi-line flow list is written again", "bindings:\n  - name: a\n    instructions: [x.md,\n      y.md]\n",
			"bindings:\n  - name: a\n    instructions: [x.md]\n", []string{"instructions"}, []string{"y.md"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			const head = "schema: ctxtra/config/v1\n"
			e := editor(t, head+tc.data)
			s, name := Bindings, "a"
			if strings.HasPrefix(tc.data, "collections") {
				s, name = Collections, "c"
			}
			if err := e.RemoveItems(s, name, tc.path, tc.texts); err != nil {
				t.Fatal(err)
			}
			if got := strings.TrimPrefix(string(e.Bytes()), head); got != tc.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tc.want)
			}
		})
	}
}
