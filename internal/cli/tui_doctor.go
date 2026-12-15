package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ctxtra/ctxtra/internal/fix"
	"github.com/ctxtra/ctxtra/internal/hook"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/profile"
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/setup"
	"github.com/ctxtra/ctxtra/internal/tui"
)

// recentRuns is how many of the latest hook runs Home looks at for
// failures.
const recentRuns = 20

// healthData is the snapshot's Doctor and Agents parts, from one doctor
// report: each agent's setup is checked once.
func (b tuiBackend) healthData(env *resolve.Env) (tui.DoctorData, tui.AgentsData) {
	r := report{version: b.version, profiles: profile.Current()}
	rep := r.doctorData(b.dir)
	d := doctorData(env, rep)
	reported := map[string]bool{}
	for _, it := range slices.Concat(rep.issues(), rep.warnings) {
		reported[it.Message] = true
	}
	d.Failed = failedRuns(b.dir, reported)
	return d, agentsData(rep)
}

// doctorData is what ctxtra doctor reports for the folder ctxtra started
// in, for Home. Source updates to review are left out: Sources shows them,
// with its own review.
func doctorData(env *resolve.Env, rep *doctorReport) tui.DoctorData {
	d := tui.DoctorData{
		Log:    tui.NewLine(paths.Tilde(paths.LogPath())),
		Config: tui.NewLine(paths.Tilde(env.Path)),
		Folders: []tui.Folder{
			{Name: "config", Path: tui.NewLine(paths.Tilde(paths.ConfigDir()))},
			{Name: "data", Path: tui.NewLine(paths.Tilde(paths.DataDir()))},
			{Name: "state", Path: tui.NewLine(paths.Tilde(paths.StateDir()))},
			{Name: "cache", Path: tui.NewLine(paths.Tilde(paths.CacheDir()))},
		},
	}
	if _, err := os.Stat(env.Path); err != nil {
		d.ConfigMissing = true
	}
	for _, it := range slices.Concat(rep.issues(), rep.warnings) {
		if it.Fix.Kind == fix.Review {
			continue
		}
		ti := tui.Issue{Error: it.Severity == "error", Message: tui.NewLine(withoutCommand(it.Message)), Fix: tuiFix(it.Fix)}
		for _, a := range it.Agents {
			ti.Agents = append(ti.Agents, tui.NewLine(a))
		}
		for _, l := range it.Details {
			ti.Details = append(ti.Details, tui.NewLine(withoutCommand(l)))
		}
		d.Issues = append(d.Issues, ti)
	}
	return d
}

// tuiFix is what the app does with f: it runs the fixes that need no
// decision, and opens the dialog or flow of a decision. Label is what enter
// does, in a few words.
func tuiFix(f fix.Fix) tui.Fix {
	t := tui.Fix{Kind: string(f.Kind), Name: f.Arg}
	switch f.Kind {
	case fix.Setup:
		t.Action, t.Label = tui.FixRun, tui.NewLine("set up "+f.Arg)
	case fix.SetupAll:
		t.Action, t.Label = tui.FixRun, tui.NewLine("set up agents")
	case fix.Download:
		t.Action, t.Label = tui.FixRun, tui.NewLine("download")
	case fix.SkillInstall:
		t.Action, t.Label = tui.FixRun, tui.NewLine("enable skill")
	case fix.ProfileClear:
		t.Action, t.Label = tui.FixRun, tui.NewLine("clear profiles")
	case fix.Trust:
		t.Action, t.Label = tui.FixTrust, tui.NewLine("trust")
	case fix.Approve:
		t.Action, t.Label = tui.FixApprove, tui.NewLine("approve")
	case fix.SignIn:
		t.Action, t.Label = tui.FixSignIn, tui.NewLine("sign in")
	default:
		return tui.Fix{}
	}
	return t
}

// RunFix runs a fix with the code of its command: only the kinds that
// tuiFix runs.
func (b tuiBackend) RunFix(ctx context.Context, f tui.Fix) (tui.Text, error) {
	var out bytes.Buffer
	stdio := IO{In: strings.NewReader(""), Out: &out, Err: &out}
	var code int
	switch fix.Kind(f.Kind) {
	case fix.Setup:
		return b.SetupAgent(ctx, f.Name)
	case fix.SetupAll:
		code = setupHooks(stdio, setup.Options{})
	case fix.Download:
		s := newSources(stdio)
		s.ctx = ctx
		code = s.download(nil)
	case fix.SkillInstall:
		code = skillInstall(stdio, f.Name, false)
	case fix.ProfileClear:
		code = (&app{IO: stdio}).storeProfiles(nil)
	default:
		return tui.Text{}, errors.New("the app can't run this fix")
	}
	return commandResult(out.String(), code)
}

