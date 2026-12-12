package cli

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/ctxtra/ctxtra/internal/lock"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/source"
	"github.com/ctxtra/ctxtra/internal/state"
	"github.com/ctxtra/ctxtra/internal/testenv"
	"github.com/ctxtra/ctxtra/internal/tui"
	"github.com/ctxtra/ctxtra/internal/update"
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

// reviewTeam reviews source team of the config as it is now.
func reviewTeam(t *testing.T) *reviewDoc {
	t.Helper()
	env := loadEnv()
	p, err := prepareReview(context.Background(), env, env.Catalog.Source("team"))
	if err != nil {
		t.Fatal(err)
	}
	if p.upToDate() {
		t.Fatal("up to date")
	}
	doc := buildReview(context.Background(), env, p, false)
	if !doc.Complete() {
		t.Fatalf("incomplete: %v", doc.Err)
	}
	return doc
}

func acceptTeam(t *testing.T, doc *reviewDoc) error {
	t.Helper()
	stateErr, err := acceptCommit(context.Background(), configFiles(), doc)
	if stateErr != nil {
		t.Fatal(stateErr)
	}
	return err
}

func teamState(t *testing.T) state.Source {
	t.Helper()
	id, remote, follows := update.StateKey(loadEnv().Config.Source("team"))
	return state.Load().Get(id, remote, follows)
}

