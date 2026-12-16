package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/ctxtra/ctxtra/internal/hook"
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/setup"
	"github.com/ctxtra/ctxtra/internal/state"
	"github.com/ctxtra/ctxtra/internal/tui"
	"github.com/ctxtra/ctxtra/internal/update"
)

// The star request shows after this much use, and "not now" waits this
// long.
const (
	starAfter     = 7 * 24 * time.Hour
	starAfterRuns = 20
	starLater     = 30 * 24 * time.Hour
)

const (
	repoURL = "https://github.com/ctxtra/ctxtra"
	siteURL = "https://ctxtra.dev"
	// ghStarred is the GitHub API path of the user's star of ctxtra.
	ghStarred = "user/starred/ctxtra/ctxtra"
)

// starRun is what the app remembers about the star request while it runs.
type starRun struct {
	mu sync.Mutex
	// first is set when this run recorded when ctxtra was first set up: it
	// is the app's first run with a setup, which never asks.
	first bool
}

func (r *starRun) setFirst() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.first = true
}

func (r *starRun) isFirst() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.first
}

// aboutData is the app's version, release and star, for About.
func (b tuiBackend) aboutData(env *resolve.Env) tui.AboutData {
	d := tui.AboutData{Version: tui.NewLine(b.version), CanUpdate: installMethod() == update.CurlInstall}
	cfg := update.FromConfig(env.Config, env.Lock)
	st := state.Load()
	if latest, command := update.Available(cfg, st, b.version); latest != "" {
		// The app never tells the user to run a ctxtra command, such as
		// ctxtra update for the curl installer: it updates that itself.
		if strings.HasPrefix(command, "ctxtra ") {
			command = ""
		}
		r := &tui.NewRelease{Version: tui.NewLine(latest), Command: tui.NewLine(command)}
		if n := state.LoadReleaseNotes(); n.Version == latest {
			r.Notes, r.URL = tui.NewText(n.Notes), tui.NewLine(n.URL)
		}
		d.Release = r
	}
	switch {
	case !cfg.Releases:
		d.Checks = tui.ChecksOff
	case !update.IsRelease(b.version):
		d.Checks = tui.ChecksDev
	default:
		d.Checked = st.Ctxtra.Checked
	}
	d.Star = b.starData(time.Now())
	return d
}

// installWords names an install method.
func installWords(m update.Method) string {
	switch m {
	case update.Homebrew:
		return "Homebrew"
	case update.HomebrewRC:
		return "Homebrew, the ctxtra-rc formula"
	case update.GoInstall:
		return "go install"
	case update.CurlInstall:
		return "the curl installer"
	}
	return ""
}

// starData is whether About asks for a star. The first time the app sees a
// setup, it records when ctxtra was first set up: setup.json's time, or
// now for a setup from an earlier version, which has none.
func (b tuiBackend) starData(now time.Time) tui.StarData {
	r, err := state.LoadStarRequest()
	if err != nil {
		return tui.StarData{}
	}
	d := tui.StarData{Starred: r.Starred}
	if b.star == nil {
		return d
	}
	if r.Since.IsZero() {
		setups, _, _ := state.LoadSetups()
		since := setups.First
		if since.IsZero() && anyAgentSetUp(setups) {
			since = now
		}
		if !since.IsZero() {
			b.star.setFirst()
			_ = state.ChangeStarRequest(func(r *state.StarRequest) {
				if r.Since.IsZero() {
					r.Since = since
				}
			})
		}
		return d
	}
	d.Ask = !b.star.isFirst() && starDue(r, now, hookRunCount)
	return d
}

// starDue reports whether the star request shows: ctxtra was set up at
// least starAfter ago and has run at least starAfterRuns hooks, the user
// didn't star it or answer "don't ask again", and "not now" was at least
// starLater ago. runs counts the hook runs; it is called last, as it reads
// the log.
func starDue(r state.StarRequest, now time.Time, runs func() int) bool {
	return !r.Never && !r.Starred && !r.Since.IsZero() && now.Sub(r.Since) >= starAfter &&
		(r.Later.IsZero() || now.Sub(r.Later) >= starLater) && runs() >= starAfterRuns
}

// hookRunCount is the number of hook runs in the log and the rotated log, of
// any agent in any folder.
func hookRunCount() int {
	n := 0
	hook.Runs("", func(hook.Entry) { n++ })
	return n
}

// anyAgentSetUp reports whether setup set up an agent; its MCP entries don't count.
func anyAgentSetUp(s state.Setups) bool {
	for name, ps := range s.Installed {
		if len(ps) > 0 && !strings.HasSuffix(name, setup.MCPKey("")) {
			return true
		}
	}
	return false
}

func (b tuiBackend) StarLater(context.Context) error {
	return state.ChangeStarRequest(func(r *state.StarRequest) { r.Later = time.Now() })
}

func (b tuiBackend) StarNever(context.Context) error {
	return state.ChangeStarRequest(func(r *state.StarRequest) { r.Never = true })
}

