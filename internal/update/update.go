// Package update checks for new ctxtra releases and for new commits of the
// pinned sources that have check-updates on.
//
// Sessions never wait on the network: the hook shows the results that
// state.json has from earlier checks, and starts a check in a detached
// process when one is due (StartDue). The app and doctor in a terminal
// start one too. The check writes its results for the next session. A check reads only a release's version, notes and page, or
// a commit ID, and accepts nothing; for a source with subdir it fetches the branch into
// ctxtra's cache, to tell whether anything changed under subdir.
package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	neturl "net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ctxtra/ctxtra/internal/catalog"
	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/detach"
	"github.com/ctxtra/ctxtra/internal/lock"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/source"
	"github.com/ctxtra/ctxtra/internal/state"
	"github.com/ctxtra/ctxtra/internal/term"
	"github.com/ctxtra/ctxtra/internal/yamlx"
)

const (
	// Interval is how long a check's result is used before the next session
	// starts another check.
	Interval = time.Hour
	// EnvOff set to anything but "" stops the checks that sessions start.
	EnvOff = "CTXTRA_NO_UPDATE_CHECK"
	// Releases is where users download ctxtra.
	Releases = "https://github.com/ctxtra/ctxtra/releases"

	brewUpgrade   = "brew upgrade atelpis/tap/ctxtra"
	brewUpgradeRC = "brew upgrade atelpis/tap/ctxtra-rc"
	goInstall     = "go install github.com/ctxtra/ctxtra/cmd/ctxtra@latest"
	curlInstall   = "ctxtra update"
)

// Variables for tests.
var (
	releaseURL = "https://api.github.com/repos/ctxtra/ctxtra/releases/latest"
	// releasesURL lists the releases, newest first and prereleases
	// included, for the ctxtra-rc formula.
	releasesURL    = "https://api.github.com/repos/ctxtra/ctxtra/releases?per_page=100"
	releaseTimeout = 10 * time.Second
	sourceTimeout  = 30 * time.Second
	claimWait      = 200 * time.Millisecond
	// resultWait limits how long a check waits for the lock to save a result.
	resultWait = 10 * time.Second
	now        = time.Now
	// spawn starts ctxtra with args without waiting for it.
	spawn = func(args []string) error { return detach.Start(executable(), args) }
)

// reRelease is a release version, or a release candidate (v0.6.0-rc.1):
// what goreleaser and go install report for a tag. Pseudo-versions, dirty
// builds and "dev" don't match.
var reRelease = regexp.MustCompile(`^v?(\d+)\.(\d+)\.(\d+)(?:-rc\.(\d+))?$`)

// version is a parsed release version. rc is 0 for a final release.
type version struct {
	core [3]int
	rc   int
}

// parse reads a release version.
func parse(v string) (version, bool) {
	m := reRelease.FindStringSubmatch(v)
	if m == nil {
		return version{}, false
	}
	var out version
	for i := range out.core {
		n, err := strconv.Atoi(m[i+1])
		if err != nil {
			return version{}, false
		}
		out.core[i] = n
	}
	if m[4] != "" {
		n, err := strconv.Atoi(m[4])
		if err != nil || n == 0 {
			return version{}, false
		}
		out.rc = n
	}
	return out, true
}

// IsRelease reports whether version is a release or a release candidate,
// which a check can compare with the latest one.
func IsRelease(version string) bool {
	_, ok := parse(version)
	return ok
}

// isCandidate reports whether version is a release candidate.
func isCandidate(version string) bool {
	v, ok := parse(version)
	return ok && v.rc != 0
}

// newer reports whether release version a is newer than b. A release
// candidate is older than its final release: v0.6.0-rc.2 < v0.6.0.
func newer(a, b string) bool {
	x, ok1 := parse(a)
	y, ok2 := parse(b)
	if !ok1 || !ok2 {
		return false
	}
	for i := range x.core {
		if x.core[i] != y.core[i] {
			return x.core[i] > y.core[i]
		}
	}
	switch {
	case x.rc == y.rc:
		return false
	case x.rc == 0:
		return true
	case y.rc == 0:
		return false
	}
	return x.rc > y.rc
}

