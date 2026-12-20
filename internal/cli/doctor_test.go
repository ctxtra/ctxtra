package cli

import (
	"bytes"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/ctxtra/ctxtra/internal/fix"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/profile"
	"github.com/ctxtra/ctxtra/internal/setup"
	"github.com/ctxtra/ctxtra/internal/state"
	"github.com/ctxtra/ctxtra/internal/testenv"
	"github.com/ctxtra/ctxtra/internal/update"
)

// reCommand is a ctxtra command that an issue's text names.
var reCommand = regexp.MustCompile(`ctxtra (setup|source (update|download|trust)|skill install|profile clear|mcp (approve|login))\b`)

// doctorIssues are doctor's issues for a session in dir.
func doctorIssues(t *testing.T, dir string) []issue {
	t.Helper()
	r, err := (&app{IO: IO{}, version: "test"}).newReport("", nil)
	if err != nil {
		t.Fatal(err)
	}
	return r.doctorData(dir).issues()
}

// Every fix that doctor's issues name has a kind, and the kind's command is
// the one the issue names.
func TestDoctorFixes(t *testing.T) {
	t.Run("sources, skills and profiles", func(t *testing.T) {
		h := testenv.Home(t)
		for _, n := range []string{"team", "moved", "gone"} {
			testenv.Repo(t, filepath.Join(h, "srv", n), "")
		}
		notes := testenv.Repo(t, filepath.Join(h, "notes"), "git@github.com:acme/notes.git")
		testenv.Write(t, filepath.Join(notes, "todo.md"), "todo")
		testenv.Config(t, h, `schema: ctxtra/config/v1
system-skills: [ctxtra]
sources:
  team: {repo: ~/srv/team, branch: main}
  moved: {repo: ~/srv/moved, branch: main}
  gone: {repo: ~/srv/gone, branch: main}
  notes: {dir: ~/notes}
bindings:
  - name: me
    instructions: [team:AGENTS.md, moved:AGENTS.md, gone:AGENTS.md, notes:todo.md]
`)
		testenv.Write(t, filepath.Join(paths.ConfigDir(), "ctxtra.lock"), `schema: ctxtra/lock/v1
sources:
  gone:
    repo: ~/srv/gone
    branch: main
    commit: 1111111111111111111111111111111111111aaa
  moved:
    repo: ~/srv/moved
    branch: other
    commit: 2222222222222222222222222222222222222aaa
`)
		if err := profile.Store([]string{"oncal"}); err != nil {
			t.Fatal(err)
		}
		testenv.Write(t, state.SetupsPath(), "{not json")

		want := map[fix.Fix]bool{
			{Kind: fix.Review, Arg: "team"}:         false,
			{Kind: fix.Review, Arg: "moved"}:        false,
			{Kind: fix.Download}:                    false,
			{Kind: fix.Trust, Arg: "notes"}:         false,
			{Kind: fix.SkillInstall, Arg: "ctxtra"}: false,
			{Kind: fix.ProfileClear}:                false,
			{Kind: fix.SetupAll}:                    false,
		}
		for _, it := range doctorIssues(t, h) {
			checkFix(t, it)
			if _, ok := want[it.Fix]; ok {
				want[it.Fix] = true
			}
		}
		for f, found := range want {
			if !found {
				t.Errorf("no issue with the fix %s", f.Command())
			}
		}
	})

	t.Run("agent setup", func(t *testing.T) {
		h := testenv.Home(t)
		t.Setenv("PATH", t.TempDir())
		bin := fakeBin(t, filepath.Join(h, "bin", "ctxtra"))
		binary = func() (string, []string, error) { return bin, nil, nil }
		running = func() string { return bin }
		t.Cleanup(func() { running, binary = setup.Running, setup.Binary })
		if code, _, errOut := run("setup", "--agent", "claude-code"); code != 0 {
			t.Fatal(errOut)
		}
		// Another binary runs now: setup switches the hooks to it.
		other := fakeBin(t, filepath.Join(h, "other", "ctxtra"))
		running = func() string { return other }
		var found bool
		for _, it := range doctorIssues(t, h) {
			checkFix(t, it)
			if it.Fix == (fix.Fix{Kind: fix.Setup, Arg: "claude-code"}) && len(it.Details) > 0 {
				found = true
			}
		}
		if !found {
			t.Error("no issue for claude-code with the fix ctxtra setup --agent claude-code")
		}
	})
}

// checkFix fails when it names a command in its text or details that its fix
// isn't.
func checkFix(t *testing.T, it issue) {
	t.Helper()
	texts := append([]string{it.Text}, it.Details...)
	for _, s := range texts {
		for _, m := range reCommand.FindAllString(s, -1) {
			// setup --remove is the other choice of a notice about a setup
			// that is gone; the fix is setup.
			if it.Fix.None() || !regexp.MustCompile(regexp.QuoteMeta(m)).MatchString(it.Fix.Command()) {
				t.Errorf("%q names %q, but its fix is %+v", s, m, it.Fix)
			}
		}
	}
}

// An agent's setup is its fix only when a check says to run it.
func TestDoctorSetupFix(t *testing.T) {
	d := &doctorReport{ok: true, hooks: []hookInfo{
		{Agent: "hermes-agent", State: "set up", notices: []string{"the ctxtra plugin is installed but not enabled; run hermes plugins enable ctxtra"}},
		{Agent: "cursor", State: "set up", notices: []string{"sessionStart hook 0:0 in ~/.cursor/hooks.json is from an earlier ctxtra; run ctxtra setup --agent cursor"}},
	}}
	d.checkSetups(nil)
	got := map[string]fix.Fix{}
	for _, it := range d.setups {
		got[it.Message] = it.Fix
	}
	want := map[string]fix.Fix{
		"hermes-agent: set up ()": {},
		"cursor: set up ()":       {Kind: fix.Setup, Arg: "cursor"},
	}
	if len(got) != len(want) {
		t.Fatalf("issues %v", got)
	}
	for m, f := range want {
		if got[m] != f {
			t.Errorf("%s: fix %+v, want %+v", m, got[m], f)
		}
	}
}

// doctor starts the due update checks only for a person in a terminal.
func TestDoctorStartsChecks(t *testing.T) {
	h := testenv.Home(t)
	t.Setenv(update.EnvOff, "")
	testenv.Config(t, h, "schema: ctxtra/config/v1\n")
	old := Interactive
	t.Cleanup(func() { Interactive = old })
	const started = "checking for updates in the background"
	doctor := func(terminal bool, args ...string) string {
		t.Helper()
		Interactive = func(IO) bool { return terminal }
		var out bytes.Buffer
		Run(append([]string{"doctor", h}, args...), IO{In: strings.NewReader(""), Out: &out, Err: &out}, "v0.7.0")
		return out.String()
	}
	if out := doctor(false); strings.Contains(out, started) || !state.Load().Ctxtra.Attempt.IsZero() {
		t.Errorf("without a terminal, doctor started a check:\n%s", out)
	}
	if out := doctor(true, "--json"); strings.Contains(out, started) || !state.Load().Ctxtra.Attempt.IsZero() {
		t.Errorf("with --json, doctor started a check:\n%s", out)
	}
	if out := doctor(true); !strings.Contains(out, started) || state.Load().Ctxtra.Attempt.IsZero() {
		t.Errorf("in a terminal, doctor started no check:\n%s", out)
	}
	if out := doctor(true); strings.Contains(out, started) {
		t.Errorf("doctor started a check that wasn't due:\n%s", out)
	}
}
