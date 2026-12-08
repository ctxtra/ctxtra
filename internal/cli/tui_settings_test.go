package cli

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/rogpeppe/go-internal/txtar"

	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/testenv"
	"github.com/ctxtra/ctxtra/internal/tui"
)

// fixture is a file of a CLI script's archive.
func fixture(t *testing.T, script, name string) string {
	t.Helper()
	a, err := txtar.ParseFile(filepath.Join("..", "..", "cmd", "ctxtra", "testdata", "script", script))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range a.Files {
		if f.Name == name {
			return string(f.Data)
		}
	}
	t.Fatalf("%s has no file %s", script, name)
	return ""
}

func readConfigFile(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(paths.ConfigPath())
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(b)
}

// settingsOf is the Settings part of a snapshot, by key: value and
// default.
func settingsOf(t *testing.T, h string) map[string][2]string {
	t.Helper()
	out := map[string][2]string{}
	for _, s := range snapshot(t, h).Settings.Settings {
		out[s.Key] = [2]string{s.Value.String(), s.Default.String()}
	}
	return out
}

// The steps of settings_commands.txtar, through the app and through the
// CLI: each leaves the same config, and each refused value fails with the
// CLI's error and changes nothing.
func TestTUISettingsAsCommands(t *testing.T) {
	steps := []struct {
		args []string
		ok   bool
	}{
		{[]string{"set", "check-releases", "false"}, true},
		{[]string{"set", "max-ctx-chars", "40000"}, true},
		{[]string{"set", "session-message.max-skills", "0"}, true},
		{[]string{"set", "session-message.max-instructions", "7"}, true},
		{[]string{"unset", "session-message.max-skills"}, true},
		{[]string{"unset", "check-releases"}, true},
		{[]string{"unset", "check-releases"}, true},
		{[]string{"set", "max-ctx-chars", "!no"}, false},
		{[]string{"set", "session-message.max-skills", "1.10"}, false},
		{[]string{"set", "session-message.max-skills", "a: b"}, false},
		{[]string{"set", "check-releases", "!true"}, false},
		{[]string{"set", "session-message.max-skills", "-5"}, false},
		{[]string{"set", "sources", "x"}, false},
	}
	testenv.Home(t)
	cliHome, appHome := t.TempDir(), t.TempDir()
	b := tuiBackend{version: "v0.7.0"}
	for _, st := range steps {
		t.Setenv("HOME", cliHome)
		args := append([]string{"config", st.args[0], "--"}, st.args[1:]...)
		code, _, cliErr := run(args...)
		want := readConfigFile(t)

		t.Setenv("HOME", appHome)
		before := readConfigFile(t)
		var err error
		if st.args[0] == "set" {
			err = b.SetSetting(t.Context(), st.args[1], st.args[2])
		} else {
			err = b.ResetSetting(t.Context(), st.args[1])
		}
		got := readConfigFile(t)
		switch {
		case (code == 0) != st.ok:
			t.Fatalf("%v: the CLI exits %d: %s", st.args, code, cliErr)
		case (err == nil) != st.ok:
			t.Fatalf("%v: the app's error is %v", st.args, err)
		case got != want:
			t.Fatalf("%v: the app wrote\n%s\nthe CLI wrote\n%s", st.args, got, want)
		case err != nil && cliErr != "ctxtra config "+st.args[0]+": "+err.Error()+"\n":
			t.Errorf("%v: the app's error %q isn't the CLI's %q", st.args, err, cliErr)
		case err != nil && got != before:
			t.Errorf("%v: a refused value changed the config", st.args)
		}
	}
	got := settingsOf(t, appHome)
	want := map[string][2]string{
		"check-releases":                   {"", "true"},
		"max-ctx-chars":                    {"40000", "0"},
		"session-message.max-instructions": {"7", "30"},
		"session-message.max-skills":       {"", "30"},
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: value and default %q, want %q", k, got[k], v)
		}
	}
}

// Change a limit: max-ctx-chars is 40000, and the rest of the file is as
// written.
func TestTUISetLimit(t *testing.T) {
	h := testenv.Home(t)
	conf := "schema: ctxtra/config/v1\n# my limit\nmax-ctx-chars: 100 # small\nbindings:\n  - name: me   # mine\n    instructions: [~/me.md]\n"
	testenv.Config(t, h, conf)
	if err := (tuiBackend{}).SetSetting(t.Context(), "max-ctx-chars", "40000"); err != nil {
		t.Fatal(err)
	}
	if got, want := readConfigFile(t), strings.Replace(conf, "100 # small", "40000 # small", 1); got != want {
		t.Errorf("config:\n%s\nwant:\n%s", got, want)
	}
	if got := settingsOf(t, h)["max-ctx-chars"]; got != [2]string{"40000", "0"} {
		t.Errorf("value and default %q", got)
	}
}

// ownSkills are the snapshot's skills: name, enabled, installed.
func ownSkills(t *testing.T, h string) []tui.OwnSkill {
	t.Helper()
	return snapshot(t, h).Settings.Skills
}