// Config is what the checks need from the config.
type Config struct {
	// Releases is false when checks for new ctxtra releases are off.
	Releases bool
	// Sources are the sources to check for new commits.
	Sources []Source
}

// Source is a repo source that follows a branch or a tag, with update
// checks on.
type Source struct {
	Name, Remote string
	Ref          config.Ref
	Subdir       string
	// Accepted is the commit in the lock, "" when it has none for what the
	// source follows.
	Accepted string
}

// Follows is what the state of s is kept by: its branch or tag, and its
// subdir. A source that follows something else has another state.
func Follows(ref config.Ref, subdir string) string {
	f := ref.String()
	if sub := config.CleanSubdir(subdir); sub != "" {
		f += " subdir " + sub
	}
	return f
}

// StateKey is the key of source s in state.json: its remote's ID, the
// remote, and what it follows.
func StateKey(s *config.Source) (id, remote, follows string) {
	remote = s.Repo
	if config.IsLocalRepo(remote) {
		remote = filepath.Clean(paths.Expand(remote))
	}
	return source.ID(remote), remote, Follows(s.Ref, s.Subdir)
}

// FromConfig is what the checks need from c and its lock l: the release
// check unless check-releases is false, and every repo source that follows
// a branch or a tag and doesn't have check-updates: false. A source at a
// rev has nothing new to check, and one not on this machine isn't checked. A config that can't be read checks
// nothing: its check-releases: false may be what failed.
func FromConfig(c *config.Config, l *lock.Lock) Config {
	if slices.ContainsFunc(c.Errors, func(e *yamlx.Error) bool { return e.Out() == yamlx.OutFile }) {
		return Config{}
	}
	out := Config{Releases: c.CheckReleases == nil || *c.CheckReleases}
	for _, s := range c.Sources {
		if s.CheckUpdates != nil && !*s.CheckUpdates {
			continue
		}
		if src, ok := SourceOf(s, l); ok {
			out.Sources = append(out.Sources, src)
		}
	}
	return out
}

// SourceOf is the check of the source s of a config with the lock l, also
// when s has check-updates: false. ok is false for a source that has
// nothing to check: a dir source, one at a rev, one not on this machine or
// with errors.
func SourceOf(s *config.Source, l *lock.Lock) (src Source, ok bool) {
	if s.Broken() || s.Repo == "" || s.Ref.Kind == config.Rev || catalog.NotOnThisMachine(s) {
		return Source{}, false
	}
	_, remote, _ := StateKey(s)
	src = Source{Name: s.Name, Remote: remote, Ref: s.Ref, Subdir: config.CleanSubdir(s.Subdir)}
	if l != nil {
		if e := l.Entry(s.Name); e != nil && lock.Compare(e, s).Same() {
			src.Accepted = e.Commit
		}
	}
	return src, true
}

func (s Source) follows() string { return Follows(s.Ref, s.Subdir) }

// head is the newest commit of what s follows. For a branch with subdir,
// unchanged is the accepted commit when the files under subdir are the
// same at head; finding that out fetches the branch into the cache.
func (s Source) head(ctx context.Context) (head, unchanged string, err error) {
	r := source.Open(s.Remote)
	if s.Ref.Kind == config.Tag {
		head, err = r.TagHead(ctx, s.Ref.Name)
		return head, "", err
	}
	head, err = r.Head(ctx, s.Ref.Name)
	if err != nil || s.Subdir == "" || s.Accepted == "" || head == s.Accepted {
		return head, "", err
	}
	if _, err := r.FetchBranch(ctx, s.Ref.Name); err != nil {
		return "", "", err
	}
	was, err1 := r.TreeID(ctx, s.Accepted, s.Subdir)
	now, err2 := r.TreeID(ctx, head, s.Subdir)
	if err1 == nil && err2 == nil && was == now {
		unchanged = s.Accepted
	}
	return head, unchanged, nil
}

