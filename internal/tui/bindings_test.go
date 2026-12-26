package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// bindingsFake is what Bindings did through the fake.
type bindingsFake struct {
	// removed are the bindings removed, in order; changed makes the next
	// remove find the binding changed.
	removed []string
	changed bool
	// renamed are the renames, "OLD NEW"; renameErr fails the next one.
	renamed   []string
	renameErr error
	// edited are the edits written, "NAME: BODY"; editErr fails the next
	// one, and editFresh is the binding that it finds instead.
	edited    []string
	editErr   error
	editFresh *BindingEdit
}

// goReposBody is what the editor opens for go-repos.
const goReposBody = "location:\n  repos: [github.com/acme/api]\nmcp-servers: [linear]\n"

// fakeBindings are the previews' bindings: one everywhere, one for Go
// repositories with a repo set, one with an error that leaves it out, and
// one with a profile.
func fakeBindings() BindingsData {
	yaml := func(s string) BindingRemoval { return BindingRemoval{YAML: NewText(s), Token: s} }
	goRepos := "# Go services of the team.\n- name: go-repos\n  location:\n    repos: [github.com/acme/api]\n    repo-sets: ['team-ctx:services', '!legacy']\n  collections: ['team-ctx:essentials']\n  instructions: ['team-ctx:go/style.md', ~/dev/acme/AGENTS.md]\n  mcp-servers: [linear]\n"
	every := "- name: everywhere\n  instructions: ['dotfiles:global/*.md']\n"
	infra := "- name: infra\n  location: {dirs: ['~/dev/acme/**', '!~/dev/acme/legacy/**']}\n  instructions: ['security-kit:infra.md']\n"
	oncall := "- name: oncall\n  profiles: [oncall]\n  agents: ['!cursor']\n  instructions: [~/ctx/oncall.md]\n  mcp-servers: [pagerduty]\n"
	return BindingsData{Bindings: []Binding{
		{Name: "everywhere", Sources: lines("dotfiles"), YAML: NewText(every), Removal: yaml(every),
			Files: []BindingItem{{Name: NewLine("global/english.md"), Source: NewLine("dotfiles")}, {Name: NewLine("global/style.md"), Source: NewLine("dotfiles")}}},
		{Name: "go-repos", Sources: lines("team-ctx"), YAML: NewText(goRepos), Removal: yaml(goRepos),
			Edit: &BindingEdit{Body: goReposBody, Token: goRepos},
			Where: []WhereRow{
				{Key: "repos", Text: NewLine("github.com/acme/api")},
				{Key: "repos", Text: NewLine("repo set team-ctx:services")},
				{Key: "repos", Text: NewLine("github.com/acme/billing-*"), Depth: 1},
				{Key: "repos", Text: NewLine("github.com/acme/billing-sandbox"), Not: true, Depth: 1},
				{Key: "repos", Text: NewLine("repo set legacy"), Not: true},
				{Key: "repos", Text: NewLine("github.com/acme/old-*"), Depth: 1},
			},
			Files: []BindingItem{{Name: NewLine("go/style.md"), Source: NewLine("team-ctx")}, {Name: NewLine("review.md"), Source: NewLine("team-ctx")},
				{Name: NewLine("~/dev/acme/AGENTS.md")}},
			Skills:   []BindingItem{{Name: NewLine("deploy"), Source: NewLine("team-ctx")}, {Name: NewLine("review"), Source: NewLine("team-ctx")}},
			Servers:  []BindingItem{{Name: NewLine("linear")}, {Name: NewLine("jira"), Source: NewLine("team-ctx"), Note: NewLine("not approved")}},
			Warnings: lines("MCP server team-ctx:linear isn't served: linear has its tool prefix")},
		{Name: "infra", Sources: lines("security-kit"), YAML: NewText(infra), Removal: yaml(infra),
			Errors: lines("~/.config/ctxtra/config.yaml: line 14: binding infra: security-kit:infra.md not found; the entry adds nothing"),
			Where:  []WhereRow{{Key: "folders", Text: NewLine("~/dev/acme/**")}, {Key: "folders", Text: NewLine("~/dev/acme/legacy/**"), Not: true}}},
		{Name: "oncall", YAML: NewText(oncall), Removal: yaml(oncall), Broken: true,
			Errors: lines("~/.config/ctxtra/config.yaml: line 19: binding oncall: MCP server pagerduty isn't defined; the binding is left out"),
			Where:  []WhereRow{{Key: "profiles", Text: NewLine("oncall")}, {Key: "agents", Text: NewLine("cursor"), Not: true}}},
	}}
}

