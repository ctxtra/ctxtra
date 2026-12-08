package cli

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/ctxtra/ctxtra/internal/fix"
	"github.com/ctxtra/ctxtra/internal/hook"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/profile"
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/tui"
)

// recentRuns is how many hook runs Doctor gets.
const recentRuns = 20

// healthData is the app's Doctor and Agents parts of the snapshot, from
// one doctor report: each agent's setup is checked once.
func (b tuiBackend) healthData(env *resolve.Env) (tui.DoctorData, tui.AgentsData) {
	r := report{version: b.version, profiles: profile.Current()}
	rep := r.doctorData(b.dir)
	return doctorData(env, rep), agentsData(rep)
}

// doctorData is what ctxtra doctor reports for the folder ctxtra started
// in, for Doctor.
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
		Runs: hookRuns(),
	}
	if _, err := os.Stat(env.Path); err != nil {
		d.ConfigMissing = true
	}
	for _, it := range slices.Concat(rep.issues(), rep.warnings) {
		ti := tui.Issue{Error: it.Severity == "error", Message: tui.NewLine(it.Message), Fix: tuiFix(it.Fix)}
		for _, a := range it.Agents {
			ti.Agents = append(ti.Agents, tui.NewLine(a))
		}
		for _, l := range it.Details {
			ti.Details = append(ti.Details, tui.NewLine(l))
		}
		d.Issues = append(d.Issues, ti)
	}
	return d
}

// tuiFix is what the app does with f: it runs only fixes that need no
// decision, opens the dialog or flow of a decision, and shows the others
// as commands.
func tuiFix(f fix.Fix) tui.Fix {
	if f.None() {
		return tui.Fix{}
	}
	t := tui.Fix{Kind: string(f.Kind), Name: f.Arg, Command: tui.NewLine(f.Command())}
	switch f.Kind {
	case fix.Setup, fix.Download, fix.SkillInstall, fix.ProfileClear:
		t.Action = tui.FixRun
	case fix.Review:
		t.Action = tui.FixReview
	case fix.Trust:
		t.Action = tui.FixTrust
	case fix.Approve:
		t.Action = tui.FixApprove
	case fix.SignIn:
		t.Action = tui.FixSignIn
	default:
		t.Action = tui.FixCommand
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
	case fix.Download:
		s := newSources(stdio)
		s.ctx = ctx
		code = s.download(nil)
	case fix.SkillInstall:
		code = skillInstall(stdio, f.Name, false)
	case fix.ProfileClear:
		code = (&app{IO: stdio}).storeProfiles(nil)
	default:
		return tui.Text{}, fmt.Errorf("the app doesn't run %s; run it in a terminal", f.Command)
	}
	return commandResult(out.String(), code)
}

// commandResult is what a command printed, and an error when it failed:
// its last line.
func commandResult(out string, code int) (tui.Text, error) {
	if code == 0 {
		return tui.NewText(out), nil
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	last := lines[len(lines)-1]
	if last == "" {
		last = fmt.Sprintf("exit status %d", code)
	}
	return tui.NewText(strings.Join(lines[:len(lines)-1], "\n")), errors.New(last)
}

// hookRuns are the latest hook runs in any folder, the latest first.
func hookRuns() []tui.HookRun {
	var last []hook.Entry
	hook.Runs("", func(e hook.Entry) {
		if last = append(last, e); len(last) > recentRuns {
			last = last[1:]
		}
	})
	// Hooks log a run when it ends: the latest started first.
	slices.Reverse(last)
	slices.SortStableFunc(last, func(a, b hook.Entry) int { return strings.Compare(startedAt(b), startedAt(a)) })
	out := make([]tui.HookRun, 0, len(last))
	for _, e := range last {
		when, _ := time.Parse(time.RFC3339, e.Ts)
		r := tui.HookRun{When: when, Agent: tui.NewLine(e.Harness), Event: tui.NewLine(e.Event), Folder: tui.NewLine(paths.Tilde(e.Dir))}
		switch {
		case e.Skipped != "":
			r.Result = tui.NewLine("skipped: " + e.Skipped)
		case e.Error != "":
			r.Result, r.Failed = tui.NewLine(e.Error), true
		case len(e.Errors) == 1:
			r.Result, r.Failed = tui.NewLine(e.Errors[0]), true
		case len(e.Errors) > 1:
			r.Result, r.Failed = tui.NewLine(fmt.Sprintf("%d errors: %s", len(e.Errors), e.Errors[0])), true
		case len(e.Files)+len(e.Skills) == 0:
			r.Result = tui.NewLine("nothing added")
		default:
			r.Result = tui.NewLine(added(len(e.Files), len(e.Skills)))
		}
		out = append(out, r)
	}
	return out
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

// added is what a session got: files and skills.
func added(files, skills int) string {
	var parts []string
	if files > 0 {
		parts = append(parts, countOf(files, "file", "files"))
	}
	if skills > 0 {
		parts = append(parts, countOf(skills, "skill", "skills"))
	}
	return strings.Join(parts, ", ")
}

func countOf(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