// StartDue starts a check in the background when one is due: the release
// check is on and this is a release build, or a source has check-updates
// on, and its last attempt is older than Interval. The background check
// checks only what this call claimed. It returns at once, with what the
// check claimed, or nil when it started none.
func StartDue(cfg Config, version string) (*Started, error) {
	if os.Getenv(EnvOff) != "" {
		return nil, nil
	}
	release := cfg.Releases && IsRelease(version)
	var claims []state.Claim
	for _, s := range cfg.Sources {
		claims = append(claims, state.Claim{Name: s.Name, ID: source.ID(s.Remote), URL: s.Remote, Follows: s.follows()})
	}
	if !release && len(claims) == 0 {
		return nil, nil
	}
	claimedRelease, claimed, claimedAt, err := state.ClaimChecks(release, claims, now, Interval, claimWait)
	if err != nil || !claimedRelease && len(claimed) == 0 {
		return nil, err
	}
	args := []string{"check-updates", "--background"}
	if claimedRelease {
		args = append(args, "--release")
	}
	for _, c := range claimed {
		args = append(args, "--source", c.Name)
	}
	if err := spawn(args); err != nil {
		// Recorded, so that doctor says why no result comes before the next
		// attempt: only on claims that no later check replaced, and without
		// making the session wait for the lock.
		msg := term.Sanitize("can't start the check: " + err.Error())
		mine := func(c *state.Check) {
			if c.Attempt.Equal(claimedAt) {
				c.Error = msg
			}
		}
		_ = state.ChangeWithin(claimWait, func(s *state.State) {
			if claimedRelease {
				mine(&s.Ctxtra.Check)
			}
			for _, c := range claimed {
				e := s.Get(c.ID, c.URL, c.Follows)
				mine(&e.Check)
				s.Put(c.ID, e)
			}
		})
		return nil, err
	}
	return &Started{at: claimedAt, release: claimedRelease, sources: claimed}, nil
}

// Started is a background check that StartDue started.
type Started struct {
	at      time.Time
	release bool
	sources []state.Claim
}

// Done reports whether st has a result for each check that s claimed. The
// background check records each result with an attempt later than the
// claim.
func (s *Started) Done(st state.State) bool {
	if s.release && !st.Ctxtra.Attempt.After(s.at) {
		return false
	}
	for _, c := range s.sources {
		if !st.Get(c.ID, c.URL, c.Follows).Attempt.After(s.at) {
			return false
		}
	}
	return true
}

// Available is the newer ctxtra release that an earlier check found, and
// the command that upgrades this ctxtra to it ("" when the install method
// is unknown). latest is "" when there is none.
func Available(cfg Config, st state.State, version string) (latest, command string) {
	latest = st.Ctxtra.Latest
	if !cfg.Releases || !newer(latest, version) {
		return "", ""
	}
	// A release candidate found by a ctxtra-rc install isn't offered to a
	// ctxtra that was installed from another channel since.
	exe := executable()
	if isCandidate(latest) && !candidates(exe) {
		return "", ""
	}
	return latest, upgradeCommand(exe)
}

// ReleaseNotice is the notice about a newer ctxtra release that an earlier
// check found, or "". The command to upgrade, when known, is on a second
// line.
func ReleaseNotice(cfg Config, st state.State, version string) string {
	latest, command := Available(cfg, st, version)
	if latest == "" {
		return ""
	}
	n := fmt.Sprintf("ctxtra update %s is available - %s", latest, Releases)
	if command != "" {
		n += "\nrun `" + command + "` to update."
	}
	return n
}

// Method is how a ctxtra was installed, as far as its path tells.
type Method int