func (b tuiBackend) CheckStar(ctx context.Context) (bool, error) {
	r, err := state.LoadStarRequest()
	if err != nil || r.Starred {
		return r.Starred, err
	}
	starred, err := starWithGH(ctx, false)
	if errors.Is(err, errNoGH) {
		return false, nil
	}
	return starred, err
}

func (b tuiBackend) RecordStar(context.Context) error {
	return state.ChangeStarRequest(func(r *state.StarRequest) { r.Starred = true })
}

// Star stars ctxtra through gh when gh is signed in to github.com, else
// opens its GitHub page in the browser. gh's token is never read: its
// output is discarded.
func (b tuiBackend) Star(ctx context.Context) (tui.Starred, error) {
	already, err := starWithGH(ctx, true)
	if errors.Is(err, errNoGH) {
		return tui.StarOpened, openBrowser(repoURL)
	}
	if err != nil {
		return 0, err
	}
	res := tui.StarDone
	if already {
		res = tui.StarAlready
	}
	return res, state.ChangeStarRequest(func(r *state.StarRequest) { r.Starred = true })
}

// errNoGH is gh that isn't installed or isn't signed in to github.com.
var errNoGH = errors.New("gh isn't signed in to github.com")

// ghTimeout limits each gh call.
const ghTimeout = 30 * time.Second

// starWithGH checks for an existing star and, when requested, adds it.
func starWithGH(ctx context.Context, add bool) (already bool, err error) {
	gh, err := exec.LookPath("gh")
	if err != nil {
		return false, errNoGH
	}
	run := func(args ...string) (string, error) {
		ctx, cancel := context.WithTimeout(ctx, ghTimeout)
		defer cancel()
		cmd := exec.CommandContext(ctx, gh, args...)
		cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1")
		errOut := &capped{max: 4 << 10}
		cmd.Stdout, cmd.Stderr = io.Discard, errOut
		err := cmd.Run()
		return errOut.String(), err
	}
	if _, err := run("auth", "token", "--hostname", "github.com"); err != nil {
		return false, errNoGH
	}
	out, err := run("api", "--hostname", "github.com", ghStarred)
	if err == nil {
		return true, nil
	}
	// A token that GitHub no longer takes is no sign-in.
	if strings.Contains(out, "HTTP 401") {
		return false, errNoGH
	}
	if !strings.Contains(out, "HTTP 404") {
		return false, ghError(out, err)
	}
	if !add {
		return false, nil
	}
	if out, err := run("api", "--hostname", "github.com", "--method", "PUT", ghStarred); err != nil {
		return false, ghError(out, err)
	}
	return false, nil
}

// ghError is a failed gh call: the last line gh wrote, else how it ended.
func ghError(out string, err error) error {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if l := strings.TrimSpace(lines[len(lines)-1]); l != "" {
		return errors.New("gh: " + strings.TrimPrefix(l, "gh: "))
	}
	return errors.New("gh: " + err.Error())
}

// capped keeps the first max bytes written to it.
type capped struct {
	b   []byte
	max int
}

func (c *capped) Write(p []byte) (int, error) {
	if n := c.max - len(c.b); n > 0 {
		c.b = append(c.b, p[:min(n, len(p))]...)
	}
	return len(p), nil
}

func (c *capped) String() string { return string(c.b) }

// OpenPage opens ctxtra's website or its GitHub repository.
func (b tuiBackend) OpenPage(_ context.Context, page tui.Page) error {
	if page == tui.PageWebsite {
		return openBrowser(siteURL)
	}
	return openBrowser(repoURL)
}

// SelfUpdate updates a ctxtra from the curl installer to the latest
// release, as ctxtra update does. What the installer prints is left out,
// but for its last line when it fails.
func (b tuiBackend) SelfUpdate(ctx context.Context) (tui.Line, error) {
	if installMethod() != update.CurlInstall {
		return tui.Line{}, errors.New("this ctxtra isn't from the curl installer: update it the way you installed it")
	}
	latest, err := newerRelease(ctx, b.version)
	if err != nil {
		return tui.Line{}, err
	}
	if latest == "" {
		return tui.Line{}, errors.New("this is the latest release")
	}
	var out bytes.Buffer
	if err := runInstaller(latest, IO{In: strings.NewReader(""), Out: &out, Err: &out}); err != nil {
		lines := strings.Split(strings.TrimSpace(out.String()), "\n")
		if last := lines[len(lines)-1]; last != "" {
			return tui.Line{}, fmt.Errorf("the installer failed: %s", last)
		}
		return tui.Line{}, fmt.Errorf("the installer failed: %w", err)
	}
	return tui.NewLine(latest), nil
}

// Feedback opens a new GitHub issue with the version and the OS.
func (b tuiBackend) Feedback(context.Context) error { return openBrowser(feedbackURL(b.version)) }

// feedbackURL is a new GitHub issue whose body is only ctxtra's version and
// the OS.
func feedbackURL(version string) string {
	body := "ctxtra " + version + ", " + runtime.GOOS
	return repoURL + "/issues/new?body=" + strings.ReplaceAll(url.QueryEscape(body), "+", "%20")
}
