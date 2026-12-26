package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ctxtra/ctxtra/internal/fix"
	"github.com/ctxtra/ctxtra/internal/profile"
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/testenv"
	"github.com/ctxtra/ctxtra/internal/tui"
)

// explained is what context explain --json says of a session.
type explained struct {
	Bindings []struct {
		Binding string `json:"binding"`
		Files   []struct {
			Path   string `json:"path"`
			Status string `json:"status"`
			Chars  int    `json:"chars_cnt"`
		} `json:"files"`
	} `json:"bindings"`
	Total struct {
		Chars int `json:"chars_cnt"`
	} `json:"total"`
	MaxCtxChars int `json:"max_ctx_chars"`
	AgentsOver  []struct {
		Agent   string   `json:"agent"`
		Over    string   `json:"over"`
		Dropped []string `json:"dropped"`
	} `json:"agents_over"`
}

func explain(t *testing.T, dir string, args ...string) explained {
	t.Helper()
	_, out, _ := run(append([]string{"context", "explain", "--json", dir}, args...)...)
	var doc struct {
		Data explained `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	return doc.Data
}

func contextOf(t *testing.T, dir, agent string, profiles ...string) *tui.ContextView {
	t.Helper()
	v, err := tuiBackend{version: "v0.7.0", dir: dir}.Context(t.Context(), agent, profiles)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// sameAsExplain checks that the entries' sizes and what they leave out
// are explain's.
func sameAsExplain(t *testing.T, v *tui.ContextView, e explained) {
	t.Helper()
	got, want := map[string]string{}, map[string]string{}
	for _, en := range v.Entries {
		if en.Kind != tui.Instruction {
			continue
		}
		if en.Left.Empty() {
			got[en.Name.String()] = "added " + itoa(en.Chars)
		} else {
			got[en.Name.String()] = "dropped"
		}
	}
	for _, b := range e.Bindings {
		for _, f := range b.Files {
			name := f.Path
			if rel, err := filepath.Rel(os.Getenv("HOME"), f.Path); err == nil && !strings.HasPrefix(rel, "..") {
				name = "~/" + rel
			}
			if f.Status == "added" {
				want[name] = "added " + itoa(f.Chars)
			} else {
				want[name] = f.Status
			}
		}
	}
	if len(got) != len(want) {
		t.Errorf("entries %v, explain %v", got, want)
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s: %q, explain %q", k, got[k], w)
		}
	}
	if v.Limit != e.MaxCtxChars {
		t.Errorf("limit %d, explain %d", v.Limit, e.MaxCtxChars)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

// The fixture of inspect.txtar: a binding here, another for other
// repositories, and no limit.
func TestContextInspect(t *testing.T) {
	h := testenv.Home(t)
	svc := testenv.Repo(t, filepath.Join(h, "dev/svc"), "https://github.com/acme/svc")
	testenv.Write(t, filepath.Join(h, "ctx/svc.md"), "CTXMARK-SVC\n")
	testenv.Write(t, filepath.Join(h, "ctx/other.md"), "CTXMARK-OTHER\n")
	testenv.Write(t, filepath.Join(h, "skills/deploy/SKILL.md"), "---\ndescription: Deploy the service.\n---\n\nSteps.\n")
	testenv.Config(t, h, `schema: ctxtra/config/v1
bindings:
  - name: svc
    location:
      repos:
        - github.com/acme/svc
    instructions: [~/ctx/svc.md]
    skill-dirs: [~/skills/deploy]
  - name: other
    location:
      repos:
        - github.com/acme/other
    instructions: [~/ctx/other.md]
`)
	v := contextOf(t, svc, "")
	e := explain(t, svc)
	sameAsExplain(t, v, e)
	if v.Limit != 0 || v.Total != e.Total.Chars {
		t.Errorf("total %d of %d, explain %d", v.Total, v.Limit, e.Total.Chars)
	}
	var entries []string
	for _, en := range v.Entries {
		entries = append(entries, strings.Join([]string{en.Name.String(), en.Source.String(), en.Binding.String()}, " "))
	}
	if want := []string{"~/ctx/svc.md local svc", "deploy local svc"}; !slices.Equal(entries, want) {
		t.Errorf("entries %q, want %q", entries, want)
	}
	if v.Entries[1].Chars == 0 {
		t.Error("the skill has no size")
	}
	// The binding for another repository isn't here, with its entries as
	// written and the condition that fails.
	if len(v.NotHere) != 1 {
		t.Fatalf("not here %+v", v.NotHere)
	}
	nh := v.NotHere[0]
	if nh.Binding.String() != "other" || joined(nh.Why) != "location: no repos entry matches github.com/acme/svc (folder .); it needs repos: github.com/acme/other" || joined(nh.Entries) != "instructions: ~/ctx/other.md" {
		t.Errorf("not here: %q %q %q", nh.Binding, joined(nh.Why), joined(nh.Entries))
	}
}

func joined(ls []tui.Line) string {
	var s []string
	for _, l := range ls {
		s = append(s, l.String())
	}
	return strings.Join(s, " | ")
}

// The fixture of over_capacity.txtar: a glob over max-ctx-chars.
func TestContextOverLimit(t *testing.T) {
	h := testenv.Home(t)
	dir := filepath.Join(h, "dev/app")
	testenv.Write(t, filepath.Join(h, "me.md"), "CTXMARK-me\n")
	for _, n := range []string{"a", "b", "c"} {
		testenv.Write(t, filepath.Join(h, "big", n+".md"), "CTXMARK-big "+strings.Repeat(n, 68)+"\n")
	}
	testenv.Config(t, h, `schema: ctxtra/config/v1
mcp-servers:
  linear: {url: https://mcp.linear.app/mcp}
bindings:
  - name: me
    instructions: [~/me.md]
    mcp-servers: [linear]
  - name: big
    instructions: ['~/big/*.md']
max-ctx-chars: 200
`)
	v := contextOf(t, dir, "claude-code")
	sameAsExplain(t, v, explain(t, dir, "--agent", "claude-code"))
	if v.Limit != 200 || v.Total <= 200 {
		t.Errorf("total %d of %d", v.Total, v.Limit)
	}
	if got := joined(v.LimitDrops); got != "a.md | b.md | c.md" {
		t.Errorf("max-ctx-chars leaves out %q", got)
	}
	if v.Capacity != nil {
		t.Errorf("capacity %+v", v.Capacity)
	}
	if last := v.Entries[len(v.Entries)-1]; last.Kind != tui.Server || last.Name.String() != "linear" || last.Source.String() != "config" {
		t.Errorf("server %+v", last)
	}
	// The total counts every file with its header, as the limit does.
	env := loadEnv()
	all := env.Resolve(resolve.Input{Dir: dir, Agent: "claude-code", NoLimit: true})
	if v.Total != resolve.Chars(all.Render()) {
		t.Errorf("total %d, the whole text %d", v.Total, resolve.Chars(all.Render()))
	}
}

// A file under the limit whose header takes the text over it.
func TestContextHeadersOverLimit(t *testing.T) {
	h := testenv.Home(t)
	dir := filepath.Join(h, "dev/app")
	testenv.Write(t, filepath.Join(h, "me.md"), strings.Repeat("m", 60)+"\n")
	testenv.Config(t, h, `schema: ctxtra/config/v1
max-ctx-chars: 100
bindings:
  - name: me
    instructions: [~/me.md]
`)
	v := contextOf(t, dir, "")
	sameAsExplain(t, v, explain(t, dir))
	if v.Entries[0].Chars > 100 || v.Total <= 100 || joined(v.LimitDrops) != "me.md" {
		t.Errorf("file %d chars, total %d, left out %q", v.Entries[0].Chars, v.Total, joined(v.LimitDrops))
	}
}

// Under max-ctx-chars but over Copilot's 140,000 bytes: Copilot's limit
// leaves out the rest, in bytes.
func TestContextCopilotBytes(t *testing.T) {
	h := testenv.Home(t)
	dir := filepath.Join(h, "dev/app")
	testenv.Write(t, filepath.Join(h, "a.md"), strings.Repeat("é", 45000)+"\n")
	testenv.Write(t, filepath.Join(h, "b.md"), strings.Repeat("é", 45000)+"\n")
	testenv.Config(t, h, `schema: ctxtra/config/v1
max-ctx-chars: 100000
bindings:
  - name: me
    instructions: [~/a.md, ~/b.md]
`)
	v := contextOf(t, dir, "github-copilot")
	e := explain(t, dir, "--agent", "github-copilot")
	sameAsExplain(t, v, e)
	if v.Total > v.Limit || len(v.LimitDrops) != 0 {
		t.Errorf("total %d of %d, max-ctx-chars leaves out %q", v.Total, v.Limit, joined(v.LimitDrops))
	}
	c := v.Capacity
	if c == nil || c.Unit.String() != "bytes" || c.Limit.String() != "Copilot's limit of 140,000 bytes" || joined(c.Dropped) != "b.md" || c.Size <= 180000 {
		t.Fatalf("capacity %+v", c)
	}
	if len(e.AgentsOver) != 1 || e.AgentsOver[0].Over != c.Limit.String() || !slices.Equal(e.AgentsOver[0].Dropped, []string{"b.md"}) {
		t.Errorf("explain: %+v", e.AgentsOver)
	}
	if v.Entries[1].Left.String() != c.Limit.String() {
		t.Errorf("b.md left out for %q", v.Entries[1].Left)
	}
	// Without an agent, no agent's limit applies.
	if v := contextOf(t, dir, ""); v.Capacity != nil {
		t.Errorf("no agent: %+v", v.Capacity)
	}
}

// The snapshot shows the active profiles; a preview takes the profiles
// given, none included, and stores nothing.
func TestContextProfiles(t *testing.T) {
	h := testenv.Home(t)
	dir := filepath.Join(h, "dev/app")
	testenv.Write(t, filepath.Join(h, "iam.md"), "IAM\n")
	testenv.Write(t, filepath.Join(h, "oncall.md"), "ONCALL\n")
	testenv.Config(t, h, `schema: ctxtra/config/v1
bindings:
  - name: iam
    profiles: [iam]
    instructions: [~/iam.md]
  - name: oncall
    profiles: [oncall]
    instructions: [~/oncall.md]
  - name: codex-only
    agents: [codex]
    instructions: [~/iam.md]
`)
	if err := profile.Store([]string{"iam"}); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(profile.StoredPath())
	names := func(v *tui.ContextView) string {
		var s []string
		for _, e := range v.Entries {
			s = append(s, e.Binding.String())
		}
		return strings.Join(s, ",")
	}

	d := snapshot(t, dir).Context
	if names(&d.View) != "iam" || joined(d.View.Profiles) != "iam" {
		t.Errorf("snapshot: %q with %q", names(&d.View), joined(d.View.Profiles))
	}
	if joined(d.Profiles) != "iam | oncall" || !slices.ContainsFunc(d.Agents, func(l tui.Line) bool { return l.String() == "codex" }) {
		t.Errorf("pickers: %q, %d agents", joined(d.Profiles), len(d.Agents))
	}
	if v := contextOf(t, dir, "", "oncall"); names(v) != "oncall" {
		t.Errorf("with oncall: %q", names(v))
	}
	if v := contextOf(t, dir, ""); names(v) != "" || len(v.NotHere) != 3 {
		t.Errorf("with no profile: %q, %d not here", names(v), len(v.NotHere))
	}
	if v := contextOf(t, dir, "codex"); names(v) != "codex-only" {
		t.Errorf("codex with no profile: %q", names(v))
	}
	v := contextOf(t, dir, "")
	if why := joined(v.NotHere[0].Why); !strings.HasPrefix(why, "profiles: ") {
		t.Errorf("why iam isn't here: %q", why)
	}
	if after, _ := os.ReadFile(profile.StoredPath()); string(after) != string(before) {
		t.Errorf("profiles.json changed: %q, was %q", after, before)
	}
	if _, err := (tuiBackend{dir: dir}).Context(t.Context(), "nobody", nil); err == nil {
		t.Error("an unknown agent is no error")
	}
}

// A binding here that names a source that can't be used yet: Context says
// why its content is missing, as explain does.
func TestContextUnavailableSource(t *testing.T) {
	h := testenv.Home(t)
	dir := filepath.Join(h, "dev/app")
	testenv.Config(t, h, `schema: ctxtra/config/v1
sources:
  team-ctx: {repo: https://github.com/acme/team-ctx.git, branch: main}
bindings:
  - name: team
    instructions: ['team-ctx:AGENTS.md']
`)
	v := contextOf(t, dir, "")
	if got := joined(v.Problems); !strings.Contains(got, "binding team: source team-ctx can't be used here: ") {
		t.Errorf("problems %q", got)
	}
}

// Three files over max-ctx-chars and then over Copilot's bytes: each file
// is left out for one of them.
func TestContextBothLimits(t *testing.T) {
	h := testenv.Home(t)
	dir := filepath.Join(h, "dev/app")
	for _, n := range []string{"a", "b", "c"} {
		testenv.Write(t, filepath.Join(h, n+".md"), strings.Repeat("é", 45000)+"\n")
	}
	testenv.Config(t, h, `schema: ctxtra/config/v1
max-ctx-chars: 100000
bindings:
  - name: me
    instructions: [~/a.md, ~/b.md, ~/c.md]
`)
	v := contextOf(t, dir, "github-copilot")
	sameAsExplain(t, v, explain(t, dir, "--agent", "github-copilot"))
	var left []string
	for _, e := range v.Entries {
		left = append(left, e.Left.String())
	}
	if want := []string{"", "Copilot's limit of 140,000 bytes", "max-ctx-chars"}; !slices.Equal(left, want) {
		t.Errorf("left out %q, want %q", left, want)
	}
	if joined(v.LimitDrops) != "c.md" || v.Capacity == nil || joined(v.Capacity.Dropped) != "b.md" {
		t.Errorf("max-ctx-chars %q, capacity %+v", joined(v.LimitDrops), v.Capacity)
	}
}

// Two servers with the same name: Context says which one the session
// doesn't get, as explain's notices do.
func TestContextMCPConflict(t *testing.T) {
	h := testenv.Home(t)
	dir := filepath.Join(h, "dev/app")
	testenv.Write(t, filepath.Join(h, "iam/ctxtra-source.yaml"), "schema: ctxtra/source/v1\nmcp-servers:\n  jira: {command: [jira-mcp]}\n")
	testenv.Config(t, h, `schema: ctxtra/config/v1
sources: {iam-team: {dir: ~/iam}}
mcp-servers: {jira: {url: https://jira.example.com/mcp}}
bindings:
  - {name: a, mcp-servers: [jira]}
  - {name: b, mcp-servers: ['iam-team:jira']}
`)
	v := contextOf(t, dir, "")
	all := loadEnv().Resolve(resolve.Input{Dir: dir})
	if len(all.MCPConflicts) == 0 {
		t.Fatalf("no conflict: %v", errorTexts(all.Errors))
	}
	if got := joined(v.Problems); !strings.Contains(got, all.MCPConflicts[0].Notice()) {
		t.Errorf("problems %q, want %q", got, all.MCPConflicts[0].Notice())
	}
}

func TestContextFilePreview(t *testing.T) {
	h := testenv.Home(t)
	file := filepath.Join(h, "instructions.md")
	skill := "---\ndescription: Deploy.\n---\n\nDeploy steps.\n"
	testenv.Write(t, file, "hello\x1b[31m\nworld\n")
	testenv.Write(t, filepath.Join(h, "deploy/SKILL.md"), skill)
	testenv.Config(t, h, "schema: ctxtra/config/v1\nbindings:\n  - name: work\n    instructions: [~/instructions.md]\n    skill-dirs: [~/deploy]\n")
	b := tuiBackend{dir: h}
	v := contextOf(t, h, "")
	for i, want := range []string{`hello\u001b[31m` + "\nworld", strings.TrimSuffix(skill, "\n")} {
		got, err := b.ContextFile(t.Context(), v.Entries[i])
		if err != nil || strings.Join(got.Text.Lines(), "\n") != want {
			t.Fatalf("entry %d: %q, %v; want %q", i, got.Text.Lines(), err, want)
		}
		wantBytes := int64(len("hello\x1b[31m\nworld\n"))
		if i == 1 {
			wantBytes = int64(len(skill))
		}
		if got.Bytes != wantBytes {
			t.Fatalf("entry %d: size %d, want %d", i, got.Bytes, wantBytes)
		}
	}
	testenv.Write(t, file, strings.Repeat("a", contextPreviewLimit-1)+"éTAIL")
	got, err := b.ContextFile(t.Context(), v.Entries[0])
	if got.Bytes != contextPreviewLimit+5 {
		t.Fatalf("full size %d", got.Bytes)
	}
	if want := strings.Repeat("a", contextPreviewLimit-1) + "\n… cut"; err != nil || strings.Join(got.Text.Lines(), "\n") != want {
		t.Fatalf("capped preview length %d, error %v", len(strings.Join(got.Text.Lines(), "\n")), err)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if _, err := b.ContextFile(t.Context(), v.Entries[0]); err == nil {
		t.Fatal("missing file has no error")
	}
}

func TestContextFileAcceptedSource(t *testing.T) {
	h, dir := reviewSetup(t, map[string]string{"a.md": "ACCEPTED", "skills/x/SKILL.md": "---\ndescription: X.\n---\nACCEPTED SKILL"})
	testenv.Write(t, filepath.Join(dir, "a.md"), "UNACCEPTED")
	testenv.Write(t, filepath.Join(dir, "skills/x/SKILL.md"), "UNACCEPTED SKILL")
	v := contextOf(t, h, "")
	for i, want := range []string{"ACCEPTED", "---\ndescription: X.\n---\nACCEPTED SKILL"} {
		got, err := (tuiBackend{}).ContextFile(t.Context(), v.Entries[i])
		if err != nil || strings.Join(got.Text.Lines(), "\n") != want {
			t.Fatalf("preview %q, %v; want %q", got.Text.Lines(), err, want)
		}
	}
}

func TestContextProblemsWithoutCommands(t *testing.T) {
	h := testenv.Home(t)
	testenv.Repo(t, filepath.Join(h, "team"), "https://example.com/team")
	testenv.Write(t, filepath.Join(h, "team/a.md"), "instructions")
	testenv.Config(t, h, "schema: ctxtra/config/v1\nsources: {team: {dir: ~/team}}\nbindings:\n  - {name: files, instructions: ['team:a.md']}\n")
	v := contextOf(t, h, "")
	problems := joined(v.Problems)
	if !strings.Contains(problems, "which others can push to") || strings.Contains(problems, "ctxtra source trust") {
		t.Fatal(problems)
	}
	for _, text := range []string{
		"accepted commit not downloaded; run `ctxtra source download`",
		"skill missing; run ctxtra skill install ctxtra",
		"remotes changed; it is not read until you run `ctxtra source trust team` again",
		"repository is untrusted; to read it live, run `ctxtra source trust team`; to read reviewed commits, use a repo source: `ctxtra source add --repo URL`",
	} {
		if got := fix.WithoutCommand(text); strings.Contains(got, "ctxtra ") {
			t.Fatal(got)
		}
	}
}
