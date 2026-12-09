package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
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

// The app runs only setup, download, enabling a skill and profile clear;
// decisions open their dialog or flow; the rest are commands to run.
func TestTUIFixKinds(t *testing.T) {
	for _, tc := range []struct {
		fix  fix.Fix
		want tui.FixAction
	}{
		{fix.Fix{Kind: fix.Setup, Arg: "codex"}, tui.FixRun},
		{fix.Fix{Kind: fix.Download}, tui.FixRun},
		{fix.Fix{Kind: fix.SkillInstall, Arg: "ctxtra"}, tui.FixRun},
		{fix.Fix{Kind: fix.ProfileClear}, tui.FixRun},
		{fix.Fix{Kind: fix.Review, Arg: "team"}, tui.FixReview},
		{fix.Fix{Kind: fix.Trust, Arg: "notes"}, tui.FixTrust},
		{fix.Fix{Kind: fix.Approve, Arg: "obs:grafana"}, tui.FixApprove},
		{fix.Fix{Kind: fix.SignIn, Arg: "obs:grafana"}, tui.FixSignIn},
		{fix.Fix{Kind: fix.SetupAll}, tui.FixCommand},
		{fix.Fix{Kind: "something-new"}, tui.FixCommand},
		{fix.Fix{}, tui.FixNone},
	} {
		got := tuiFix(tc.fix)
		if got.Action != tc.want || got.Kind != string(tc.fix.Kind) || got.Name != tc.fix.Arg || got.Command.String() != tc.fix.Command() {
			t.Errorf("tuiFix(%+v) = %+v, want action %v", tc.fix, got, tc.want)
		}
		if tc.fix.Kind != "" && tc.fix.Kind != "something-new" && tc.fix.Command() == "" {
			t.Errorf("%s has no command", tc.fix.Kind)
		}
	}

	// RunFix refuses every kind that the app doesn't run, whatever the
	// action says.
	testenv.Home(t)
	b := tuiBackend{version: "test", dir: t.TempDir()}
	for _, k := range []fix.Kind{fix.Review, fix.Trust, fix.Approve, fix.SignIn, fix.SetupAll, "something-new"} {
		f := tuiFix(fix.Fix{Kind: k, Arg: "x"})
		f.Action = tui.FixRun
		if _, err := b.RunFix(t.Context(), f); err == nil || !strings.Contains(err.Error(), "run it in a terminal") {
			t.Errorf("RunFix ran %s: %v", k, err)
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

// Doctor's data: issues with their agents and fixes, the folders and the
// config file.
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
	if len(d.Folders) != 4 || d.Folders[0].Path.String() != "~/.config/ctxtra" || d.Config.String() != "~/.config/ctxtra/config.yaml" || d.ConfigMissing {
		t.Errorf("folders %+v, config %v", d.Folders, d.Config)
	}
}

// Recent runs: the rotated log first, the latest run first, broken lines
// and other records skipped, every folder.
func TestTUIHookRuns(t *testing.T) {
	h := testenv.Home(t)
	log := paths.LogPath()
	line := func(e hook.Entry) string { b, _ := json.Marshal(e); return string(b) + "\n" }
	testenv.Write(t, log+".1", line(hook.Entry{Ts: "2026-12-07T10:00:00Z", Harness: "pi", Event: "SessionStart", Dir: filepath.Join(h, "a"), Files: []string{"x"}})+"{broken\n")
	testenv.Write(t, log, line(hook.Entry{Ts: "2026-12-07T11:00:00Z", Harness: "codex", Event: "SessionStart", Dir: filepath.Join(h, "b"), Errors: []string{"binding x: gone", "y"}})+
		`{"ts":"2026-12-07T11:30:00Z","kind":"mcp","harness":"codex"}`+"\n"+
		line(hook.Entry{Ts: "2026-12-07T12:00:00Z", Harness: "claude-code", Event: "SubagentStart", Dir: filepath.Join(h, "a"), Error: "can't read the config"})+
		// A slow run that started first and ended last.
		line(hook.Entry{Ts: "2026-12-07T09:00:00Z", Harness: "muse", Event: "SessionStart", Dir: filepath.Join(h, "c"), Skipped: "resume"}))
	runs := hookRuns()
	var got []string
	for _, r := range runs {
		got = append(got, strings.Join([]string{r.When.Format("15:04"), r.Agent.String(), r.Event.String(), r.Folder.String(), r.Result.String()}, " | "))
	}
	want := []string{
		"12:00 | claude-code | SubagentStart | ~/a | can't read the config",
		"11:00 | codex | SessionStart | ~/b | 2 errors: binding x: gone",
		"10:00 | pi | SessionStart | ~/a | 1 file",
		"09:00 | muse | SessionStart | ~/c | skipped: resume",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") || !runs[0].Failed || runs[2].Failed {
		t.Errorf("runs:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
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

	// A failed setup returns its error.
	binary = func() (string, []string, error) { return "", nil, os.ErrPermission }
	if _, err := b.SetupAgent(t.Context(), "cursor"); err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Errorf("a failed setup: %v", err)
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
	if a := hermes(); a.State != tui.AgentBroken || !strings.Contains(a.Note.String(), "run ctxtra setup --agent hermes-agent") {
		t.Errorf("hermes-agent without plugin.yaml: %+v", a)
	}
	if err := os.Mkdir(manifest, 0o755); err != nil {
		t.Fatal(err)
	}
	if a := hermes(); a.State != tui.AgentBroken || strings.Contains(a.Note.String(), "hermes plugins enable") {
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