func head(t *testing.T, dir string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func lockedCommit(t *testing.T) string {
	t.Helper()
	return loadEnv().Lock.Entry("team").Commit
}

// A stale accept: the config or the lock entry changed since the review
// read them. It fails with what changed, and the config and the lock stay
// as they are.
func TestAcceptStaleReview(t *testing.T) {
	for _, tc := range []struct {
		name   string
		config bool
		change func(t *testing.T, dir string)
	}{
		{"binding added while the dialog is open", true, func(t *testing.T, dir string) {
			if code, out, errOut := run("binding", "add", "more", "--instruction", "team:b.md"); code != 0 {
				t.Fatalf("binding add: %s%s", out, errOut)
			}
		}},
		{"the source's branch changed", true, func(t *testing.T, dir string) {
			testenv.Run(t, dir, "git", "branch", "next")
			cfg := paths.ConfigPath()
			b, _ := os.ReadFile(cfg)
			testenv.Write(t, cfg, strings.Replace(string(b), "branch: main", "branch: next", 1))
		}},
		{"the lock changed", false, func(t *testing.T, dir string) {
			testenv.Write(t, filepath.Join(dir, "a.md"), "A3")
			commitAll(t, dir)
			if code, out, errOut := runUpdate(t, "y\n"); code != 0 {
				t.Fatalf("other accept: %s%s", out, errOut)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, dir := reviewSetup(t, map[string]string{"b.md": "B"})
			testenv.Write(t, filepath.Join(dir, "a.md"), "A2")
			commitAll(t, dir)
			doc := reviewTeam(t)
			tc.change(t, dir)
			cfg, _ := os.ReadFile(paths.ConfigPath())
			lk := readLock(t)
			err := acceptTeam(t, doc)
			var stale *staleReviewError
			if !errors.As(err, &stale) || stale.config != tc.config {
				t.Fatalf("accept: %v", err)
			}
			want := "team changed since you reviewed it; review it again"
			if tc.config {
				want = "the config changed since you reviewed team; review it again"
			}
			if err.Error() != want {
				t.Errorf("error %q", err)
			}
			if now, _ := os.ReadFile(paths.ConfigPath()); string(now) != string(cfg) || readLock(t) != lk {
				t.Error("the config or the lock changed")
			}
		})
	}
}

// A config written during the review's fetch, before the review is built,
// was not read by the review: accepting fails.
func TestAcceptConfigChangedDuringFetch(t *testing.T) {
	h, dir := reviewSetup(t, map[string]string{"b.md": "B"})
	testenv.Write(t, filepath.Join(dir, "a.md"), "A2")
	commitAll(t, dir)
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(h, "bin")
	testenv.Write(t, filepath.Join(bin, "git"), "#!/bin/sh\ncase \" $* \" in *\" fetch \"*) printf '# changed\\n' >> '"+paths.ConfigPath()+"' ;; esac\nexec '"+git+"' \"$@\"\n")
	if err := os.Chmod(filepath.Join(bin, "git"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	lk := readLock(t)
	doc := reviewTeam(t)
	if cfg, _ := os.ReadFile(paths.ConfigPath()); !strings.Contains(string(cfg), "# changed") {
		t.Fatal("the fetch didn't change the config")
	}
	var stale *staleReviewError
	if err := acceptTeam(t, doc); !errors.As(err, &stale) || !stale.config {
		t.Fatalf("accept: %v", err)
	}
	if readLock(t) != lk {
		t.Error("the lock changed")
	}
}

// Accepting accepts the reviewed commit, not a newer one, without fetching
// (the remote is gone); records the commit it replaced; and keeps a
// dismissal of a commit that a later check found.
func TestAcceptReviewedCommit(t *testing.T) {
	h, dir := reviewSetup(t, nil)
	first := lockedCommit(t)
	testenv.Write(t, filepath.Join(dir, "a.md"), "A2")
	commitAll(t, dir)
	reviewed := head(t, dir)
	doc := reviewTeam(t)
	testenv.Write(t, filepath.Join(dir, "a.md"), "A3")
	commitAll(t, dir)
	newer := head(t, dir)
	id, remote, follows := update.StateKey(loadEnv().Config.Source("team"))
	if err := state.Update(id, remote, follows, func(e *state.Source) { e.Head, e.Dismissed = newer, newer }); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(h, "srv", "team")); err != nil {
		t.Fatal(err)
	}
	if err := acceptTeam(t, doc); err != nil {
		t.Fatal(err)
	}
	if got := lockedCommit(t); got != reviewed {
		t.Errorf("lock has %s, want the reviewed %s", got, reviewed)
	}
	if !source.Has(doc.Source.Repo, "", reviewed) {
		t.Error("the store doesn't have the reviewed commit")
	}
	if e := teamState(t); e.Dismissed != newer || e.Previous != first {
		t.Errorf("state %+v: want dismissed %s, previous %s", e, newer, first)
	}
}

// Accepting clears the dismissal of the reviewed commit.
func TestAcceptClearsItsDismissal(t *testing.T) {
	_, dir := reviewSetup(t, nil)
	testenv.Write(t, filepath.Join(dir, "a.md"), "A2")
	commitAll(t, dir)
	reviewed := head(t, dir)
	doc := reviewTeam(t)
	id, remote, follows := update.StateKey(doc.Source)
	if err := state.Update(id, remote, follows, func(e *state.Source) { e.Dismissed = reviewed }); err != nil {
		t.Fatal(err)
	}
	if err := acceptTeam(t, doc); err != nil {
		t.Fatal(err)
	}
	if e := teamState(t); e.Dismissed != "" {
		t.Errorf("dismissed %s", e.Dismissed)
	}
}

// hookReader runs before when it is first read, then reads r.
type hookReader struct {
	before func()
	r      io.Reader
}

func (h *hookReader) Read(p []byte) (int, error) {
	if h.before != nil {
		h.before()
		h.before = nil
	}
	return h.r.Read(p)
}

// The review shows B; a check then finds C, which another terminal
// dismisses. Dismissing B (the review's d, Home's d, the CLI's no) dismisses
// nothing and says C was found; dismissing B before C was found and
// dismissed ends the same. The lock doesn't change.
func TestDismissGuarded(t *testing.T) {
	for _, by := range []string{"review", "home", "cli"} {
		for _, first := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s first %v", by, first), func(t *testing.T) {
				_, dir := reviewSetup(t, nil)
				accepted := lockedCommit(t)
				testenv.Write(t, filepath.Join(dir, "a.md"), "A2")
				commitAll(t, dir)
				b := head(t, dir)
				src := loadEnv().Config.Source("team")
				id, remote, follows := update.StateKey(src)
				var c string
				other := func() {
					testenv.Write(t, filepath.Join(dir, "a.md"), "A3")
					commitAll(t, dir)
					c = head(t, dir)
					if err := state.Update(id, remote, follows, func(e *state.Source) { e.Head = c }); err != nil {
						t.Fatal(err)
					}
					if newer, err := dismissCommit(src, c, accepted); err != nil || newer != "" {
						t.Fatalf("dismiss C: %q %v", newer, err)
					}
				}
				lk := readLock(t)
				var newer, out string
				switch by {
				case "cli":
					var o, e bytes.Buffer
					s := newSources(IO{In: strings.NewReader("n\n"), Out: &o, Err: &e})
					if !first {
						s.in = bufio.NewReader(&hookReader{before: other, r: strings.NewReader("n\n")})
					}
					s.prompt = true
					if code := s.update([]string{"team"}, false, false); code != 0 {
						t.Fatalf("update: %s%s", &o, &e)
					}
					out = o.String()
				default:
					if err := state.Update(id, remote, follows, func(e *state.Source) { e.Head = b }); err != nil {
						t.Fatal(err)
					}
					doc := reviewTeam(t)
					if !doc.CanDismiss() {
						t.Fatal("no dismiss")
					}
					// Home shows the row of the snapshot read before the
					// other check.
					row := sourceRow(t, "team")
					if row.Head.String() != source.Short(b) {
						t.Fatalf("Home shows %s, want B %s", row.Head, source.Short(b))
					}
					if !first {
						other()
					}
					var err error
					if by == "review" {
						newer, err = dismissReview(doc)
					} else {
						var line tui.Line
						line, err = (tuiBackend{}).DismissHead(t.Context(), &row)
						if line.String() == source.Short(c) {
							newer = c
						} else {
							newer = line.String()
						}
					}
					if err != nil {
						t.Fatal(err)
					}
				}
				if first {
					if got := teamState(t).Dismissed; got != b {
						t.Fatalf("dismissed %s, want B %s", got, b)
					}
					other()
				} else {
					wantNewer := c
					if by == "cli" {
						wantNewer = ""
						if !strings.Contains(out, source.Short(b)+" is not dismissed: a check found a newer commit of team, "+source.Short(c)) {
							t.Errorf("output:\n%s", out)
						}
					}
					if newer != wantNewer {
						t.Errorf("newer %q, want %q", newer, wantNewer)
					}
				}
				if got := teamState(t).Dismissed; got != c {
					t.Errorf("dismissed %s, want C %s", got, c)
				}
				if readLock(t) != lk {
					t.Error("the lock changed")
				}
			})
		}
	}
}

