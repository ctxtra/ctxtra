package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ctxtra/ctxtra/internal/lock"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/source"
	"github.com/ctxtra/ctxtra/internal/testenv"
)

// reviewSetup is a source team whose skill x the binding team uses, with
// its first commit accepted. It returns the repository's folder.
func reviewSetup(t *testing.T, files map[string]string) (h, dir string) {
	t.Helper()
	h = testenv.Home(t)
	all := map[string]string{"a.md": "A", "skills/x/SKILL.md": "---\ndescription: X.\n---\n"}
	for p, c := range files {
		all[p] = c
	}
	url, dir := teamRepo(t, h, "team", all)
	testenv.Config(t, h, "schema: ctxtra/config/v1\ncheck-releases: false\n")
	if code, out, errOut := run("source", "add", "--repo", url); code != 0 {
		t.Fatalf("add: %s%s", out, errOut)
	}
	if code, out, errOut := run("binding", "add", "team", "--instruction", "team:a.md", "--skill-dir", "team:skills/x"); code != 0 {
		t.Fatalf("binding add: %s%s", out, errOut)
	}
	return h, dir
}

// runUpdate runs source update for team with the answer on stdin.
func runUpdate(t *testing.T, answer string, args ...string) (code int, out, errOut string) {
	t.Helper()
	var o, e bytes.Buffer
	s := newSources(IO{In: strings.NewReader(answer), Out: &o, Err: &e})
	s.prompt = true
	dryRun := len(args) > 0 && args[0] == "--dry-run"
	code = s.update([]string{"team"}, dryRun, false)
	return code, o.String(), e.String()
}

func readLock(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile(lock.Path(paths.ConfigPath()))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// A diff that fails after the first batch: source update restores the
// accepted commit that the store lacks, prints the review up to the failed
// batch and the error, asks nothing, and leaves the lock as it was.
func TestUpdateLateDiffFailure(t *testing.T) {
	_, dir := reviewSetup(t, nil)
	for i := range diffBatch + 5 {
		testenv.Write(t, filepath.Join(dir, fmt.Sprintf("skills/x/f%03d.md", i)), fmt.Sprintf("line %d\n", i))
	}
	commitAll(t, dir)
	before := readLock(t)
	env := loadEnv()
	e := env.Lock.Entry("team")
	if err := os.RemoveAll(source.GenDir(e.Repo, "", e.Commit)); err != nil {
		t.Fatal(err)
	}
	calls := 0
	diff := reviewDiff
	t.Cleanup(func() { reviewDiff = diff })
	reviewDiff = func(ctx context.Context, r *source.Repo, base, head string, ps ...string) (string, error) {
		if calls++; calls == 2 {
			return "", errors.New("git diff: broken")
		}
		return diff(ctx, r, base, head, ps...)
	}
	code, out, errOut := runUpdate(t, "y\n")
	if code != 1 || !strings.Contains(errOut, "team: git diff: broken") || strings.Contains(errOut, "Accept?") {
		t.Fatalf("exit %d\n%s\n%s", code, out, errOut)
	}
	for _, want := range []string{"team: downloaded " + source.Short(e.Commit), "team: " + source.Short(e.Commit) + " -> ", "+line 0\n", "+line 99\n"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if strings.Contains(out, "+line 100\n") || strings.Contains(out, "accepted") {
		t.Errorf("printed past the failed batch:\n%s", out)
	}
	if !source.Has(e.Repo, "", e.Commit) {
		t.Error("the accepted commit isn't restored")
	}
	if got := readLock(t); got != before {
		t.Errorf("lock changed:\n%s", got)
	}
}

// The doc of a review that failed partway keeps what it has and can't be
// accepted; the files of the failed batch have no warnings loaded.
func TestBuildReviewIncomplete(t *testing.T) {
	_, dir := reviewSetup(t, nil)
	for i := range diffBatch + 1 {
		testenv.Write(t, filepath.Join(dir, fmt.Sprintf("skills/x/f%03d.md", i)), "see https://example.com/new\n")
	}
	commitAll(t, dir)
	diff := reviewDiff
	t.Cleanup(func() { reviewDiff = diff })
	calls := 0
	reviewDiff = func(ctx context.Context, r *source.Repo, base, head string, ps ...string) (string, error) {
		if calls++; calls == 2 {
			return "", errors.New("broken")
		}
		return diff(ctx, r, base, head, ps...)
	}
	env := loadEnv()
	p, err := prepareReview(context.Background(), env, env.Catalog.Source("team"))
	if err != nil {
		t.Fatal(err)
	}
	doc := buildReview(context.Background(), env, p, false)
	if doc.Complete() || doc.Err == nil || len(doc.Files) != diffBatch+1 {
		t.Fatalf("complete %v, err %v, %d files", doc.Complete(), doc.Err, len(doc.Files))
	}
	if f := doc.Files[0]; !f.loaded || f.Added != 1 || len(f.Warnings) != 1 || f.Warnings[0].Line != 1 {
		t.Errorf("first file: %+v", f)
	}
	if f := doc.Files[diffBatch]; f.loaded || len(f.Warnings) != 0 {
		t.Errorf("file of the failed batch: %+v", f)
	}
	reviewDiff = diff
	d, err := doc.fileDiff(context.Background(), 1)
	if err != nil || !strings.Contains(d, "+see https://example.com/new") {
		t.Errorf("file diff: %v\n%s", err, d)
	}
}
