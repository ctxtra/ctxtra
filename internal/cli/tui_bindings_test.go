package cli

import (
	"path/filepath"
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
	if strings.Join(me.YAML.Lines(), "\n") != "- name: me\n  instructions: [~/me.md]" || len(me.Where) != 0 || itemNames(me.Files) != "~/me.md (local)" ||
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