// With the head at the accepted commit, Home's d dismisses the commit
// shown; a new source or a changed ref has no dismissal.
func TestDismissUpToDateAndNoDismiss(t *testing.T) {
	_, dir := reviewSetup(t, nil)
	accepted := lockedCommit(t)
	src := loadEnv().Config.Source("team")
	id, remote, follows := update.StateKey(src)
	if err := state.Update(id, remote, follows, func(e *state.Source) { e.Head = accepted }); err != nil {
		t.Fatal(err)
	}
	testenv.Write(t, filepath.Join(dir, "a.md"), "A2")
	commitAll(t, dir)
	b := head(t, dir)
	if _, err := dismissHead("team", remote, "branch main", "other", b); err == nil || teamState(t).Dismissed != "" {
		t.Fatalf("dismissed for another accepted commit: %v", err)
	}
	if _, err := dismissHead("team", remote+"-fork", "branch main", accepted, b); err == nil || teamState(t).Dismissed != "" {
		t.Fatalf("dismissed for another repository: %v", err)
	}
	if newer, err := dismissHead("team", remote, "branch main", accepted, b); err != nil || newer != "" || teamState(t).Dismissed != b {
		t.Fatalf("dismiss: %q %v, state %+v", newer, err, teamState(t))
	}
	testenv.Run(t, dir, "git", "branch", "next")
	cfg := paths.ConfigPath()
	text, _ := os.ReadFile(cfg)
	testenv.Write(t, cfg, strings.Replace(string(text), "branch: main", "branch: next", 1))
	doc := reviewTeam(t)
	if !doc.RefChanged || doc.CanDismiss() {
		t.Fatalf("changed ref: can dismiss %v", doc.CanDismiss())
	}
	if _, err := dismissReview(doc); err == nil {
		t.Error("dismissed a changed ref's review")
	}
	if _, err := dismissHead("team", remote, "branch main", accepted, b); err == nil {
		t.Error("Home dismissed for a changed ref")
	}
}

