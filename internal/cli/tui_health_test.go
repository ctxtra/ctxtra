package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ctxtra/ctxtra/internal/fix"
	"github.com/ctxtra/ctxtra/internal/hook"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/profile"
	"github.com/ctxtra/ctxtra/internal/setup"
	"github.com/ctxtra/ctxtra/internal/state"
	"github.com/ctxtra/ctxtra/internal/testenv"
	"github.com/ctxtra/ctxtra/internal/tui"
)

// The app runs setup, download, enabling a skill and profile clear;
// decisions open their dialog or the sign-in; each says what enter does.
// A review is Sources' own, so it has none.
func TestTUIFixKinds(t *testing.T) {
	for _, tc := range []struct {
		fix   fix.Fix
		want  tui.FixAction
		label string
	}{
		{fix.Fix{Kind: fix.Setup, Arg: "codex"}, tui.FixRun, "set up codex"},
		{fix.Fix{Kind: fix.SetupAll}, tui.FixRun, "set up agents"},
		{fix.Fix{Kind: fix.Download}, tui.FixRun, "download"},
		{fix.Fix{Kind: fix.SkillInstall, Arg: "ctxtra"}, tui.FixRun, "enable skill"},
		{fix.Fix{Kind: fix.ProfileClear}, tui.FixRun, "clear profiles"},
		{fix.Fix{Kind: fix.Review, Arg: "team"}, tui.FixNone, ""},
		{fix.Fix{Kind: fix.Trust, Arg: "notes"}, tui.FixTrust, "trust"},
		{fix.Fix{Kind: fix.Approve, Arg: "obs:grafana"}, tui.FixApprove, "approve"},
		{fix.Fix{Kind: fix.SignIn, Arg: "obs:grafana"}, tui.FixSignIn, "sign in"},
		{fix.Fix{Kind: "something-new"}, tui.FixNone, ""},
		{fix.Fix{}, tui.FixNone, ""},
	} {
		got := tuiFix(tc.fix)
		if got.Action != tc.want || got.Label.String() != tc.label {
			t.Errorf("tuiFix(%+v) = %+v, want action %v, label %q", tc.fix, got, tc.want, tc.label)
		}
		if got.Action != tui.FixNone && (got.Kind != string(tc.fix.Kind) || got.Name != tc.fix.Arg) {
			t.Errorf("tuiFix(%+v) = %+v", tc.fix, got)
		}
	}

	// RunFix refuses every kind that the app doesn't run, whatever the
	// action says.
	testenv.Home(t)
	b := tuiBackend{version: "test", dir: t.TempDir()}
	for _, k := range []fix.Kind{fix.Review, fix.Trust, fix.Approve, fix.SignIn, "something-new"} {
		f := tui.Fix{Action: tui.FixRun, Kind: string(k), Name: "x"}
		if _, err := b.RunFix(t.Context(), f); err == nil || !strings.Contains(err.Error(), "can't run this fix") {
			t.Errorf("RunFix ran %s: %v", k, err)
		}
	}
}

