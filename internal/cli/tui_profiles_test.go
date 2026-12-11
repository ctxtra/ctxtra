package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ctxtra/ctxtra/internal/profile"
	"github.com/ctxtra/ctxtra/internal/testenv"
	"github.com/ctxtra/ctxtra/internal/tui"
)

const profilesConfig = `schema: ctxtra/config/v1
mcp-servers:
  jira: {url: https://jira.example/mcp}
bindings:
  - name: iam-work
    profiles: [iam]
    instructions: [~/iam.md]
    mcp-servers: [jira]
  - name: not-oncall
    profiles: ['!oncall']
    instructions: [~/calm.md]
  - name: oncall
    profiles: [oncall, iam]
    skills: [deploy]
`

func TestProfilesData(t *testing.T) {
	h := testenv.Home(t)
	testenv.Config(t, h, profilesConfig)
	if err := profile.Store([]string{"iam"}); err != nil {
		t.Fatal(err)
	}
	d := snapshot(t, h).Profiles
	if d.Config.String() != "~/.config/ctxtra/config.yaml" || d.File.String() != "~/.local/state/ctxtra/profiles.json" {
		t.Errorf("paths %q %q", d.Config, d.File)
	}
	var rows []string
	for _, p := range d.Profiles {
		rows = append(rows, p.Name.String()+": "+joined(p.Bindings)+": "+p.Adds.String())
	}
	want := []string{
		"iam: iam-work | oncall: instructions: ~/iam.md · skills: deploy · mcp-servers: jira",
		"oncall: not-oncall | oncall: skills: deploy",
	}
	if strings.Join(rows, "\n") != strings.Join(want, "\n") {
		t.Errorf("profiles\n%s\nwant\n%s", strings.Join(rows, "\n"), strings.Join(want, "\n"))
	}
	if joined(d.Stored) != "iam" || joined(d.Active) != "iam" || d.From != tui.FromStored || !d.StoredErr.Empty() {
		t.Errorf("stored %q, active %q from %d, error %q", joined(d.Stored), joined(d.Active), d.From, d.StoredErr)
	}

	// CTXTRA_PROFILES sets the active ones; the stored selection is still
	// read from its file.
	t.Setenv("CTXTRA_PROFILES", "oncall")
	d = snapshot(t, h).Profiles
	if joined(d.Stored) != "iam" || joined(d.Active) != "oncall" || d.From != tui.FromEnv {
		t.Errorf("with CTXTRA_PROFILES: stored %q, active %q from %d", joined(d.Stored), joined(d.Active), d.From)
	}

	// A stored name that no binding uses is listed, to be unchecked.
	t.Setenv("CTXTRA_PROFILES", "")
	os.Unsetenv("CTXTRA_PROFILES")
	if err := profile.Store([]string{"oncal"}); err != nil {
		t.Fatal(err)
	}
	d = snapshot(t, h).Profiles
	if last := d.Profiles[len(d.Profiles)-1]; last.Name.String() != "oncal" || len(last.Bindings) != 0 {
		t.Errorf("unused stored name: %+v", last)
	}
	if d.From != tui.FromStored {
		t.Errorf("from %d", d.From)
	}
}

func TestSetProfiles(t *testing.T) {
	h := testenv.Home(t)
	testenv.Config(t, h, profilesConfig)
	b := tuiBackend{dir: h}
	if err := b.SetProfiles(t.Context(), []string{"iam", "oncall"}); err != nil {
		t.Fatal(err)
	}
	if names, ok, err := profile.Stored(); !ok || err != nil || strings.Join(names, ",") != "iam,oncall" {
		t.Errorf("stored %q %v %v", names, ok, err)
	}
	if err := b.SetProfiles(t.Context(), nil); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(profile.StoredPath()); string(got) != `{"profiles":[]}`+"\n" {
		t.Errorf("cleared: %q", got)
	}
	// As profile set: a name no binding uses changes nothing.
	if err := b.SetProfiles(t.Context(), []string{"oncal"}); err == nil || !strings.Contains(err.Error(), `no binding uses "oncal"`) {
		t.Errorf("unused name: %v", err)
	}
	if got, _ := os.ReadFile(profile.StoredPath()); string(got) != `{"profiles":[]}`+"\n" {
		t.Errorf("after an unused name: %q", got)
	}
}

// A selection file that can't be read is shown and never overwritten.
func TestProfilesUnreadable(t *testing.T) {
	h := testenv.Home(t)
	testenv.Config(t, h, profilesConfig)
	path := filepath.Join(h, ".local/state/ctxtra/profiles.json")
	testenv.Write(t, path, "iam")
	d := snapshot(t, h).Profiles
	if !strings.HasPrefix(d.StoredErr.String(), "~/.local/state/ctxtra/profiles.json is not a valid profile selection: ") || len(d.Stored) != 0 {
		t.Errorf("error %q, stored %q", d.StoredErr, joined(d.Stored))
	}
	for _, names := range [][]string{{"iam"}, nil} {
		if err := (tuiBackend{dir: h}).SetProfiles(t.Context(), names); err == nil || !strings.Contains(err.Error(), "profiles.json") {
			t.Errorf("%q: %v", names, err)
		}
	}
	if got, _ := os.ReadFile(path); string(got) != "iam" {
		t.Errorf("the file changed: %q", got)
	}
}
