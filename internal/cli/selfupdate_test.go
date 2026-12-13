package cli

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ctxtra/ctxtra/internal/testenv"
	"github.com/ctxtra/ctxtra/internal/update"
)

func TestSelfUpdate(t *testing.T) {
	h := testenv.Home(t)
	// A config that this version can't read doesn't stop an update.
	testenv.Config(t, h, "schema: ctxtra/config/v9\n")
	oldMethod, oldLatest, oldRun := installMethod, latestVersion, runInstaller
	t.Cleanup(func() { installMethod, latestVersion, runInstaller = oldMethod, oldLatest, oldRun })
	var installed []string
	runInstaller = func(tag string, _ IO) error {
		installed = append(installed, tag)
		return nil
	}
	latest, lookup := "v0.8.0", error(nil)
	latestVersion = func(context.Context, string) (string, error) { return latest, lookup }
	updateAs := func(m update.Method, version string) (int, string, string) {
		installMethod = func() update.Method { return m }
		var o, e bytes.Buffer
		code := Run([]string{"update"}, IO{In: strings.NewReader(""), Out: &o, Err: &e}, version)
		return code, o.String(), e.String()
	}

	for _, tc := range []struct {
		method update.Method
		want   string
	}{
		{update.Homebrew, "ctxtra was installed with Homebrew. To update it, run:\n  brew upgrade atelpis/tap/ctxtra\n"},
		{update.HomebrewRC, "brew upgrade atelpis/tap/ctxtra-rc\n"},
		{update.GoInstall, "go install github.com/ctxtra/ctxtra/cmd/ctxtra@latest\n"},
	} {
		if code, out, errOut := updateAs(tc.method, "v0.7.2"); code != 0 || !strings.HasSuffix(out, tc.want) {
			t.Errorf("%v: %d %q %q", tc.method, code, out, errOut)
		}
	}
	if code, _, errOut := updateAs(update.Other, "v0.7.2"); code != 1 || !strings.Contains(errOut, "can't tell how it was installed") {
		t.Errorf("other: %d %q", code, errOut)
	}
	if len(installed) != 0 {
		t.Fatalf("installed %v for another install method", installed)
	}

	if code, out, errOut := updateAs(update.CurlInstall, "v0.7.2"); code != 0 || out != "Updating ctxtra v0.7.2 to v0.8.0\n" {
		t.Errorf("curl: %d %q %q", code, out, errOut)
	}
	for _, version := range []string{"v0.8.0", "v0.9.0-rc.1"} {
		if code, out, errOut := updateAs(update.CurlInstall, version); code != 0 || out != "ctxtra "+version+" is up to date.\n" {
			t.Errorf("%s: %d %q %q", version, code, out, errOut)
		}
	}
	if strings.Join(installed, " ") != "v0.8.0" {
		t.Fatalf("installed %v", installed)
	}

	lookup = errors.New("GitHub didn't answer")
	if code, _, errOut := updateAs(update.CurlInstall, "v0.7.2"); code != 1 || !strings.Contains(errOut, "could not find the latest release: GitHub didn't answer") {
		t.Errorf("lookup failure: %d %q", code, errOut)
	}
	lookup = nil
	runInstaller = func(string, IO) error { return errors.New("exit status 1") }
	if code, _, errOut := updateAs(update.CurlInstall, "v0.7.2"); code != 1 || !strings.Contains(errOut, "the installer failed") {
		t.Errorf("installer failure: %d %q", code, errOut)
	}
}