// Enable and disable ctxtra's skills against skill.txtar's configs: the app
// enables as skill install does, and disabling takes the name out of
// system-skills and leaves the files.
func TestTUISkills(t *testing.T) {
	const script = "skill.txtar"
	h := testenv.Home(t)
	start := fixture(t, script, ".config/ctxtra/config.yaml")
	testenv.Config(t, h, start)
	b := tuiBackend{}
	if got := ownSkills(t, h); !slices.Equal(got, []tui.OwnSkill{{Name: "ctxtra"}, {Name: "ctxtra-follow"}}) {
		t.Fatalf("skills %+v", got)
	}
	step := func(what string, fn func(context.Context, string) error, name, want string) {
		t.Helper()
		if err := fn(t.Context(), name); err != nil {
			t.Fatalf("%s %s: %v", what, name, err)
		}
		if got := readConfigFile(t); got != want {
			t.Fatalf("%s %s: config\n%s\nwant\n%s", what, name, got, want)
		}
	}
	step("enable", b.InstallSkill, "ctxtra", fixture(t, script, "want.yaml"))
	step("enable", b.InstallSkill, "ctxtra-follow", fixture(t, script, "want-follow.yaml"))
	if got := ownSkills(t, h); !slices.Equal(got, []tui.OwnSkill{{Name: "ctxtra", Enabled: true, Installed: true}, {Name: "ctxtra-follow", Enabled: true, Installed: true}}) {
		t.Fatalf("skills %+v", got)
	}
	step("disable", b.RemoveSkill, "ctxtra-follow", fixture(t, script, "want.yaml"))
	step("disable", b.RemoveSkill, "ctxtra", start)
	if got := ownSkills(t, h); !slices.Equal(got, []tui.OwnSkill{{Name: "ctxtra", Installed: true}, {Name: "ctxtra-follow", Installed: true}}) {
		t.Fatalf("after disabling, skills %+v: the files stay", got)
	}
	step("disable", b.RemoveSkill, "ctxtra", start)

	// A flow list: enabling appends as skill install does, disabling
	// keeps the comment.
	testenv.Config(t, h, fixture(t, script, "flow.yaml"))
	step("enable", b.InstallSkill, "ctxtra-follow", fixture(t, script, "want-flow.yaml"))
	step("disable", b.RemoveSkill, "ctxtra", "schema: ctxtra/config/v1\nsystem-skills: [ctxtra-follow] # keep\n")
}

// Disable ctxtra: system-skills is [ctxtra-follow], the rest of the config
// is unchanged, and the skill's files stay.
func TestTUIDisableSkill(t *testing.T) {
	h := testenv.Home(t)
	if code, _, errOut := run("skill", "install", "ctxtra"); code != 0 {
		t.Fatal(errOut)
	}
	conf := "schema: ctxtra/config/v1\n# every session\nsystem-skills: [ctxtra, ctxtra-follow]\nmax-ctx-chars: 40000 # mine\n"
	testenv.Config(t, h, conf)
	if err := (tuiBackend{}).RemoveSkill(t.Context(), "ctxtra"); err != nil {
		t.Fatal(err)
	}
	if got, want := readConfigFile(t), strings.Replace(conf, "[ctxtra, ctxtra-follow]", "[ctxtra-follow]", 1); got != want {
		t.Errorf("config:\n%s\nwant:\n%s", got, want)
	}
	if !skillInstalled("ctxtra") {
		t.Error("disabling removed the files")
	}
}

// Files missing: the snapshot says ctxtra is enabled without its files,
// and installing writes them without changing the list.
func TestTUISkillFilesMissing(t *testing.T) {
	h := testenv.Home(t)
	conf := "schema: ctxtra/config/v1\nsystem-skills:\n  - ctxtra # base\n"
	testenv.Config(t, h, conf)
	if got := ownSkills(t, h)[0]; got != (tui.OwnSkill{Name: "ctxtra", Enabled: true}) {
		t.Fatalf("skill %+v, want enabled without files", got)
	}
	if err := (tuiBackend{}).InstallSkill(t.Context(), "ctxtra"); err != nil {
		t.Fatal(err)
	}
	if got := readConfigFile(t); got != conf {
		t.Errorf("the list changed:\n%s", got)
	}
	if got := ownSkills(t, h)[0]; got != (tui.OwnSkill{Name: "ctxtra", Enabled: true, Installed: true}) {
		t.Errorf("skill %+v after installing", got)
	}
}

// A change that the CLI refuses fails with its error and writes nothing:
// here a config that can't be read.
func TestTUISkillRefused(t *testing.T) {
	h := testenv.Home(t)
	conf := "schema: ctxtra/config/v1\nbindings: [\n"
	testenv.Config(t, h, conf)
	b := tuiBackend{}
	for _, fn := range []func(context.Context, string) error{b.InstallSkill, b.RemoveSkill} {
		err := fn(t.Context(), "ctxtra")
		if err == nil || !strings.Contains(err.Error(), "the config can't be read") {
			t.Errorf("error %v", err)
		}
	}
	if got := readConfigFile(t); got != conf {
		t.Errorf("the config changed:\n%s", got)
	}
	if skillInstalled("ctxtra") {
		t.Error("the files were written")
	}
}

// v shows what skill show prints.
func TestTUIShowSkill(t *testing.T) {
	testenv.Home(t)
	for _, name := range []string{"ctxtra", "ctxtra-follow"} {
		_, out, _ := run("skill", "show", name)
		got, err := (tuiBackend{}).ShowSkill(t.Context(), name)
		if err != nil {
			t.Fatal(err)
		}
		if want := tui.NewText(out).Lines(); !slices.Equal(got.Lines(), want) {
			t.Errorf("%s: the app shows %d lines, skill show %d", name, len(got.Lines()), len(want))
		}
	}
	if _, err := (tuiBackend{}).ShowSkill(t.Context(), "nope"); err == nil {
		t.Error("an unknown skill")
	}
}
