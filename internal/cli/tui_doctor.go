package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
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

// recentRuns is how many of the latest hook runs Doctor looks at for
// failures.
const recentRuns = 20

// healthData is the snapshot's Doctor and Agents parts, from one doctor
// report: each agent's setup is checked once.
func (b tuiBackend) healthData(env *resolve.Env) (tui.DoctorData, tui.AgentsData) {
	r := report{version: b.version, profiles: profile.Current()}
	rep := r.doctorData(b.dir)
	d := doctorData(rep)
	reported := map[string]bool{}
	for _, it := range slices.Concat(rep.issues(), rep.warnings) {
		reported[it.Message] = true
	}
	d.Failed = failedRuns(b.dir, reported)
	return d, agentsData(rep)
}

// doctorData is the problems that ctxtra doctor reports for the folder
// ctxtra started in, for Doctor: its errors, the warnings of agents whose
// setup works, and the notices that have a fix the app runs or opens.
// Other notices, such as two skills of the same name, aren't problems.
// Source updates to review are left out: Sources shows them, with its own
// review.
func doctorData(rep *doctorReport) tui.DoctorData {
	var d tui.DoctorData
	for _, it := range slices.Concat(rep.issues(), rep.warnings) {
		f := tuiFix(it.Fix)
		warning := slices.ContainsFunc(rep.warnings, func(w issue) bool { return w.Message == it.Message })
		if it.Fix.Kind == fix.Review || it.Severity != "error" && !warning && f.Action == tui.FixNone {
			continue
		}
		ti := tui.Issue{Error: it.Severity == "error", Message: tui.NewLine(fix.WithoutCommand(it.Message)), Fix: f}
		for _, a := range it.Agents {
			ti.Agents = append(ti.Agents, tui.NewLine(a))
		}
		for _, l := range it.Details {
			ti.Details = append(ti.Details, tui.NewLine(fix.WithoutCommand(l)))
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
		code = setupHooks(stdio, setup.Options{}, reportAll)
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

// commandResult is what a command printed, and an error when it failed:
// its last line. Advice to run ctxtra commands is left out.
func commandResult(out string, code int) (tui.Text, error) {
	lines := strings.Split(strings.TrimSpace(out), "\n")
	for i, l := range lines {
		lines[i] = fix.WithoutCommand(l)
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
		errs := runErrors(e)
		if len(errs) == 0 || e.Dir == here && allReported(e, reported) {
			continue
		}
		when, _ := time.Parse(time.RFC3339, e.Ts)
		r := tui.HookRun{When: when, Agent: tui.NewLine(e.Harness), Event: tui.NewLine(e.Event), Folder: tui.NewLine(paths.Tilde(e.Dir))}
		for _, m := range errs {
			r.Errors = append(r.Errors, tui.NewLine(fix.WithoutCommand(m)))
		}
		out = append(out, r)
	}
	return out
}

// allReported reports whether doctor reports each error of hook run e.
func allReported(e hook.Entry, reported map[string]bool) bool {
	for _, m := range runErrors(e) {
		if !reported[m] {
			return false
		}
	}
	return true
}

// runErrors are the errors of hook run e, none when it didn't fail.
func runErrors(e hook.Entry) []string {
	if e.Error != "" {
		return append(slices.Clip(e.Errors), e.Error)
	}
	return e.Errors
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