func appReviewTeam(t *testing.T) (*prepared, *reviewDoc) {
	t.Helper()
	p, doc, stateErr, err := appReview(context.Background(), "team")
	if err != nil || stateErr != nil {
		t.Fatalf("review: %v %v", err, stateErr)
	}
	return p, doc
}

// The app's review records its fetch as a check: Home showed B, the review
// fetched C. Accepting C leaves no update; dismissing C offers B no more.
func TestAppReviewRecordsItsFetch(t *testing.T) {
	for _, accept := range []bool{true, false} {
		t.Run(fmt.Sprint("accept ", accept), func(t *testing.T) {
			_, dir := reviewSetup(t, nil)
			testenv.Write(t, filepath.Join(dir, "a.md"), "A2")
			commitAll(t, dir)
			b := head(t, dir)
			src := loadEnv().Config.Source("team")
			id, remote, follows := update.StateKey(src)
			if err := state.Update(id, remote, follows, func(e *state.Source) { e.Head = b }); err != nil {
				t.Fatal(err)
			}
			testenv.Write(t, filepath.Join(dir, "a.md"), "A3")
			commitAll(t, dir)
			c := head(t, dir)
			_, doc := appReviewTeam(t)
			if doc == nil || doc.Commit != c || teamState(t).Head != c {
				t.Fatalf("review of %v, state %+v; want %s", doc, teamState(t), c)
			}
			if accept {
				if err := acceptTeam(t, doc); err != nil {
					t.Fatal(err)
				}
			} else if newer, err := dismissReview(doc); err != nil || newer != "" {
				t.Fatalf("dismiss: %q %v", newer, err)
			}
			if e := teamState(t); e.New(lockedCommit(t)) {
				t.Errorf("an update is offered: %+v", e)
			}
		})
	}
}

// A check that started after the review's fetch keeps its result; a failed
// fetch records nothing.
func TestAppReviewKeepsALaterCheck(t *testing.T) {
	_, dir := reviewSetup(t, nil)
	testenv.Write(t, filepath.Join(dir, "a.md"), "A2")
	commitAll(t, dir)
	env := loadEnv()
	p, err := prepareReview(context.Background(), env, env.Catalog.Source("team"))
	if err != nil {
		t.Fatal(err)
	}
	src := env.Config.Source("team")
	id, remote, follows := update.StateKey(src)
	later := p.started.Add(time.Millisecond)
	if err := state.Update(id, remote, follows, func(e *state.Source) {
		update.Record(&e.Check, later, nil)
		e.Head = "later"
	}); err != nil {
		t.Fatal(err)
	}
	if err := recordReview(p); err != nil {
		t.Fatal(err)
	}
	if e := teamState(t); e.Head != "later" || !e.Attempt.Equal(later) {
		t.Errorf("state %+v", e)
	}

	before, _ := os.ReadFile(state.Path())
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, _, _, err := appReview(ctx, "team"); err == nil {
		t.Fatal("a cancelled review worked")
	}
	if after, _ := os.ReadFile(state.Path()); string(after) != string(before) {
		t.Errorf("a cancelled fetch changed the state:\n%s", after)
	}
}

// A commit that changes only other folders than the source's subdir is up
// to date, and recorded so that no update is offered.
func TestAppReviewOtherFolders(t *testing.T) {
	h := testenv.Home(t)
	url, dir := teamRepo(t, h, "team", map[string]string{"sub/a.md": "A", "other/b.md": "B"})
	testenv.Config(t, h, "schema: ctxtra/config/v1\ncheck-releases: false\n")
	if code, out, errOut := run("source", "add", "--repo", url, "--subdir", "sub", "--name", "team"); code != 0 {
		t.Fatalf("add: %s%s", out, errOut)
	}
	testenv.Write(t, filepath.Join(dir, "other/b.md"), "B2")
	commitAll(t, dir)
	p, doc := appReviewTeam(t)
	if doc != nil || !p.upToDate() {
		t.Fatalf("reviewed %+v", doc)
	}
	if e := teamState(t); e.Head != head(t, dir) || e.Unchanged != lockedCommit(t) || e.New(lockedCommit(t)) {
		t.Errorf("state %+v", e)
	}
}