// ctxtraCommand is advice to run a ctxtra command that fixes a problem:
// "run `ctxtra source download`", "ctxtra setup writes it again", "see
// ctxtra doctor". Commands are lowercase: "the ctxtra MCP proxy" is none.
var ctxtraCommand = regexp.MustCompile("(?i:\\brun )?`?\\bctxtra (setup|source|skill|mcp|profile|doctor)([ `]|$)")

// clauseSep separates the clauses of a message.
var clauseSep = regexp.MustCompile(`; |\n|\. `)

// withoutCommand is msg without its advice to run ctxtra commands, for the
// app: there a key fixes the problem, or nothing does. A clause with a
// command is left out, but for the step before ", then", "and" or ", or".
func withoutCommand(msg string) string {
	if !ctxtraCommand.MatchString(msg) {
		return msg
	}
	var clauses, seps []string
	last := 0
	for _, l := range clauseSep.FindAllStringIndex(msg, -1) {
		clauses, seps = append(clauses, msg[last:l[0]]), append(seps, msg[l[0]:l[1]])
		last = l[1]
	}
	clauses = append(clauses, msg[last:])
	var b strings.Builder
	for i, c := range clauses {
		if at := adviceAt(c); at >= 0 {
			c = stepBefore(c[:at])
		}
		if c == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteString(seps[i-1])
		}
		b.WriteString(c)
	}
	if b.Len() == 0 {
		return msg
	}
	return b.String()
}

// adviceAt is where clause c advises a ctxtra command, -1 for nowhere: "a
// hook that doesn't run ctxtra mcp proxy" says what is wrong.
func adviceAt(c string) int {
	for _, loc := range ctxtraCommand.FindAllStringIndex(c, -1) {
		if !strings.HasSuffix(c[:loc[0]], "doesn't ") {
			return loc[0]
		}
	}
	return -1
}

// stepBefore is what lead asks to do before a command: "delete it" of
// "delete it, then "; "" when it asks nothing else.
func stepBefore(lead string) string {
	for _, link := range []string{", then ", " and ", ", or ", " with "} {
		if s, ok := strings.CutSuffix(lead, link); ok {
			return s
		}
	}
	return ""
}

// commandResult is what a command printed, and an error when it failed:
// its last line. Advice to run ctxtra commands is left out.
func commandResult(out string, code int) (tui.Text, error) {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	for i, l := range lines {
		lines[i] = withoutCommand(l)
	}
	if code == 0 {
		return tui.NewText(strings.Join(lines, "\n")), nil
	}
	last := lines[len(lines)-1]
	if last == "" {
		last = fmt.Sprintf("exit status %d", code)
	}
	return tui.NewText(strings.Join(lines[:len(lines)-1], "\n")), errors.New(last)
}

// failedRuns are the hook runs that failed, the latest first: of the latest
// recentRuns runs, the latest of each agent in each folder, when it failed.
// A run in dir is left out when doctor reports each of its errors, as
// reported has them: doctor checks the folder as it is now.
func failedRuns(dir string, reported map[string]bool) []tui.HookRun {
	var last []hook.Entry
	hook.Runs("", func(e hook.Entry) {
		if last = append(last, e); len(last) > recentRuns {
			last = last[1:]
		}
	})
	// Hooks log a run when it ends: the latest started first.
	slices.Reverse(last)
	slices.SortStableFunc(last, func(a, b hook.Entry) int { return strings.Compare(startedAt(b), startedAt(a)) })
	// The hook logs the folder without symlinks.
	here := paths.Real(dir)
	seen := map[[2]string]bool{}
	var out []tui.HookRun
	for _, e := range last {
		k := [2]string{e.Harness, e.Dir}
		if seen[k] {
			continue
		}
		seen[k] = true
		msg := runError(e)
		if msg == "" || e.Dir == here && allReported(e, reported) {
			continue
		}
		when, _ := time.Parse(time.RFC3339, e.Ts)
		out = append(out, tui.HookRun{When: when, Agent: tui.NewLine(e.Harness), Event: tui.NewLine(e.Event),
			Folder: tui.NewLine(paths.Tilde(e.Dir)), Error: tui.NewLine(msg)})
	}
	return out
}

// allReported reports whether doctor reports each error of hook run e.
func allReported(e hook.Entry, reported map[string]bool) bool {
	errs := e.Errors
	if e.Error != "" {
		errs = append(slices.Clip(errs), e.Error)
	}
	for _, m := range errs {
		if !reported[m] {
			return false
		}
	}
	return true
}

// runError is the error of hook run e, "" when it didn't fail.
func runError(e hook.Entry) string {
	switch {
	case e.Error != "":
		return withoutCommand(e.Error)
	case len(e.Errors) == 1:
		return withoutCommand(e.Errors[0])
	case len(e.Errors) > 1:
		return fmt.Sprintf("%d errors: %s", len(e.Errors), withoutCommand(e.Errors[0]))
	}
	return ""
}

// startedAt is when e started, comparable as text; "" when the log doesn't
// say.
func startedAt(e hook.Entry) string {
	t, err := time.Parse(time.RFC3339, e.Ts)
	if err != nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}
