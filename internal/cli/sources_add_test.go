package cli

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/testenv"
)

func TestSourceAddRepoFailureWritesNothing(t *testing.T) {
	h := testenv.Home(t)
	repo, _ := teamRepo(t, h, "team", map[string]string{"a.md": "A"})
	testenv.Run(t, h, "git", "init", "-q", filepath.Join(h, "srv", "empty"))
	detached := testenv.Repo(t, filepath.Join(h, "detached"), "")
	testenv.Run(t, detached, "git", "checkout", "-q", "--detach")
	const config = "schema: ctxtra/config/v1\n"
	file := testenv.Config(t, h, config)
	for _, c := range []struct {
		name, want string
		args       []string
	}{
		{"subdir outside", "subdir ../x must be a folder inside the repository, relative to its root", []string{repo, "--subdir", "../x"}},
		{"detached clone", "~/detached has no branch checked out; choose the branch to follow with --branch", []string{detached}},
		{"branch name", `"a..b" is not a branch name ctxtra accepts`, []string{repo, "--branch", "a..b"}},
		{"tag name", `"a..b" is not a tag name ctxtra accepts`, []string{repo, "--tag", "a..b"}},
		{"no default branch", "/empty has no default branch; choose one with --branch", []string{strings.TrimSuffix(repo, "team") + "empty"}},
		{"unknown repository", "ctxtra source add: git ls-remote: ", []string{strings.TrimSuffix(repo, "team") + "gone"}},
		{"unknown branch", "ctxtra source add: git fetch: ", []string{repo, "--branch", "gone"}},
		{"unknown tag", "ctxtra source add: can't fetch the tag gone of ", []string{repo, "--tag", "gone"}},
		{"missing subdir", " has no folder gone", []string{repo, "--subdir", "gone"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			code, out, errOut := run(append([]string{"source", "add", "--repo"}, c.args...)...)
			if code != 1 || out != "" || !strings.Contains(errOut, c.want) {
				t.Errorf("exit %d\n%s%s", code, out, errOut)
			}
			if b, _ := os.ReadFile(file); string(b) != config {
				t.Errorf("the config changed:\n%s", b)
			}
			if _, err := os.Stat(filepath.Join(paths.ConfigDir(), "ctxtra.lock")); !os.IsNotExist(err) {
				t.Error("ctxtra.lock was written")
			}
		})
	}
}

// A dry run contacts no server, so it can't name the default branch.
func TestSourceAddRepoDryRun(t *testing.T) {
	h := testenv.Home(t)
	const config = "schema: ctxtra/config/v1\n"
	file := testenv.Config(t, h, config)
	for _, c := range []struct {
		want string
		args []string
	}{
		{"its default branch", nil},
		{"v1", []string{"--rev", "v1"}},
	} {
		code, out, errOut := run(append([]string{"source", "add", "--repo", "https://127.0.0.1:1/acme/team", "--dry-run"}, c.args...)...)
		if code != 0 || !strings.HasPrefix(out, "would add source team: ") || !strings.Contains(out, c.want) ||
			!strings.HasSuffix(out, ", at the commit fetched then (not fetched now)\nnothing changed (--dry-run)\n") {
			t.Errorf("%v: exit %d\n%s%s", c.args, code, out, errOut)
		}
	}
	if b, _ := os.ReadFile(file); string(b) != config {
		t.Errorf("the config changed:\n%s", b)
	}
}

// The config is checked again under its lock: another command can write it
// during the fetch.
func TestSourceAddRepoConfigChangedDuringFetch(t *testing.T) {
	for _, c := range []struct {
		name, entry string
		code        int
		out, errOut string
	}{
		{"the same source", "{repo: REPO, branch: main}", 0, "the source team is in the config already\n", ""},
		{"another source", "{dir: ~/other}", 1, "", "named team already exists"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := testenv.Home(t)
			direct, _ := teamRepo(t, h, "team", map[string]string{"a.md": "A"})
			target, err := url.Parse(strings.TrimSuffix(direct, "/team"))
			if err != nil {
				t.Fatal(err)
			}
			file := testenv.Config(t, h, "schema: ctxtra/config/v1\n")
			proxy := httputil.NewSingleHostReverseProxy(target)
			proxy.Transport = &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}}
			var once sync.Once
			var changed string
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				once.Do(func() { testenv.Write(t, file, changed) })
				proxy.ServeHTTP(w, r)
			}))
			t.Cleanup(server.Close)
			repo := "https://" + server.Listener.Addr().String() + "/team"
			changed = "schema: ctxtra/config/v1\nsources:\n  team: " + strings.ReplaceAll(c.entry, "REPO", "'"+repo+"'") + "\n"
			server.StartTLS()
			code, out, errOut := run("source", "add", "--repo", repo, "--branch", "main")
			if code != c.code || !strings.HasSuffix(out, c.out) || strings.Contains(out, "added source") || !strings.Contains(errOut, c.errOut) {
				t.Errorf("exit %d\n%s%s", code, out, errOut)
			}
			if b, _ := os.ReadFile(file); string(b) != changed {
				t.Errorf("the other change was lost:\n%s", b)
			}
			if _, err := os.Stat(filepath.Join(paths.ConfigDir(), "ctxtra.lock")); !os.IsNotExist(err) {
				t.Error("ctxtra.lock was written")
			}
		})
	}
}
