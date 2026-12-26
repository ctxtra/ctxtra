package cli

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/testenv"
	"github.com/ctxtra/ctxtra/internal/tui"
)

// bindingRow is the app's row of binding name.
func bindingRow(t *testing.T, name string) tui.Binding {
	t.Helper()
	for _, r := range (tuiBackend{dir: t.TempDir()}).bindingsData(loadEnv()).Bindings {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("no row for %s", name)
	return tui.Binding{}
}

func itemNames(items []tui.BindingItem) string {
	var out []string
	for _, it := range items {
		s := it.Name.String() + " (" + it.Source.String()
		if !it.Note.Empty() {
			s += ", " + it.Note.String()
		}
		out = append(out, s+")")
	}
	return strings.Join(out, "; ")
}

// Each binding of the app is its text as written and what it adds where
// its conditions hold, wherever the app started: globs and ! entries
// resolved, the sources it uses, its location with its repo sets' entries,
// and its errors.
func TestTUIBindings(t *testing.T) {
	h := testenv.Home(t)
	for _, f := range []string{"kit/a.md", "kit/b.md", "kit/draft.md", "skills/deploy/SKILL.md"} {
		text := "text of " + f
		if strings.HasSuffix(f, "SKILL.md") {
			text = "---\ndescription: Deploy.\n---\nSteps.\n"
		}
		testenv.Write(t, filepath.Join(h, "team", f), text)
	}
	testenv.Write(t, filepath.Join(h, "me.md"), "me")
	testenv.Config(t, h, `schema: ctxtra/config/v1
check-releases: false
sources:
  team: {dir: ~/team}
repo-sets:
  services: [github.com/acme/svc-*, '!github.com/acme/svc-old']
bindings:
  - name: me
    instructions: [~/me.md]
  # The team's kit, in its repositories.
  - name: kit
    location:
      dirs: ['~/work/**', '!~/work/old/**']
      repos: [{repo: github.com/acme/mono, subdirs: ['svc/**', '!svc/legacy/**']}]
      repo-sets: [services]
    profiles: [iam]
    agents: ['!cursor']
    instructions: ['team:kit/*.md', '!team:kit/draft.md', 'team:kit/missing.md']
    skill-dirs: ['team:skills/*']
  - name: broken
    agents: [nope]
    instructions: [~/me.md]
`)
	me := bindingRow(t, "me")
	if strings.Join(me.YAML.Lines(), "\n") != "- name: me\n  instructions: [~/me.md]" || len(me.Where) != 0 || itemNames(me.Files) != "~/me.md ()" ||
		len(me.Sources) != 0 || len(me.Errors) != 0 || me.Broken {
		t.Errorf("me: %+v", me)
	}

	kit := bindingRow(t, "kit")
	if got := strings.Join(kit.YAML.Lines(), "\n"); !strings.HasPrefix(got, "# The team's kit, in its repositories.\n- name: kit\n  location:\n") {
		t.Errorf("kit as written:\n%s", got)
	}
	if got := itemNames(kit.Files); got != "kit/a.md (team); kit/b.md (team)" {
		t.Errorf("kit files: %s", got)
	}
	if got := itemNames(kit.Skills); got != "deploy (team)" {
		t.Errorf("kit skills: %s", got)
	}
	if len(kit.Sources) != 1 || kit.Sources[0].String() != "team" || kit.Broken {
		t.Errorf("kit sources %v, broken %v", kit.Sources, kit.Broken)
	}
	if len(kit.Errors) != 1 || !strings.Contains(kit.Errors[0].String(), "kit/missing.md") {
		t.Errorf("kit errors: %v", kit.Errors)
	}
	var where []string
	for _, r := range kit.Where {
		s := strings.Repeat("  ", r.Depth) + r.Key + " "
		if r.Not {
			s += "!"
		}
		where = append(where, s+r.Text.String())
	}
	want := []string{"folders ~/work/**", "folders !~/work/old/**", "repos github.com/acme/mono", "  repos folder svc/**", "  repos !folder svc/legacy/**",
		"repos repo set services", "  repos github.com/acme/svc-*", "  repos !github.com/acme/svc-old", "profiles iam", "agents !cursor"}
	if strings.Join(where, "\n") != strings.Join(want, "\n") {
		t.Errorf("kit applies:\n%s\nwant:\n%s", strings.Join(where, "\n"), strings.Join(want, "\n"))
	}

	broken := bindingRow(t, "broken")
	if !broken.Broken || len(broken.Errors) == 0 || len(broken.Files)+len(broken.Servers) != 0 {
		t.Errorf("broken: %+v", broken)
	}
}

// The app's remove takes out the binding as shown, and nothing when the
// binding changed since.
func TestTUIRemoveBinding(t *testing.T) {
	h := testenv.Home(t)
	testenv.Write(t, filepath.Join(h, "me.md"), "me")
	const text = "schema: ctxtra/config/v1\ncheck-releases: false\nbindings:\n  - name: me\n    instructions: [~/me.md]\n  - name: other\n    instructions: [~/me.md]\n"
	testenv.Config(t, h, text)
	r := bindingRow(t, "me").Removal
	cfg := paths.ConfigPath()
	testenv.Write(t, cfg, strings.Replace(text, "  - name: me\n", "  - name: me\n    agents: [codex]\n", 1))
	b := tuiBackend{}
	fresh, err := b.RemoveBinding(t.Context(), "me", &r)
	if err != nil || fresh == nil || !strings.Contains(strings.Join(fresh.YAML.Lines(), "\n"), "agents: [codex]") ||
		!strings.Contains(string(mustRead(t, cfg)), "name: me") {
		t.Fatalf("remove of a changed binding: %v, fresh %+v", err, fresh)
	}
	if fresh, err := b.RemoveBinding(t.Context(), "me", fresh); err != nil || fresh != nil {
		t.Fatalf("remove: %v, fresh %+v", err, fresh)
	}
	if got := string(mustRead(t, cfg)); strings.Contains(got, "name: me") || !strings.Contains(got, "name: other") {
		t.Errorf("config after the remove:\n%s", got)
	}
	if _, err := b.RemoveBinding(t.Context(), "me", fresh); err == nil {
		t.Error("removing a binding that is gone has no error")
	}
}

// A binding whose text can't be told apart, as in a flow list, has no YAML
// and can't be removed: the remove never takes out what it didn't show.
func TestTUIBindingInFlowList(t *testing.T) {
	h := testenv.Home(t)
	testenv.Write(t, filepath.Join(h, "me.md"), "me")
	testenv.Config(t, h, "schema: ctxtra/config/v1\ncheck-releases: false\nbindings: [{name: me, instructions: [~/me.md]}]\n")
	me := bindingRow(t, "me")
	if len(me.YAML.Lines()) != 0 || me.NoYAML.Empty() || me.Removal.Token != nil {
		t.Fatalf("me: %+v", me)
	}
	if _, err := (tuiBackend{}).RemoveBinding(t.Context(), "me", &me.Removal); err == nil {
		t.Error("remove of a binding in a flow list has no error")
	}
	if !strings.Contains(string(mustRead(t, paths.ConfigPath())), "name: me") {
		t.Error("the binding was removed")
	}
}

// An error found while resolving that leaves out the whole binding makes it
// broken: it adds nothing. A server that another of its servers hides is a
// warning.
func TestTUIBindingLeftOutAndWarnings(t *testing.T) {
	h := testenv.Home(t)
	testenv.Write(t, filepath.Join(h, "me.md"), "me")
	testenv.Write(t, filepath.Join(h, "iam", "ctxtra-source.yaml"), "schema: ctxtra/source/v1\nmcp-servers:\n  jira:\n    command: [jira-mcp]\n")
	testenv.Config(t, h, `schema: ctxtra/config/v1
check-releases: false
sources:
  iam: {dir: ~/iam}
  off: {dir: ~/not-here}
mcp-servers:
  jira: {command: [jira]}
bindings:
  - name: left-out
    location: {dirs: ['~/**'], repo-sets: ['!missing']}
    instructions: [~/me.md]
  - name: not-here
    location: {dirs: ['~/**'], repo-sets: ['!off:services']}
    instructions: [~/me.md]
  - name: servers
    mcp-servers: [jira, 'iam:jira']
`)
	if r := bindingRow(t, "left-out"); !r.Broken || len(r.Files) != 0 {
		t.Errorf("left-out isn't left out: %+v", r)
	}
	// A ! set of a source that isn't on this machine leaves out the binding
	// without an error of its own.
	if r := bindingRow(t, "not-here"); !r.Broken || len(r.Files) != 0 || !slices.ContainsFunc(r.Errors, func(l tui.Line) bool {
		return strings.Contains(l.String(), "the binding is left out: repo-sets !off:services can't be read")
	}) {
		t.Errorf("not-here isn't left out: %+v", r)
	}
	if r := bindingRow(t, "servers"); len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0].String(), "iam:jira") {
		t.Errorf("servers' warnings: %v", r.Warnings)
	}
}

