// Package gitrepo identifies the git repository a session runs in.
package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ctxtra/ctxtra/internal/paths"
)

// timeout is the time all git calls for one session may take together. It is
// well under the agents' hook timeout (10 seconds), so a slow repository
// costs the repos bindings, not the whole hook. A variable for tests.
var timeout = 3 * time.Second

// locationVars point git at another repository, work tree, index or config
// instead of the folder given with -C. An agent can inherit them (git sets
// them when it runs hooks), so they are removed for every git call.
var locationVars = []string{
	"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY",
	"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE", "GIT_PREFIX", "GIT_CEILING_DIRECTORIES",
	"GIT_DISCOVERY_ACROSS_FILESYSTEM", "GIT_CONFIG", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_COUNT",
}

// Repo is the git repository of a session directory. Root is the same for the
// main checkout and every worktree, wherever the worktree is on disk.
type Repo struct {
	Root    string   // main checkout; the git directory for a bare or --separate-git-dir repository
	Top     string   // top of the worktree the session runs in
	Subpath string   // session directory relative to Top; "." at the top
	Remotes []string // normalized, sorted, unique
}

// Identify returns nil when dir is not inside a git repository, or when git
// doesn't answer in time: then the session counts as outside git.
func Identify(dir string) *Repo {
	r, _ := Detect(dir)
	return r
}

// Detect is the repository of dir: nil without an error when dir is not
// inside a git repository, and nil with an error when git can't tell, such
// as when it is missing, fails or doesn't answer in time.
func Detect(dir string) (*Repo, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	// One call for both values. --show-toplevel fails in a bare repository;
	// then ask for the git directory alone.
	out, err := git(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir", "--show-toplevel")
	lines := strings.Split(out, "\n")
	if err != nil {
		out, err = git(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
		lines = []string{out}
	}
	switch {
	case ctx.Err() != nil:
		return nil, fmt.Errorf("git didn't answer in %v", timeout)
	case errors.Is(err, errNotRepo):
		return nil, nil
	case err != nil:
		return nil, err
	case lines[0] == "":
		return nil, errors.New("git rev-parse gave no git directory")
	}
	common := paths.Real(lines[0])
	r := &Repo{Root: common, Subpath: "."}
	if len(lines) > 1 && lines[1] != "" {
		r.Top = paths.Real(lines[1])
		if rel, err := filepath.Rel(r.Top, paths.Real(dir)); err == nil && rel != ".." && !strings.HasPrefix(rel, "../") {
			r.Subpath = filepath.ToSlash(rel)
		}
	}
	switch {
	case filepath.Base(common) == ".git":
		r.Root = filepath.Dir(common)
	case r.Top != "":
		// A submodule: its git directory is inside the superproject's. For
		// a --separate-git-dir checkout git doesn't record the main
		// checkout, so Root stays the git directory, the same for every
		// worktree.
		if main := submoduleCheckout(ctx, dir, common); main != "" {
			r.Root = main
		}
	}
	out, err = git(ctx, dir, "remote", "-v")
	switch {
	case ctx.Err() != nil:
		// A partial answer could match the wrong bindings.
		return nil, fmt.Errorf("git didn't answer in %v", timeout)
	case err != nil:
		return nil, err
	}
	for line := range strings.SplitSeq(out, "\n") {
		if f := strings.Fields(line); len(f) >= 2 {
			r.Remotes = append(r.Remotes, NormalizeRemote(f[1]))
		}
	}
	slices.Sort(r.Remotes)
	r.Remotes = slices.Compact(r.Remotes)
	return r, nil
}

// submoduleCheckout is the checkout of a submodule, which git records in
// core.worktree relative to the git directory common. It is "" for other
// layouts.
func submoduleCheckout(ctx context.Context, dir, common string) string {
	wt, err := git(ctx, dir, "config", "--get", "core.worktree")
	if err != nil || wt == "" {
		return ""
	}
	if !filepath.IsAbs(wt) {
		wt = filepath.Join(common, wt)
	}
	return paths.Real(wt)
}

var (
	reScheme = regexp.MustCompile(`^[a-z+]+://`)
	reUser   = regexp.MustCompile(`^[^@/]+@`)
	rePort   = regexp.MustCompile(`^([^/:]+):(\d+)/`)
	reColon  = regexp.MustCompile(`^([^/:]+):`)
	reDotGit = regexp.MustCompile(`\.git/?$`)
)

// NormalizeRemote turns git@github.com:Org/Repo.git, https://github.com/org/repo
// and ssh://git@host:22/org/repo into host/org/repo, in lower case.
func NormalizeRemote(url string) string {
	u := strings.TrimSpace(url)
	u = reScheme.ReplaceAllString(u, "")
	u = reUser.ReplaceAllString(u, "")
	u = rePort.ReplaceAllString(u, "$1/")
	u = reColon.ReplaceAllString(u, "$1/")
	u = reDotGit.ReplaceAllString(u, "")
	return strings.ToLower(strings.TrimRight(u, "/"))
}

// CleanEnv is the environment without the variables that point git at
// another repository or config.
func CleanEnv() []string {
	return slices.DeleteFunc(os.Environ(), func(kv string) bool {
		k, _, _ := strings.Cut(kv, "=")
		return slices.Contains(locationVars, k)
	})
}

// errNotRepo is git's answer for a folder outside every repository.
var errNotRepo = errors.New("not a git repository")

// noRepo starts git's message when discovery finds no repository above a
// folder. A .git file that points to missing or broken metadata gives
// "not a git repository: PATH" instead, which is a failure, not a folder
// outside git.
const noRepo = "not a git repository (or any"

func git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	// Untranslated messages tell a folder outside git from a failure.
	cmd.Env = append(CleanEnv(), "LC_ALL=C")
	// Don't wait for a child process that keeps stdout open after git is
	// killed.
	cmd.WaitDelay = 500 * time.Millisecond
	out, err := cmd.Output()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return strings.TrimSpace(string(out)), nil
	case errors.As(err, &exit) && strings.Contains(string(exit.Stderr), noRepo):
		return "", errNotRepo
	case errors.As(err, &exit):
		msg := strings.TrimSpace(string(exit.Stderr))
		if i := strings.IndexByte(msg, '\n'); i >= 0 {
			msg = msg[:i]
		}
		return "", fmt.Errorf("git %s: %v: %s", args[0], err, msg)
	}
	return "", fmt.Errorf("git %s: %w", args[0], err)
}