// The app shows doctor's messages without their advice to run a ctxtra
// command: a key fixes the problem there.
func TestWithoutCommand(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{"team-ctx has new commits on main; run `ctxtra source update team-ctx` to review them.", "team-ctx has new commits on main"},
		{"MCP server obs:grafana: it isn't approved on this machine; run `ctxtra mcp approve obs:grafana`; it is left out",
			"MCP server obs:grafana: it isn't approved on this machine; it is left out"},
		{"source kit: the accepted commit 9f8e7d6 is not downloaded on this machine; run `ctxtra source download`",
			"source kit: the accepted commit 9f8e7d6 is not downloaded on this machine"},
		{"SessionStart has no ctxtra hook; run ctxtra setup --agent codex (Codex will then ask you to trust the hooks again)", "SessionStart has no ctxtra hook"},
		{"the hooks run ~/bin/ctxtra, not this ctxtra (~/go/bin/ctxtra); to switch, run ctxtra setup --agent pi", "the hooks run ~/bin/ctxtra, not this ctxtra (~/go/bin/ctxtra)"},
		{"hooks gone from ~/.pi/settings.json; if that wasn't on purpose, run ctxtra setup --agent pi; if it was, ctxtra setup --remove --agent pi stops this notice",
			"hooks gone from ~/.pi/settings.json"},
		{"~/.hermes/plugins/ctxtra/plugin.yaml isn't ctxtra's: delete it, then run ctxtra setup --agent hermes-agent", "~/.hermes/plugins/ctxtra/plugin.yaml isn't ctxtra's: delete it"},
		{"~/.codex/config.toml: changed by hand; left alone. Restore or delete it, then run ctxtra setup --agent codex", "~/.codex/config.toml: changed by hand; left alone. Restore or delete it"},
		{"setup.json: bad JSON: which agents ctxtra set up isn't known; ctxtra setup writes it again", "setup.json: bad JSON: which agents ctxtra set up isn't known"},
		{"skill foo is not enabled; run ctxtra skill install foo", "skill foo is not enabled"},
		{"kit/.git is not a folder; delete the commit's folder and run ctxtra source download", "kit/.git is not a folder; delete the commit's folder"},
		{"cursor: found since the last ctxtra setup", "cursor: found since the last ctxtra setup"},
		{"ctxtra setup: can't write ~/x: permission denied", "ctxtra setup: can't write ~/x: permission denied"},
		{"enable ctxtra's plugin: run hermes plugins enable ctxtra", "enable ctxtra's plugin: run hermes plugins enable ctxtra"},
		{"~/.cursor/mcp.json: the MCP server ctxtra-proxy doesn't run ctxtra mcp proxy; rename or delete it, then run ctxtra setup --agent cursor",
			"~/.cursor/mcp.json: the MCP server ctxtra-proxy doesn't run ctxtra mcp proxy; rename or delete it"},
		{"~/dev/dotfiles is in a repository with the remotes github.com/me/dotfiles, which others can push to; to read it live, run `ctxtra source trust dotfiles`; to read reviewed commits, use a repo source: `ctxtra source add --repo ~/dev/dotfiles`",
			"~/dev/dotfiles is in a repository with the remotes github.com/me/dotfiles, which others can push to"},
		{"the ctxtra MCP proxy is gone from ~/.cursor/mcp.json; if that wasn't on purpose, run ctxtra setup --agent cursor; if it was, ctxtra setup --remove --agent cursor stops this notice",
			"the ctxtra MCP proxy is gone from ~/.cursor/mcp.json"},
		{"the ctxtra MCP proxy is missing; run ctxtra setup --agent cursor", "the ctxtra MCP proxy is missing"},
		{"team: the source has errors; see ctxtra doctor", "team: the source has errors"},
		// The app can't add a source.
		{"~/t/a.md is in ~/t, which has the remote github.com/acme/t and is not a trusted source; skipped. To read it live, add the folder as a dir source and trust it: ctxtra source add --dir ~/t, then ctxtra source trust NAME; to read reviewed commits: ctxtra source add --repo ~/t",
			"~/t/a.md is in ~/t, which has the remote github.com/acme/t and is not a trusted source; skipped. To read it live, add the folder as a dir source and trust it: ctxtra source add --dir ~/t, then ctxtra source trust NAME; to read reviewed commits: ctxtra source add --repo ~/t"},
	} {
		if got := fix.WithoutCommand(tc.in); got != tc.want {
			t.Errorf("WithoutCommand(%q)\n= %q\nwant %q", tc.in, got, tc.want)
		}
	}
}

// Fixes that the app runs use the CLI's code: profile clear empties the
// stored selection, and skill install enables the skill.
func TestTUIRunFix(t *testing.T) {
	h := testenv.Home(t)
	testenv.Config(t, h, "schema: ctxtra/config/v1\n")
	b := tuiBackend{version: "test", dir: h}
	if err := profile.Store([]string{"oncal"}); err != nil {
		t.Fatal(err)
	}
	if got := profileIssues(t, b); got != 1 {
		t.Errorf("%d issues about the stored profile oncal, want 1", got)
	}
	if _, err := b.RunFix(t.Context(), tuiFix(fix.Fix{Kind: fix.ProfileClear})); err != nil {
		t.Fatal(err)
	}
	if got := profileIssues(t, b); got != 0 {
		t.Errorf("%d issues about the profile selection after profile clear", got)
	}
	// CTXTRA_PROFILES isn't the stored selection: profile clear doesn't fix it.
	t.Setenv("CTXTRA_PROFILES", "oncal")
	if got := profileIssues(t, b); got != 0 {
		t.Errorf("profile clear is the fix of a profile in CTXTRA_PROFILES")
	}
	out, err := b.RunFix(t.Context(), tuiFix(fix.Fix{Kind: fix.SkillInstall, Arg: "ctxtra"}))
	if err != nil {
		t.Fatal(err)
	}
	if cfg, _ := os.ReadFile(filepath.Join(h, ".config/ctxtra/config.yaml")); !strings.Contains(string(cfg), "ctxtra") || len(out.Lines()) == 0 {
		t.Errorf("skill install: config %q, output %q", cfg, out.Lines())
	}
	if _, err := b.RunFix(t.Context(), tuiFix(fix.Fix{Kind: fix.SkillInstall, Arg: "nope"})); err == nil {
		t.Error("installing an unknown skill doesn't fail")
	}
}