// Rename changes only the name; a name in use or an invalid one is an
// error and changes nothing.
func TestTUIRenameBinding(t *testing.T) {
	h := testenv.Home(t)
	testenv.Write(t, filepath.Join(h, "me.md"), "me")
	const text = "schema: ctxtra/config/v1\ncheck-releases: false\nbindings:\n  # mine\n  - name: me   # first\n    instructions: [~/me.md]\n  - name: other\n    instructions: [~/me.md]\n"
	testenv.Config(t, h, text)
	b, cfg := tuiBackend{}, paths.ConfigPath()
	for _, to := range []string{"other", "bad name", ""} {
		if err := b.RenameBinding(t.Context(), "me", to); err == nil {
			t.Errorf("rename to %q has no error", to)
		}
	}
	if got := string(mustRead(t, cfg)); got != text {
		t.Fatalf("a failed rename changed the config:\n%s", got)
	}
	if err := b.RenameBinding(t.Context(), "me", "mine"); err != nil {
		t.Fatal(err)
	}
	if got, want := string(mustRead(t, cfg)), strings.Replace(text, "name: me   #", "name: mine   #", 1); got != want {
		t.Errorf("config after the rename:\n%s\nwant:\n%s", got, want)
	}
}

// An edit is written as typed; one with a mistake, a missing file or a
// binding that changed meanwhile writes nothing.
func TestTUIEditBinding(t *testing.T) {
	h := testenv.Home(t)
	testenv.Write(t, filepath.Join(h, "me.md"), "me")
	const text = "schema: ctxtra/config/v1\ncheck-releases: false\nbindings:\n  # mine\n  - name: me   # first\n    instructions: [~/me.md]\n  - name: other\n    instructions: [~/me.md]\n"
	testenv.Config(t, h, text)
	b, cfg := tuiBackend{}, paths.ConfigPath()
	was := bindingRow(t, "me").Edit
	if was == nil || was.Body != "instructions: [~/me.md]\n" {
		t.Fatalf("edit: %+v", was)
	}
	for body, want := range map[string]string{
		"":                                       "empty",
		"instructions: [~/me.md\n":               "line",
		"instructions: [~/missing.md]\n":         "missing.md",
		"instructions: [~/me.md]\nagents: [x]\n": "agent",
		"instruction: [~/me.md]\n":               "instruction",
	} {
		if fresh, err := b.EditBinding(t.Context(), "me", body, was); fresh != nil || err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: fresh %v, error %v, want %q", body, fresh, err, want)
		}
	}
	if got := string(mustRead(t, cfg)); got != text {
		t.Fatalf("a refused edit changed the config:\n%s", got)
	}

	changed := strings.Replace(text, "first\n", "first\n    agents: [codex]\n", 1)
	testenv.Write(t, cfg, changed)
	const body = "# Only here.\nagents: [ cursor ]\ninstructions: [~/me.md]\n"
	fresh, err := b.EditBinding(t.Context(), "me", body, was)
	if err != nil || fresh == nil || fresh.Body != "agents: [codex]\ninstructions: [~/me.md]\n" || string(mustRead(t, cfg)) != changed {
		t.Fatalf("edit of a changed binding: %v, fresh %+v", err, fresh)
	}
	if fresh, err := b.EditBinding(t.Context(), "me", body, fresh); err != nil || fresh != nil {
		t.Fatalf("edit: %v, fresh %+v", err, fresh)
	}
	want := strings.Replace(text, "    instructions: [~/me.md]\n", "    # Only here.\n    agents: [ cursor ]\n    instructions: [~/me.md]\n", 1)
	if got := string(mustRead(t, cfg)); got != want {
		t.Errorf("config after the edit:\n%s\nwant:\n%s", got, want)
	}
}

// A tab that became spaces is a change, though they look the same.
func TestTUIBindingDiff(t *testing.T) {
	var got []string
	for _, l := range (tuiBackend{}).BindingDiff("a: 1\nb: [\"x\ty\"]\n", "a: 1\r\nb: [\"x   y\"]") {
		got = append(got, string(l.Op)+l.Text.String())
	}
	if want := []string{" a: 1", `-b: ["x\u0009y"]`, `+b: ["x   y"]`}; !slices.Equal(got, want) {
		t.Errorf("diff %q, want %q", got, want)
	}
}