// The accepted commit on another branch than the lock entry's opens a
// review that changes no file.
func TestAppReviewChangedBranch(t *testing.T) {
	_, dir := reviewSetup(t, nil)
	testenv.Run(t, dir, "git", "branch", "next")
	cfg := paths.ConfigPath()
	text, _ := os.ReadFile(cfg)
	testenv.Write(t, cfg, strings.Replace(string(text), "branch: main", "branch: next", 1))
	_, doc := appReviewTeam(t)
	if doc == nil || !doc.Complete() || !doc.RefChanged || doc.Commit != lockedCommit(t) || doc.Summary != noFilesChanged {
		t.Fatalf("review %+v", doc)
	}
	if err := acceptTeam(t, doc); err != nil {
		t.Fatal(err)
	}
	if e := loadEnv().Lock.Entry("team"); e.Ref.Name != "next" {
		t.Errorf("lock entry %+v", e)
	}
}

// Check now checks one source, also with check-updates: false, and not a
// rev source or one whose config entry isn't its lock entry.
func TestCheckNow(t *testing.T) {
	_, dir := reviewSetup(t, nil)
	cfg := paths.ConfigPath()
	text, _ := os.ReadFile(cfg)
	testenv.Write(t, cfg, strings.Replace(string(text), "branch: main", "branch: main\n    check-updates: false", 1))
	testenv.Write(t, filepath.Join(dir, "a.md"), "A2")
	commitAll(t, dir)
	res, err := checkNow(context.Background(), "team")
	if err != nil || res.Err != nil || res.Latest != head(t, dir) || teamState(t).Head != head(t, dir) {
		t.Fatalf("check: %+v %v, state %+v", res, err, teamState(t))
	}
	if cfgNow, _ := os.ReadFile(cfg); !strings.Contains(string(cfgNow), "check-updates: false") {
		t.Error("the config lost check-updates: false")
	}
	before := teamState(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := checkNow(ctx, "team"); err == nil || teamState(t) != before {
		t.Errorf("cancelled check: %v, state %+v", err, teamState(t))
	}
	if err := os.Rename(dir, dir+"-away"); err != nil {
		t.Fatal(err)
	}
	res, err = checkNow(context.Background(), "team")
	if e := teamState(t); err != nil || res.Err == nil || e.Error == "" || e.Head != before.Head {
		t.Errorf("failed check: %+v %v, state %+v", res, err, e)
	}
	if err := os.Rename(dir+"-away", dir); err != nil {
		t.Fatal(err)
	}
	testenv.Write(t, cfg, strings.Replace(string(text), "branch: main", "branch: next", 1))
	if _, err := checkNow(context.Background(), "team"); err == nil || !strings.Contains(err.Error(), "review it") {
		t.Errorf("changed branch: %v", err)
	}
	testenv.Write(t, cfg, strings.Replace(string(text), "branch: main", "rev: "+lockedCommit(t), 1))
	if _, err := checkNow(context.Background(), "team"); err == nil || !strings.Contains(err.Error(), "edit rev") {
		t.Errorf("rev: %v", err)
	}
}

// Accepting C after dismissing B clears the dismissal.
func TestAcceptClearsAnOlderDismissal(t *testing.T) {
	_, dir := reviewSetup(t, nil)
	testenv.Write(t, filepath.Join(dir, "a.md"), "A2")
	commitAll(t, dir)
	if code, out, errOut := runUpdate(t, "n\n"); code != 0 || teamState(t).Dismissed != head(t, dir) {
		t.Fatalf("no: %s%s", out, errOut)
	}
	testenv.Write(t, filepath.Join(dir, "a.md"), "A3")
	commitAll(t, dir)
	if code, out, errOut := runUpdate(t, "y\n"); code != 0 || lockedCommit(t) != head(t, dir) {
		t.Fatalf("yes: %s%s", out, errOut)
	}
	if e := teamState(t); e.Dismissed != "" {
		t.Errorf("still dismissed: %+v", e)
	}
}

// A new source has no dismissal, and a failed review fetch records nothing.
func TestNoDismissForANewSourceAndFailedFetch(t *testing.T) {
	h, _ := reviewSetup(t, nil)
	other, _ := teamRepo(t, h, "other", map[string]string{"a.md": "O", "skills/x/SKILL.md": "---\ndescription: X.\n---\n"})
	cfg := paths.ConfigPath()
	text, _ := os.ReadFile(cfg)
	e := loadEnv().Lock.Entry("team")
	testenv.Write(t, cfg, strings.Replace(string(text), e.Repo, other, 1))
	_, doc := appReviewTeam(t)
	if doc == nil || doc.Kind != reviewNewSource || doc.CanDismiss() {
		t.Fatalf("new source: %+v", doc)
	}
	if _, err := dismissReview(doc); err == nil {
		t.Error("dismissed a new source")
	}
	before, _ := os.ReadFile(state.Path())
	testenv.Write(t, cfg, strings.Replace(string(text), e.Repo, other+"-gone", 1))
	if _, _, _, err := appReview(context.Background(), "team"); err == nil {
		t.Fatal("a review of a missing repository worked")
	}
	if after, _ := os.ReadFile(state.Path()); string(after) != string(before) {
		t.Errorf("a failed fetch changed the state:\n%s", after)
	}
}

// A file that becomes a folder: its old path selects the folder's files in
// the first batch's diff. Each file keeps the warnings of its first
// section, also in the output, and its diff is that section.
func TestReviewFileBecomesFolder(t *testing.T) {
	_, dir := reviewSetup(t, map[string]string{"foo": "plain"})
	if err := os.Remove(filepath.Join(dir, "foo")); err != nil {
		t.Fatal(err)
	}
	for i := range diffBatch + 5 {
		testenv.Write(t, filepath.Join(dir, fmt.Sprintf("foo/f%03d.md", i)), fmt.Sprintf("line %d\n", i))
	}
	last := fmt.Sprintf("foo/f%03d.md", diffBatch+4)
	testenv.Write(t, filepath.Join(dir, last), "see https://example.com/late\n")
	commitAll(t, dir)
	env := loadEnv()
	p, err := prepareReview(context.Background(), env, env.Catalog.Source("team"))
	if err != nil {
		t.Fatal(err)
	}
	doc := buildReview(context.Background(), env, p, true)
	i := slices.IndexFunc(doc.Files, func(f reviewFile) bool { return f.Path == last })
	if !doc.Complete() || i < diffBatch {
		t.Fatalf("complete %v, %s at %d", doc.Complete(), last, i)
	}
	if f := doc.Files[i]; len(f.Warnings) != 1 || f.Added != 1 {
		t.Errorf("%s: %+v", last, f)
	}
	d, err := doc.fileDiff(context.Background(), i)
	if err != nil || strings.Count(d, "diff --git") != 1 || !strings.Contains(d, "+see https://example.com/late") {
		t.Errorf("file diff: %v\n%s", err, d)
	}
	var o, e bytes.Buffer
	s := newSources(IO{In: strings.NewReader(""), Out: &o, Err: &e})
	s.full = true
	if code := s.update([]string{"team"}, true, false); code != 0 {
		t.Fatalf("update: %s%s", &o, &e)
	}
	if n := strings.Count(o.String(), "warning: line 1: new URL: https://example.com/late"); n != 1 {
		t.Errorf("%d warnings in\n%s", n, o.String())
	}
}

// A rename within a batch: the file's diff is the rename that was checked.
func TestReviewRenameDiff(t *testing.T) {
	text := strings.Repeat("same line\n", 20)
	_, dir := reviewSetup(t, map[string]string{"skills/x/old.md": text})
	if err := os.Remove(filepath.Join(dir, "skills/x/old.md")); err != nil {
		t.Fatal(err)
	}
	testenv.Write(t, filepath.Join(dir, "skills/x/new.md"), text+"one more\n")
	commitAll(t, dir)
	doc := reviewTeam(t)
	i := slices.IndexFunc(doc.Files, func(f reviewFile) bool { return f.Path == "skills/x/new.md" })
	if i < 0 {
		t.Fatalf("files %+v", doc.Files)
	}
	d, err := doc.fileDiff(context.Background(), i)
	if err != nil {
		t.Fatal(err)
	}
	added := 0
	walkDiff(d, func(l diffLine) {
		if l.added {
			added++
		}
	})
	if !strings.Contains(d, "rename from") {
		t.Fatalf("not a rename:\n%s", d)
	}
	if f := doc.Files[i]; added != f.Added {
		t.Errorf("the diff adds %d lines, the review counted %d:\n%s", added, f.Added, d)
	}
}

// A used symlink that becomes a regular file: its diff has the removed link
// and the added text. A pure rename's diff is the rename, for both paths;
// a mode change of a file with a quoted name is its section.
func TestReviewFileDiffSections(t *testing.T) {
	_, dir := reviewSetup(t, map[string]string{"skills/x/target.md": "T", "skills/x/moved.md": "same\n", "skills/x/café.md": "C",
		"skills/x/plain.md": "other\n"})
	if err := os.Symlink("target.md", filepath.Join(dir, "skills/x/link.md")); err != nil {
		t.Fatal(err)
	}
	commitAll(t, dir)
	if code, out, errOut := runUpdate(t, "y\n"); code != 0 {
		t.Fatalf("accept the link: %s%s", out, errOut)
	}
	if err := os.Remove(filepath.Join(dir, "skills/x/link.md")); err != nil {
		t.Fatal(err)
	}
	testenv.Write(t, filepath.Join(dir, "skills/x/link.md"), "now text\n")
	testenv.Run(t, dir, "git", "mv", "skills/x/moved.md", "skills/x/renamed.md")
	testenv.Run(t, dir, "git", "mv", "skills/x/plain.md", "skills/x/ünï.md")
	if err := os.Chmod(filepath.Join(dir, "skills/x/café.md"), 0o755); err != nil {
		t.Fatal(err)
	}
	commitAll(t, dir)
	doc := reviewTeam(t)
	for path, want := range map[string]string{"skills/x/link.md": "+now text", "skills/x/renamed.md": "rename to skills/x/renamed.md",
		"skills/x/moved.md": "rename from skills/x/moved.md", "skills/x/café.md": "new mode 100755", "skills/x/ünï.md": "rename from skills/x/plain.md"} {
		i := slices.IndexFunc(doc.Files, func(f reviewFile) bool { return f.Path == path })
		if i < 0 {
			t.Fatalf("no %s in %+v", path, doc.Files)
		}
		d, err := doc.fileDiff(context.Background(), i)
		if err != nil || !strings.Contains(d, want) {
			t.Errorf("%s: %v\n%s", path, err, d)
		}
	}
}

// The branch went back to C, an ancestor of the reviewed B, and the user
// dismissed C: accepting B keeps C dismissed.
func TestAcceptKeepsADismissedHeadItContinues(t *testing.T) {
	_, dir := reviewSetup(t, nil)
	testenv.Write(t, filepath.Join(dir, "a.md"), "A2")
	commitAll(t, dir)
	c := head(t, dir)
	testenv.Write(t, filepath.Join(dir, "a.md"), "A3")
	commitAll(t, dir)
	doc := reviewTeam(t)
	id, remote, follows := update.StateKey(doc.Source)
	if err := state.Update(id, remote, follows, func(e *state.Source) { e.Head, e.Dismissed = c, c }); err != nil {
		t.Fatal(err)
	}
	if err := acceptTeam(t, doc); err != nil {
		t.Fatal(err)
	}
	if e := teamState(t); e.Dismissed != c {
		t.Errorf("state %+v: want %s dismissed", e, c)
	}
}