const (
	// Other is an install that ctxtra has no upgrade command for, such as a
	// downloaded binary.
	Other Method = iota
	Homebrew
	// HomebrewRC is the ctxtra-rc formula, which follows release candidates.
	HomebrewRC
	GoInstall
	// CurlInstall is the binary that install.sh keeps in ~/.local/lib/ctxtra.
	CurlInstall
)

// Installed is how the running ctxtra was installed, and its path with
// symlinks resolved.
func Installed() (Method, string) {
	exe := executable()
	real, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return Other, exe
	}
	return method(real), real
}

// upgradeCommand is the command that upgrades the ctxtra at exe, when its
// install method is known.
func upgradeCommand(exe string) string {
	real, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return ""
	}
	return UpgradeCommand(method(real))
}

// UpgradeCommand is the command that upgrades a ctxtra installed with m, or
// "" when ctxtra has none.
func UpgradeCommand(m Method) string {
	switch m {
	case Homebrew:
		return brewUpgrade
	case HomebrewRC:
		return brewUpgradeRC
	case GoInstall:
		return goInstall
	case CurlInstall:
		return curlInstall
	}
	return ""
}

// method is how the ctxtra at real, a path without symlinks, was installed.
func method(real string) Method {
	switch {
	case inCellar(real, "ctxtra"):
		return Homebrew
	case inCellar(real, "ctxtra-rc"):
		return HomebrewRC
	}
	home, homeErr := os.UserHomeDir()
	if homeErr == nil {
		dir, err := filepath.EvalSymlinks(filepath.Join(home, ".local", "lib", "ctxtra"))
		if err == nil && real == filepath.Join(dir, "ctxtra") {
			return CurlInstall
		}
	}
	gobin := os.Getenv("GOBIN")
	if gobin == "" {
		gopath := filepath.SplitList(os.Getenv("GOPATH"))
		if len(gopath) > 0 && gopath[0] != "" {
			gobin = filepath.Join(gopath[0], "bin")
		} else if homeErr == nil {
			gobin = filepath.Join(home, "go", "bin")
		}
	}
	if gobin != "" {
		if dir, err := filepath.EvalSymlinks(gobin); err == nil && dir == filepath.Dir(real) {
			return GoInstall
		}
	}
	return Other
}

// candidates reports whether the ctxtra at exe follows release candidates:
// it was installed with the ctxtra-rc formula.
func candidates(exe string) bool {
	real, err := filepath.EvalSymlinks(exe)
	return err == nil && inCellar(real, "ctxtra-rc")
}

// inCellar reports whether path is in the Homebrew Cellar folder of formula.
func inCellar(path, formula string) bool {
	sep := string(filepath.Separator)
	return strings.Contains(path, sep+"Cellar"+sep+formula+sep)
}

// executable is detach.Executable; a variable for tests.
var executable = detach.Executable

// Result is what one check found.
type Result struct {
	Release bool   // the release check, else a source's
	Name    string // the source's name
	Latest  string // the latest release, or the source's commit
	// Unchanged is the accepted commit when Latest has the same files
	// under the source's subdir.
	Unchanged string
	At        time.Time
	Err       error
	order     int
}

// Selection is what a check checks: the release, when the release check is
// on, and the named sources, when they have check-updates on.
type Selection struct {
	Release bool
	Sources []string
}