func (f *fake) RemoveBinding(_ context.Context, name string, r *BindingRemoval) (*BindingRemoval, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.bind.changed {
		f.bind.changed = false
		text := strings.Replace(r.Token.(string), "\n", "\n  # changed meanwhile\n", 1)
		return &BindingRemoval{YAML: NewText(text), Token: text}, nil
	}
	f.bind.removed = append(f.bind.removed, name)
	f.snap.Bindings.Bindings = slices.DeleteFunc(slices.Clone(f.snap.Bindings.Bindings), func(b Binding) bool { return b.Name == name })
	return nil, nil
}

func (f *fake) RenameBinding(_ context.Context, name, to string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.bind.renameErr != nil {
		return f.bind.renameErr
	}
	f.bind.renamed = append(f.bind.renamed, name+" "+to)
	bs := slices.Clone(f.snap.Bindings.Bindings)
	for i := range bs {
		if bs[i].Name == name {
			bs[i].Name = to
		}
	}
	f.snap.Bindings.Bindings = bs
	return nil
}

func (f *fake) EditBinding(_ context.Context, name, body string, _ *BindingEdit) (*BindingEdit, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if fresh := f.bind.editFresh; fresh != nil {
		f.bind.editFresh = nil
		return fresh, nil
	}
	if err := f.bind.editErr; err != nil {
		f.bind.editErr = nil
		return nil, err
	}
	f.bind.edited = append(f.bind.edited, name+": "+body)
	return nil, nil
}

func (f *fake) BindingDiff(old, new string) []DefLine {
	var out []DefLine
	for _, l := range NewText(old).Lines() {
		out = append(out, DefLine{'-', NewLine(l)})
	}
	for _, l := range NewText(new).Lines() {
		out = append(out, DefLine{'+', NewLine(l)})
	}
	return out
}

// onBindings is the shell over f at w×h with Bindings open and the
// keyboard on it.
func onBindings(f *fake, w, h int, noColor bool) *model {
	m := testModel(f, w, h, noColor)
	open(m, Bindings)
	return m
}

func TestBindingsGoldenFrames(t *testing.T) {
	for _, tc := range []struct {
		name  string
		w, h  int
		plain bool
		keys  []tea.KeyPressMsg
	}{
		{name: "bindings_dark_120x34", w: 120, h: 34, keys: []tea.KeyPressMsg{kDown}},
		{name: "bindings_dark_90x26", w: 90, h: 26, keys: []tea.KeyPressMsg{kDown}},
		{name: "bindings_nocolor_120x34", w: 120, h: 34, plain: true, keys: []tea.KeyPressMsg{kDown}},
		{name: "bindings_errors_dark_120x34", w: 120, h: 34, keys: []tea.KeyPressMsg{kDown, kDown, kDown}},
		{name: "bindings_remove_dark_120x34", w: 120, h: 34, keys: []tea.KeyPressMsg{kDown, srcKey("x")}},
		{name: "bindings_remove_dark_90x26", w: 90, h: 26, keys: []tea.KeyPressMsg{kDown, srcKey("x")}},
		{name: "bindings_rename_dark_120x34", w: 120, h: 34, keys: []tea.KeyPressMsg{kDown, srcKey("r"), srcKey("-"), srcKey("2")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := onBindings(newFake(), tc.w, tc.h, tc.plain)
			press(m, tc.keys...)
			frame := m.render()
			checkFrame(t, frame, tc.w, tc.h)
			golden(t, tc.name, frame)
		})
	}
}

// x opens the remove dialog with the binding as written; esc removes
// nothing, and x removes it once all of it was shown.
func TestBindingsRemove(t *testing.T) {
	f := newFake()
	m := onBindings(f, 120, 34, false)
	press(m, kDown, srcKey("x"))
	if !strings.Contains(plainFrame(m), "╭─ Remove binding go-repos ─") {
		t.Fatalf("no remove dialog:\n%s", plainFrame(m))
	}
	s := dialogText(m)
	for _, want := range []string{"Removing go-repos takes this out of the config:", "# Go services of the team. - name: go-repos", "mcp-servers: [linear]",
		"Its sources and files stay", "esc Cancel", "x Remove"} {
		if !strings.Contains(s, want) {
			t.Errorf("remove dialog without %q:\n%s", want, s)
		}
	}
	press(m, kEsc)
	if len(m.dialogs) > 0 || len(f.bind.removed) > 0 {
		t.Fatalf("esc: dialogs %d, removed %q", len(m.dialogs), f.bind.removed)
	}
	press(m, srcKey("x"))
	plainFrame(m)
	press(m, srcKey("x"))
	if !slices.Equal(f.bind.removed, []string{"go-repos"}) || len(m.dialogs) > 0 {
		t.Fatalf("removed %q, dialogs %d", f.bind.removed, len(m.dialogs))
	}
	if s := plainFrame(m); !strings.Contains(s, "removed binding go-repos") || strings.Contains(s, "✓  go-repos") || !strings.Contains(s, "3 bindings") {
		t.Errorf("after the remove:\n%s", s)
	}
}

