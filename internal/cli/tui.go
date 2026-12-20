package cli

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/ctxtra/ctxtra/internal/agent/registry"
	"github.com/ctxtra/ctxtra/internal/gitrepo"
	"github.com/ctxtra/ctxtra/internal/hook"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/profile"
	"github.com/ctxtra/ctxtra/internal/setup"
	"github.com/ctxtra/ctxtra/internal/source"
	"github.com/ctxtra/ctxtra/internal/state"
	"github.com/ctxtra/ctxtra/internal/tui"
	"github.com/ctxtra/ctxtra/internal/update"
)

// tuiWanted reports whether bare ctxtra opens the app: no arguments, a
// terminal on stdin and stdout, no --no-input, and a TERM that isn't dumb.
// Anything else gets the root help, as agents' tool shells do.
func tuiWanted(args []string, noInput, terminals bool, termVar string) bool {
	return len(args) == 0 && terminals && !noInput && termVar != "dumb"
}

// runTUI runs the app; a variable so tests can replace it.
var runTUI = tui.Run

// rootRun runs bare ctxtra: the app in a terminal, else the root help.
func (a *app) rootRun(cmd *cobra.Command, _ []string) error {
	// The command line as given: `ctxtra --` or a flag isn't bare ctxtra.
	if !tuiWanted(a.args, a.noInput, Interactive(a.raw), os.Getenv("TERM")) {
		return cmd.Help()
	}
	// Set once, before anything runs in the background: git and ssh never
	// ask in the app's terminal.
	source.NoPrompt = true
	dir, err := os.Getwd()
	if err != nil {
		dir = "."
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	o := tui.Options{In: a.raw.In, Out: a.raw.Out, NoColor: os.Getenv("NO_COLOR") != ""}
	if err := runTUI(cmd.Context(), tuiBackend{version: a.version, dir: dir, star: &starRun{}}, o); err != nil {
		fmt.Fprintf(a.Err, "ctxtra: %v\n", err)
		return exitCode(1)
	}
	return nil
}

// tuiBackend gives the app its data with the CLI's own code. It is the one
// place where text from files, git and the log becomes the app's Line and
// Text. Each screen's part is in its own file, tui_SCREEN.go.
type tuiBackend struct {
	version string
	// dir is the folder ctxtra started in, absolute.
	dir string
	// star is what this run remembers about the star request; nil never
	// asks and records nothing.
	star *starRun
}

func (b tuiBackend) Snapshot(ctx context.Context) (*tui.Snapshot, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	taken := time.Now()
	env := loadEnv()
	setups, _, _ := state.LoadSetups()
	agent := defaultAgent(b.dir, setups)
	s := &tui.Snapshot{Taken: taken, NoAgentSetUp: noAgentSetUp(setups), Agent: tui.NewLine(agent)}
	h := &s.Header
	h.Folder, h.Version = tui.NewLine(paths.Tilde(b.dir)), tui.NewLine(b.version)
	if _, remote, err := gitrepo.MainRemoteContext(ctx, b.dir); err == nil {
		h.Repo = tui.NewLine(remote)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	active := profile.Current()
	for _, n := range active.Names {
		h.Profiles = append(h.Profiles, tui.NewLine(n))
	}
	latest, _ := update.Available(update.FromConfig(env.Config, env.Lock), state.Load(), b.version)
	h.Release = tui.NewLine(latest)

	s.Doctor, s.Agents = b.healthData(env)
	s.Sources = b.sourcesData(env)
	s.Bindings = b.bindingsData(env)
	s.Context = b.contextData(env, agent, active)
	s.MCP = b.mcpData(env, s)
	s.Profiles = b.profilesData(env, active)
	s.Settings = b.settingsData(env)
	s.About = b.aboutData(env)
	s.Start = b.startData(env)
	return s, nil
}

// Variables for tests: how long the app waits for the update checks it
// started, and how often it looks for their results.
var (
	updateWait = time.Minute
	updatePoll = 500 * time.Millisecond
)

func (b tuiBackend) CheckUpdates(ctx context.Context) bool {
	env := loadEnv()
	started, err := update.StartDue(update.FromConfig(env.Config, env.Lock), b.version)
	if started == nil {
		// A check that couldn't start may have recorded why, for Doctor.
		return err != nil
	}
	ctx, cancel := context.WithTimeout(ctx, updateWait)
	defer cancel()
	t := time.NewTicker(updatePoll)
	defer t.Stop()
	for !started.Done(state.Load()) {
		select {
		case <-ctx.Done():
			// Some checks may have results.
			return true
		case <-t.C:
		}
	}
	return true
}

// noAgentSetUp reports whether setup set up no agent. The MCP entries
// that setup records don't count, and a missing or broken setup.json counts
// as none.
func noAgentSetUp(setups state.Setups) bool {
	for name, paths := range setups.Installed {
		if len(paths) > 0 && !strings.HasSuffix(name, setup.MCPKey("")) {
			return false
		}
	}
	return true
}

// defaultAgent is the agent that the app shows sessions here as: the agent
// of the hook run in dir that started last, else the first agent that setup
// set up, else "". Hooks log a run when it ends, so the log isn't in start
// order.
func defaultAgent(dir string, setups state.Setups) string {
	// The hook logs the folder without symlinks.
	dir = paths.Real(dir)
	name, latest := "", time.Time{}
	hook.Runs(dir, func(e hook.Entry) {
		at, err := time.Parse(time.RFC3339, e.Ts)
		if _, ok := registry.Get(e.Harness); ok && err == nil && !at.Before(latest) {
			name, latest = e.Harness, at
		}
	})
	if name != "" {
		return name
	}
	for _, ag := range registry.All() {
		if setups.Known(ag.Name(), ag.ConfigPath()) {
			return ag.Name()
		}
	}
	return ""
}