// Run checks what sel selects, or with nil everything that is on, in
// parallel, and records the results. It returns them in config order, the
// release first, and the first error writing them.
func Run(ctx context.Context, cfg Config, version string, sel *Selection) ([]Result, error) {
	var (
		results []Result
		mu      sync.Mutex
		wg      sync.WaitGroup
		werr    error
	)
	add := func(r Result, err error) {
		mu.Lock()
		defer mu.Unlock()
		results = append(results, r)
		if err != nil && werr == nil {
			werr = err
		}
	}
	if cfg.Releases && (sel == nil || sel.Release) {
		wg.Go(func() {
			at := now()
			rel, err := latestRelease(ctx, version)
			add(Result{Release: true, Latest: rel.Tag, At: at, Err: err, order: -1}, state.RecordReleaseWithin(resultWait, func(r *state.Release) *state.ReleaseNotes {
				if Record(&r.Check, at, err) && err == nil {
					r.Latest = rel.Tag
					return &state.ReleaseNotes{Version: rel.Tag, Notes: rel.Body, URL: rel.URL}
				}
				return nil
			}))
		})
	}
	sem := make(chan struct{}, 4)
	for i, s := range cfg.Sources {
		if sel != nil && !slices.Contains(sel.Sources, s.Name) {
			continue
		}
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			r := Result{Name: s.Name, At: now(), Err: errNoTime, order: i}
			// A check that waited past the deadline doesn't ask the remote:
			// its error says why, not that the remote failed.
			if ctx.Err() == nil {
				r = checkSource(ctx, s, r)
			}
			add(r, recordSource(s, r))
		})
	}
	wg.Wait()
	slices.SortFunc(results, func(a, b Result) int { return a.order - b.order })
	return results, werr
}

// CheckNow checks source s now, for a user who asked, and records the
// result as Run does. A check that ctx cancelled records nothing.
func CheckNow(ctx context.Context, s Source) (Result, error) {
	r := checkSource(ctx, s, Result{Name: s.Name, At: now()})
	if ctx.Err() != nil {
		return r, ctx.Err()
	}
	return r, recordSource(s, r)
}

// checkSource asks the remote for the commit of s that r is about.
func checkSource(ctx context.Context, s Source, r Result) Result {
	ctx, cancel := context.WithTimeout(ctx, sourceTimeout)
	defer cancel()
	r.Latest, r.Unchanged, r.Err = s.head(ctx)
	return r
}

// recordSource writes r, the result of a check of s, to the state.
func recordSource(s Source, r Result) error {
	return state.UpdateWithin(resultWait, source.ID(s.Remote), s.Remote, s.follows(), func(e *state.Source) {
		if Record(&e.Check, r.At, r.Err) && r.Err == nil {
			e.Head, e.Unchanged = r.Latest, r.Unchanged
		}
	})
}

// Record sets the result of a check that started at at, and reports whether
// it did. A check that started later has the newer result, so the result
// of one that started earlier and ended after it is dropped, however long
// it took (a laptop can sleep during a check). An attempt later than now is
// from before the clock went back: it doesn't count.
func Record(c *state.Check, at time.Time, err error) bool {
	if c.Attempt.After(at) && !c.Attempt.After(now()) {
		return false
	}
	c.Attempt = at
	if err != nil {
		c.Error = term.Sanitize(err.Error())
		return true
	}
	c.Checked, c.Error = at, ""
	return true
}

// errNoTime is the result of a source check that a background check had no
// time left for.
var errNoTime = errors.New("not checked: the background check ran out of time")

// maxReleaseBytes limits the API's answer; a release is a few KB.
const maxReleaseBytes = 1 << 20

// maxReleasesBytes limits each page of the release list, which includes
// each release's notes.
const maxReleasesBytes = 16 << 20

// maxReleasePages limits how many pages of the release list a check reads.
const maxReleasePages = 5

// latestRelease asks GitHub for the latest ctxtra release: GitHub's latest
// release, which leaves prereleases out. A ctxtra installed with the
// ctxtra-rc formula takes the newer of that and the newest release
// candidate. Drafts are never listed. The version, the notes and the page
// are read from the answers.
func latestRelease(ctx context.Context, version string) (ghRelease, error) {
	var rel ghRelease
	if _, err := getJSON(ctx, releaseURL, version, maxReleaseBytes, &rel); err != nil {
		return ghRelease{}, err
	}
	if !IsRelease(rel.Tag) || isCandidate(rel.Tag) {
		return ghRelease{}, errors.New("GitHub's latest release has no version ctxtra can read")
	}
	if !candidates(executable()) {
		return rel, nil
	}
	rc, err := newestCandidate(ctx, version, rel.Tag)
	if err != nil {
		return ghRelease{}, err
	}
	if newer(rc.Tag, rel.Tag) {
		return rc, nil
	}
	return rel, nil
}