// A remove of a binding that changed while the dialog was open removes
// nothing and shows the binding as it is now.
func TestBindingsRemoveChanged(t *testing.T) {
	f := newFake()
	f.bind.changed = true
	m := onBindings(f, 120, 34, false)
	press(m, srcKey("x"))
	plainFrame(m)
	press(m, kEnter)
	s := dialogText(m)
	if len(f.bind.removed) > 0 || !strings.Contains(s, "nothing was removed") || !strings.Contains(s, "# changed meanwhile") {
		t.Fatalf("binding changed while the dialog was open:\n%s", s)
	}
	press(m, srcKey("x"))
	if !slices.Equal(f.bind.removed, []string{"everywhere"}) {
		t.Errorf("removed %q", f.bind.removed)
	}
}

// ctrl+d and ctrl+u scroll the card; another binding shows its card from the
// top. A binding without a name can't be removed.
func TestBindingsCard(t *testing.T) {
	m := onBindings(newFake(), 120, 34, false)
	press(m, kDown)
	if s := plainFrame(m); !strings.Contains(s, "lines 1–17 of 28") || strings.Contains(s, "Context:") {
		t.Fatalf("go-repos' card:\n%s", s)
	}
	press(m, kHalfDown)
	if !strings.Contains(plainFrame(m), "lines 9–25 of 28") {
		t.Errorf("ctrl+d:\n%s", plainFrame(m))
	}
	press(m, srcKey("G"))
	s := plainFrame(m)
	for _, want := range []string{"lines 12–28 of 28", "files      go/style.md", "servers    linear", "jira", "team-ctx · not approved", "Context:", "except repo set legacy"} {
		if !strings.Contains(s, want) {
			t.Errorf("scrolled card without %q:\n%s", want, s)
		}
	}
	press(m, kHalfUp)
	if !strings.Contains(plainFrame(m), "lines 4–20 of 28") {
		t.Errorf("ctrl+u:\n%s", plainFrame(m))
	}
	press(m, srcKey("g"))
	if !strings.Contains(plainFrame(m), "lines 1–17 of 28") {
		t.Errorf("g:\n%s", plainFrame(m))
	}
	press(m, kHalfDown, kDown, kUp)
	if !strings.Contains(plainFrame(m), "lines 1–17 of 28") {
		t.Errorf("another binding and back doesn't show the card from the top:\n%s", plainFrame(m))
	}
	f := newFake()
	f.snap.Bindings.Bindings = append(f.snap.Bindings.Bindings, Binding{Errors: lines("binding 5 has no name; it is left out"), Broken: true})
	m = onBindings(f, 120, 34, false)
	press(m, kDown, kDown, kDown, kDown)
	s = plainFrame(m)
	if !strings.Contains(s, "(no name)") || strings.Contains(s, "x remove") {
		t.Errorf("a binding without a name:\n%s", s)
	}
	press(m, srcKey("x"))
	if len(m.dialogs) > 0 {
		t.Error("x opens a dialog for a binding without a name")
	}
}

// r opens a field with the name; enter renames the binding and keeps it
// selected. A name the backend refuses shows its error and keeps the
// dialog open.
func TestBindingsRename(t *testing.T) {
	f := newFake()
	f.bind.renameErr = errors.New("a binding named infra already exists")
	m := onBindings(f, 120, 34, false)
	press(m, kDown, srcKey("r"))
	if !strings.Contains(plainFrame(m), "╭─ Rename binding go-repos ─") {
		t.Fatalf("no rename dialog:\n%s", plainFrame(m))
	}
	press(m, tea.KeyPressMsg{Code: tea.KeyBackspace}, kQ, kEnter)
	if s := dialogText(m); !strings.Contains(s, "go-repoq") || !strings.Contains(s, "✕ a binding named infra already exists") || len(m.dialogs) != 1 {
		t.Fatalf("refused rename:\n%s", s)
	}
	f.bind.renameErr = nil
	press(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}, srcKey("g"), srcKey("o"), kEnter)
	if !slices.Equal(f.bind.renamed, []string{"go-repos go"}) || len(m.dialogs) > 0 {
		t.Fatalf("renamed %q, dialogs %d", f.bind.renamed, len(m.dialogs))
	}
	s := plainFrame(m)
	if !strings.Contains(s, "renamed binding go-repos to go") || !strings.Contains(s, "▌ !  go ") {
		t.Errorf("after the rename:\n%s", s)
	}
}