// MainRemote is the remote that stands for dir's repository: the current
// branch's upstream remote, else origin, else the only remote. It is the
// remote's name and its address, normalized; "" when dir is outside git or
// no remote fits.
func MainRemote(dir string) (name, remote string, err error) {
	return MainRemoteContext(context.Background(), dir)
}

// MainRemoteContext is MainRemote with cancellation for its git commands.
func MainRemoteContext(ctx context.Context, dir string) (name, remote string, err error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, err := git(ctx, dir, "remote")
	switch {
	case errors.Is(err, errNotRepo):
		return "", "", nil
	case err != nil:
		return "", "", err
	}
	remotes := strings.Fields(out)
	if branch, err := git(ctx, dir, "symbolic-ref", "--quiet", "--short", "HEAD"); err == nil && branch != "" {
		// A missing key is exit 1, as for no upstream: the next choice.
		if up, err := git(ctx, dir, "config", "--get", "branch."+branch+".remote"); err == nil && slices.Contains(remotes, up) {
			name = up
		}
	}
	switch {
	case name != "":
	case slices.Contains(remotes, "origin"):
		name = "origin"
	case len(remotes) == 1:
		name = remotes[0]
	default:
		return "", "", nil
	}
	url, err := git(ctx, dir, "remote", "get-url", "--", name)
	if err != nil {
		return "", "", err
	}
	return name, NormalizeRemote(url), nil
}