// Latest is the version of the latest ctxtra release, as a release check
// finds it for the running ctxtra, whose version is version.
func Latest(ctx context.Context, version string) (string, error) {
	rel, err := latestRelease(ctx, version)
	return rel.Tag, err
}

// Newer reports whether release version a is newer than b: false when
// either isn't a release version.
func Newer(a, b string) bool { return newer(a, b) }

// newestCandidate returns the newest release candidate in GitHub's list of
// releases, or none when it lists none. Other prereleases, which the
// ctxtra-rc formula doesn't follow, are skipped. The list is newest first,
// and tags are made in version order, so it ends with the page of the
// latest release, stable: what comes after it is older. A list that is
// longer than maxReleasePages before that page is an error, not a result.
func newestCandidate(ctx context.Context, version, stable string) (ghRelease, error) {
	var newest ghRelease
	url := releasesURL
	for range maxReleasePages {
		var rels []ghRelease
		next, err := getJSON(ctx, url, version, maxReleasesBytes, &rels)
		if err != nil {
			return ghRelease{}, err
		}
		end := next == ""
		for _, r := range rels {
			end = end || r.Tag == stable
			if isCandidate(r.Tag) && (newest.Tag == "" || newer(r.Tag, newest.Tag)) {
				newest = r
			}
		}
		if end {
			return newest, nil
		}
		url = next
	}
	return ghRelease{}, fmt.Errorf("GitHub lists more than %d pages of releases after the latest release", maxReleasePages)
}

// reNext is the next page in a Link header.
var reNext = regexp.MustCompile(`<([^>]+)>;\s*rel="next"`)

// ghRelease is the part of GitHub's answer about a release that is read.
type ghRelease struct {
	Tag  string `json:"tag_name"`
	Body string `json:"body"`
	URL  string `json:"html_url"`
}

// errTestAsksGitHub fails a release check in a test binary, the CLI's
// scripts included, that would ask GitHub: a test turns the check off or
// asks a local server.
var errTestAsksGitHub = errors.New("a test asked GitHub for the latest release: turn the release check off (check-releases: false)")

// asksGitHub reports whether a test binary would ask GitHub at u, in any
// case and with or without the trailing dot of a full domain name.
func asksGitHub(u *neturl.URL) bool {
	return testing.Testing() && strings.EqualFold(strings.TrimSuffix(u.Hostname(), "."), "api.github.com")
}

// getJSON reads GitHub's answer at url, at most limit bytes, into v. It
// returns the URL of the answer's next page, or "" when there is none.
func getJSON(ctx context.Context, url, version string, limit int64, v any) (next string, err error) {
	ctx, cancel := context.WithTimeout(ctx, releaseTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", err
	}
	if asksGitHub(req.URL) {
		return "", errTestAsksGitHub
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "ctxtra/"+version)
	client := &http.Client{CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if r.URL.Scheme != "https" || len(via) >= 3 {
			return errors.New("unexpected redirect")
		}
		if asksGitHub(r.URL) {
			return errTestAsksGitHub
		}
		return nil
	}}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", errors.New("GitHub didn't answer in time")
		}
		return "", fmt.Errorf("can't reach GitHub: %w", errors.Unwrap(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("GitHub answered %s", resp.Status)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, limit)).Decode(v); err != nil {
		return "", errors.New("GitHub's answer is not a release")
	}
	// A next page is followed only on the same server.
	if m := reNext.FindStringSubmatch(resp.Header.Get("Link")); m != nil {
		if u, err := neturl.Parse(m[1]); err == nil && u.Scheme == req.URL.Scheme && u.Host == req.URL.Host {
			next = u.String()
		}
	}
	return next, nil
}