func doctor(b tuiBackend) tui.DoctorData { d, _ := b.healthData(loadEnv()); return d }

func agentsOf(b tuiBackend) []tui.Agent { _, a := b.healthData(loadEnv()); return a.Agents }

func profileIssues(t *testing.T, b tuiBackend) int {
	t.Helper()
	n := 0
	for _, it := range doctor(b).Issues {
		if it.Fix.Kind == string(fix.ProfileClear) {
			n++
		}
	}
	return n
}

// Doctor's data: issues with their agents and fixes.
func TestTUIDoctorData(t *testing.T) {
	h := testenv.Home(t)
	testenv.Config(t, h, `schema: ctxtra/config/v1
system-skills: [ctxtra]
bindings:
  - name: infra
    instructions: [~/infra.md]
`)
	d := doctor(tuiBackend{version: "test", dir: h})
	var missing, skill bool
	for _, it := range d.Issues {
		switch {
		case strings.Contains(it.Message.String(), "binding infra: ~/infra.md is not a file") && strings.Contains(it.Message.String(), "line 5"):
			missing = it.Error && it.Fix.Action == tui.FixNone
		case it.Fix.Kind == string(fix.SkillInstall):
			skill = it.Error && it.Fix.Action == tui.FixRun && it.Fix.Name == "ctxtra"
		}
	}
	if !missing || !skill {
		t.Errorf("issues %+v", d.Issues)
	}
}

// A source to review is Sources' own item, with its review: the app's
// doctor data leaves out the issues whose fix is a review.
func TestTUIDoctorLeavesOutReviews(t *testing.T) {
	h := testenv.Home(t)
	testenv.Config(t, h, `schema: ctxtra/config/v1
sources:
  team:
    repo: https://github.com/acme/team-ctx
    branch: main
bindings:
  - name: all
    instructions: [team:a.md]
`)
	r := report{version: "test"}
	rep := r.doctorData(h)
	reviews := 0
	for _, it := range slices.Concat(rep.issues(), rep.warnings) {
		if it.Fix.Kind == fix.Review {
			reviews++
		}
	}
	if reviews == 0 {
		t.Fatal("doctor reports no review: the test doesn't test anything")
	}
	if d := doctor(tuiBackend{version: "test", dir: h}); len(d.Issues) != 0 {
		t.Errorf("issues %+v, want none", d.Issues)
	}
	s := snapshot(t, h)
	if len(s.Sources.Sources) != 1 || s.Sources.Sources[0].State != tui.SourceToReview {
		t.Errorf("Sources %+v, want team to review", s.Sources.Sources)
	}
}

