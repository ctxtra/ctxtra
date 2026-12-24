package testenv

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// QuickProcesses changes the environment that getenv and setenv access so
// that the processes a test starts take less time. It keeps a git that the
// test put in PATH, and a GORACE that is set.
func QuickProcesses(getenv func(string) string, setenv func(key, value string)) {
	if path := getenv("PATH"); runtime.GOOS == "darwin" && firstGit(path) == appleGit {
		if dir := gitDir(); dir != "" {
			setenv("PATH", dir+string(os.PathListSeparator)+path)
		}
	}
	// A program built with -race sleeps for a second before it exits.
	if getenv("GORACE") == "" {
		setenv("GORACE", "atexit_sleep_ms=10")
	}
}

// appleGit finds the selected developer tools on each run and starts their
// git, which takes as long as git itself.
const appleGit = "/usr/bin/git"

// firstGit is the git that a PATH of path runs, "" for none.
func firstGit(path string) string {
	for _, dir := range filepath.SplitList(path) {
		git := filepath.Join(dir, "git")
		if st, err := os.Stat(git); err == nil && st.Mode().IsRegular() && st.Mode()&0o111 != 0 {
			return git
		}
	}
	return ""
}

// gitDir is the folder of the git that appleGit starts, "" if unknown.
var gitDir = sync.OnceValue(func() string {
	out, err := exec.Command(appleGit, "--exec-path").Output()
	dir := strings.TrimSpace(string(out))
	if err != nil || firstGit(dir) == "" {
		return ""
	}
	return dir
})
