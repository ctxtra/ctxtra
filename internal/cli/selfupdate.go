package cli

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/spf13/cobra"

	"github.com/ctxtra/ctxtra"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/update"
)

// Variables for tests.
var (
	installMethod = func() update.Method { m, _ := update.Installed(); return m }
	latestVersion = update.Latest
	runInstaller  = installRelease
)

func (a *app) updateCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "update",
		Short: "Update ctxtra to the latest release",
		Long: `Update ctxtra to the latest release.

A ctxtra from the curl installer updates itself: ctxtra runs the installer of
this version for the latest release, which checks the download's SHA-256
checksum. For Homebrew and go install, ctxtra prints the command that updates
it. Sources are updated with ctxtra source update.`,
		Example: "  ctxtra update",
		Args:    noArgs,
		GroupID: "setup",
		RunE: a.run(func(*cobra.Command, []string) error {
			return code(a.selfUpdate())
		}),
	}
}

func (a *app) selfUpdate() int {
	m := installMethod()
	if m != update.CurlInstall {
		command := update.UpgradeCommand(m)
		if command == "" {
			fmt.Fprintf(a.Err, "ctxtra update: ctxtra can't tell how it was installed; update it the way you installed it (%s)\n", update.Releases)
			return 1
		}
		fmt.Fprintf(a.Out, "ctxtra was installed with %s. To update it, run:\n  %s\n", installWords(m), command)
		return 0
	}
	latest, err := newerRelease(context.Background(), a.version)
	if err != nil {
		fmt.Fprintf(a.Err, "ctxtra update: %v\n", err)
		return 1
	}
	if latest == "" {
		fmt.Fprintf(a.Out, "ctxtra %s is up to date.\n", a.version)
		return 0
	}
	fmt.Fprintf(a.Out, "Updating ctxtra %s to %s\n", a.version, latest)
	if err := runInstaller(latest, a.IO); err != nil {
		fmt.Fprintf(a.Err, "ctxtra update: the installer failed: %v\n", err)
		return 1
	}
	return 0
}

// newerRelease is the latest release, or "" when version is that release
// already. A build that isn't a release takes the latest release.
func newerRelease(ctx context.Context, version string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	latest, err := latestVersion(ctx, version)
	if err != nil {
		return "", fmt.Errorf("could not find the latest release: %w", err)
	}
	if update.IsRelease(version) && !update.Newer(latest, version) {
		return "", nil
	}
	return latest, nil
}

// installRelease runs the embedded install.sh for the release tag.
func installRelease(tag string, stdio IO) error {
	cmd := exec.Command("/bin/sh", "-s", "--", tag)
	cmd.Stdin = bytes.NewReader(ctxtra.InstallScript())
	cmd.Stdout, cmd.Stderr = stdio.Out, stdio.Err
	// With its link first in PATH, the installer leaves the shell startup
	// files as the first install set them up.
	bin := filepath.Join(paths.Home(), ".local", "bin")
	cmd.Env = append(os.Environ(), "PATH="+bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return cmd.Run()
}