// Failed runs: of the latest run of each agent in each folder, those that
// failed, the latest first; the rotated log is read, broken lines and other
// records skipped. In the folder ctxtra started in, a run whose errors
// doctor reports is left out; one with an error doctor doesn't report, such
// as the update check's, stays.
func TestTUIFailedRuns(t *testing.T) {
	h := testenv.Home(t)
	log := paths.LogPath()
	line := func(e hook.Entry) string { b, _ := json.Marshal(e); return string(b) + "\n" }
	dir := func(name string) string { return filepath.Join(h, name) }
	testenv.Write(t, log+".1", line(hook.Entry{Ts: "2026-12-07T10:00:00Z", Harness: "pi", Event: "SessionStart", Dir: dir("a"), Files: []string{"x"}})+
		line(hook.Entry{Ts: "2026-12-07T09:30:00Z", Harness: "codex", Event: "SessionStart", Dir: dir("d"), Error: "fixed since"})+"{broken\n")
	testenv.Write(t, log, line(hook.Entry{Ts: "2026-12-07T11:00:00Z", Harness: "codex", Event: "SessionStart", Dir: dir("b"), Errors: []string{"binding x: gone; run `ctxtra source download`", "y"}})+
		`{"ts":"2026-12-07T11:30:00Z","kind":"mcp","harness":"codex","error":"proxy"}`+"\n"+
		line(hook.Entry{Ts: "2026-12-07T10:30:00Z", Harness: "codex", Event: "SessionStart", Dir: dir("d")})+
		line(hook.Entry{Ts: "2026-12-07T12:00:00Z", Harness: "claude-code", Event: "SubagentStart", Dir: dir("c"), Error: "can't read the config"})+
		line(hook.Entry{Ts: "2026-12-07T12:30:00Z", Harness: "claude-code", Event: "SessionStart", Dir: dir("here"), Errors: []string{"doctor reports it"}})+
		line(hook.Entry{Ts: "2026-12-07T12:40:00Z", Harness: "codex", Event: "SessionStart", Dir: dir("here"), Error: "can't start the update check: permission denied"})+
		// A slow run that started first and ended last.
		line(hook.Entry{Ts: "2026-12-07T09:00:00Z", Harness: "muse", Event: "SessionStart", Dir: dir("c"), Skipped: "resume"}))
	var got []string
	for _, r := range failedRuns(dir("here"), map[string]bool{"doctor reports it": true}) {
		got = append(got, strings.Join([]string{r.When.Format("15:04"), r.Agent.String(), r.Event.String(), r.Folder.String(), joinErrors(r)}, " | "))
	}
	want := []string{
		"12:40 | codex | SessionStart | ~/here | can't start the update check: permission denied",
		"12:00 | claude-code | SubagentStart | ~/c | can't read the config",
		"11:00 | codex | SessionStart | ~/b | binding x: gone / y",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("failed runs:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// joinErrors is every error of r, on one line.
func joinErrors(r tui.HookRun) string {
	var out []string
	for _, e := range r.Errors {
		out = append(out, e.String())
	}
	return strings.Join(out, " / ")
}

// In the folder ctxtra started in, Doctor gets a failed run whose error
// doctor doesn't report, and not one whose errors doctor reports. A run
// with a reported error and one that isn't keeps both.
func TestTUIFailedRunsHere(t *testing.T) {
	h := testenv.Home(t)
	testenv.Config(t, h, `schema: ctxtra/config/v1
bindings:
  - name: infra
    instructions: [~/infra.md]
`)
	b := tuiBackend{version: "test", dir: h}
	var msg string
	for _, it := range doctor(b).Issues {
		if strings.Contains(it.Message.String(), "~/infra.md is not a file") {
			msg = it.Message.String()
		}
	}
	if msg == "" {
		t.Fatal("doctor reports no missing file")
	}
	line := func(e hook.Entry) string { b, _ := json.Marshal(e); return string(b) + "\n" }
	testenv.Write(t, paths.LogPath(), line(hook.Entry{Ts: "2026-12-07T11:00:00Z", Harness: "claude-code", Event: "SessionStart", Dir: paths.Real(h), Errors: []string{msg}})+
		line(hook.Entry{Ts: "2026-12-07T12:00:00Z", Harness: "codex", Event: "SessionStart", Dir: paths.Real(h), Error: "can't start the update check: permission denied"}))
	d := doctor(b)
	if len(d.Failed) != 1 || d.Failed[0].Agent.String() != "codex" || joinErrors(d.Failed[0]) != "can't start the update check: permission denied" {
		t.Errorf("failed runs %+v", d.Failed)
	}
	testenv.Write(t, paths.LogPath(), line(hook.Entry{Ts: "2026-12-07T11:00:00Z", Harness: "claude-code", Event: "SessionStart", Dir: paths.Real(h),
		Errors: []string{msg}, Error: "can't start the update check: permission denied"}))
	d = doctor(b)
	if want := fix.WithoutCommand(msg) + " / can't start the update check: permission denied"; len(d.Failed) != 1 || joinErrors(d.Failed[0]) != want {
		t.Errorf("failed runs %+v, want one with %q", d.Failed, want)
	}
}

// Agents in a fake home: cursor is found and not set up; setting it up
// records it in setup.json, and its row says set up.
func TestTUIAgents(t *testing.T) {
	h := testenv.Home(t)
	t.Setenv("PATH", t.TempDir())
	bin := fakeBin(t, filepath.Join(h, "bin", "ctxtra"))
	binary = func() (string, []string, error) { return bin, nil, nil }
	running = func() string { return bin }
	t.Cleanup(func() { running, binary = setup.Running, setup.Binary })
	if err := os.MkdirAll(filepath.Join(h, ".cursor"), 0o755); err != nil {
		t.Fatal(err)
	}
	testenv.Write(t, state.SetupsPath(), `{"installed": {}}`)
	b := tuiBackend{version: "test", dir: h}
	cursor := func() tui.Agent {
		t.Helper()
		for _, a := range agentsOf(b) {
			if a.ID == "cursor" {
				return a
			}
		}
		t.Fatal("cursor isn't listed")
		return tui.Agent{}
	}
	if a := cursor(); a.State != tui.AgentNotSetUp || !a.New || a.Note.String() != "found since the last setup" {
		t.Errorf("cursor before setup: %+v", a)
	}
	for _, a := range agentsOf(b) {
		if a.ID == "claude-code" {
			t.Error("an agent that isn't on this machine is listed")
		}
	}
	if _, err := b.SetupAgent(t.Context(), "cursor"); err != nil {
		t.Fatal(err)
	}
	if s, _, _ := state.LoadSetups(); !s.Known("cursor", filepath.Join(h, ".cursor", "hooks.json")) {
		t.Errorf("setup.json %+v", s)
	}
	if a := cursor(); a.State != tui.AgentSetUp || a.New || a.MCP.String() != "✓" {
		t.Errorf("cursor after setup: %+v", a)
	}

	// An unreadable setup.json: the setup isn't known, not missing.
	testenv.Write(t, state.SetupsPath(), "{not json")
	if a := cursor(); a.State != tui.AgentUnknown || a.New || !strings.Contains(a.Note.String(), "setup.json can't be read") {
		t.Errorf("cursor with an unreadable setup.json: %+v", a)
	}

	// A failed setup returns its error, without the command's name.
	binary = func() (string, []string, error) { return "", nil, os.ErrPermission }
	if _, err := b.SetupAgent(t.Context(), "cursor"); err == nil || !strings.Contains(err.Error(), "permission denied") || strings.HasPrefix(err.Error(), "ctxtra") {
		t.Errorf("a failed setup: %v", err)
	}
}

// Set up agents, the fix of an unreadable setup.json, sets up every agent
// found here, as ctxtra setup does.
func TestTUIRunFixSetupAll(t *testing.T) {
	h := testenv.Home(t)
	t.Setenv("PATH", t.TempDir())
	bin := fakeBin(t, filepath.Join(h, "bin", "ctxtra"))
	binary = func() (string, []string, error) { return bin, nil, nil }
	running = func() string { return bin }
	t.Cleanup(func() { running, binary = setup.Running, setup.Binary })
	if err := os.MkdirAll(filepath.Join(h, ".cursor"), 0o755); err != nil {
		t.Fatal(err)
	}
	testenv.Write(t, state.SetupsPath(), "{not json")
	b := tuiBackend{version: "test", dir: h}
	var f tui.Fix
	for _, it := range doctor(b).Issues {
		if it.Fix.Kind == string(fix.SetupAll) {
			f = it.Fix
		}
	}
	if f.Action != tui.FixRun || f.Label.String() != "set up agents" {
		t.Fatalf("the fix of an unreadable setup.json: %+v", f)
	}
	if _, err := b.RunFix(t.Context(), f); err != nil {
		t.Fatal(err)
	}
	if s, _, err := state.LoadSetups(); err != nil || !s.Known("cursor", filepath.Join(h, ".cursor", "hooks.json")) {
		t.Errorf("setup.json %+v, %v", s, err)
	}
}

// A snapshot checks each agent's setup once: Codex's check runs codex
// --version.
func TestTUIChecksAgentsOnce(t *testing.T) {
	h := testenv.Home(t)
	bin := t.TempDir()
	calls := filepath.Join(h, "calls")
	testenv.Write(t, filepath.Join(bin, "codex"), "#!/bin/sh\necho \"$*\" >> '"+calls+"'\necho codex-cli 0.200.0\n")
	if err := os.Chmod(filepath.Join(bin, "codex"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	snapshot(t, h)
	b, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(b), "--version"); n != 1 {
		t.Errorf("codex --version ran %d times for one snapshot", n)
	}
}

// Hermes with ctxtra's plugin set up but not enabled: the user enables it,
// so Agents doesn't offer setup for it.
func TestTUIAgentsPluginOff(t *testing.T) {
	h := testenv.Home(t)
	t.Setenv("PATH", t.TempDir())
	bin := fakeBin(t, filepath.Join(h, "bin", "ctxtra"))
	binary = func() (string, []string, error) { return bin, nil, nil }
	running = func() string { return bin }
	t.Cleanup(func() { running, binary = setup.Running, setup.Binary })
	if err := os.MkdirAll(filepath.Join(h, ".hermes"), 0o755); err != nil {
		t.Fatal(err)
	}
	b := tuiBackend{version: "test", dir: h}
	if _, err := b.SetupAgent(t.Context(), "hermes-agent"); err != nil {
		t.Fatal(err)
	}
	hermes := func() tui.Agent {
		t.Helper()
		for _, a := range agentsOf(b) {
			if a.ID == "hermes-agent" {
				return a
			}
		}
		t.Fatal("hermes-agent isn't listed")
		return tui.Agent{}
	}
	if a := hermes(); a.State != tui.AgentPluginOff || a.Note.String() != "enable ctxtra's plugin: run hermes plugins enable ctxtra" {
		t.Errorf("hermes-agent with the plugin off: %+v", a)
	}
	// Doctor's issue for it has no setup fix.
	found := false
	for _, it := range doctor(b).Issues {
		if strings.HasPrefix(it.Message.String(), "hermes-agent:") {
			found = true
			if it.Fix.Action != tui.FixNone {
				t.Errorf("hermes-agent's issue has the fix %+v", it.Fix)
			}
		}
	}
	if !found {
		t.Error("Doctor has no issue for hermes-agent")
	}
	// Anything else wrong comes first: setup repairs it, or the note says
	// what can't be read.
	manifest := filepath.Join(h, ".hermes", "plugins", "ctxtra", "plugin.yaml")
	if err := os.Remove(manifest); err != nil {
		t.Fatal(err)
	}
	if a := hermes(); a.State != tui.AgentBroken || !a.Repair || !strings.Contains(a.Note.String(), "plugin.yaml is missing") || strings.Contains(a.Note.String(), "ctxtra setup") {
		t.Errorf("hermes-agent without plugin.yaml: %+v", a)
	}
	if err := os.Mkdir(manifest, 0o755); err != nil {
		t.Fatal(err)
	}
	if a := hermes(); a.State != tui.AgentBroken || a.Repair || strings.Contains(a.Note.String(), "hermes plugins enable") {
		t.Errorf("hermes-agent with an unreadable plugin.yaml: %+v", a)
	}
	if err := os.Remove(manifest); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SetupAgent(t.Context(), "hermes-agent"); err != nil {
		t.Fatal(err)
	}
	testenv.Write(t, filepath.Join(h, ".hermes", "config.yaml"), "plugins:\n  enabled: [ctxtra]\n")
	if a := hermes(); a.State != tui.AgentSetUp {
		t.Errorf("hermes-agent with the plugin on: %+v", a)
	}
}

// Doctor lists only problems: notices without a fix the app runs, such as
// two skills of the same name, are left out,
// and ctxtra doctor still reports them.
func TestTUIDoctorLeavesOutNotices(t *testing.T) {
	h := testenv.Home(t)
	testenv.Config(t, h, "schema: ctxtra/config/v1\nbindings:\n  - name: local\n    skill-dirs: [~/a, ~/b]\n")
	testenv.Write(t, filepath.Join(h, "a/SKILL.md"), "---\nname: sample\ndescription: A skill.\n---\nSkill A\n")
	testenv.Write(t, filepath.Join(h, "b/SKILL.md"), "---\nname: sample\ndescription: A skill.\n---\nSkill B\n")
	var notices []string
	for _, it := range (report{version: "test"}).doctorData(h).issues() {
		if it.Severity == "notice" {
			notices = append(notices, it.Message)
		}
	}
	if !slices.ContainsFunc(notices, func(m string) bool { return strings.Contains(m, "two skills are named sample") }) {
		t.Fatalf("doctor's notices %q: the test doesn't test anything", notices)
	}
	if d := doctor(tuiBackend{version: "test", dir: h}); len(d.Issues) != 0 {
		t.Errorf("Doctor lists notices: %+v", d.Issues)
	}
}
