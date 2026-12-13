// Package cli implements the ctxtra commands.
package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/ctxtra/ctxtra/internal/agent"
	"github.com/ctxtra/ctxtra/internal/hook"
	"github.com/ctxtra/ctxtra/internal/profile"
	"github.com/ctxtra/ctxtra/internal/source"
	"github.com/ctxtra/ctxtra/internal/term"
)

// IO is where commands read and write.
type IO struct {
	In       io.Reader
	Out, Err io.Writer
}

// app holds what one run of ctxtra shares between its commands: the
// global flags and the command that ran.
type app struct {
	IO
	// raw is the IO before Run wraps it: the TUI writes its own escape
	// sequences.
	raw IO
	// args is the command line after the program name, as given.
	args    []string
	version string
	noInput bool // --no-input
	ran     *cobra.Command
}

// exitCode ends a command that has said what went wrong.
type exitCode int

func (e exitCode) Error() string { return "exit status " + strconv.Itoa(int(e)) }

// code is the error for an exit code: nil for 0.
func code(n int) error {
	if n == 0 {
		return nil
	}
	return exitCode(n)
}

// Run runs one command and returns the exit code: 0 for success, 1 when
// the command failed, 2 for a usage error.
func Run(args []string, stdio IO, version string) int {
	if len(args) > 0 && args[0] == "hook" {
		return runHook(args[1:], stdio, version)
	}
	if len(args) > 1 && args[0] == "mcp" && args[1] == "proxy" {
		return runProxy(args[2:], stdio, version)
	}
	// Output can hold text from sources (selectors, paths, diffs): no
	// control characters reach the terminal. The hook's stdout is JSON
	// for the agent and stays as it is.
	raw := stdio
	stdio.Out, stdio.Err = term.Writer{W: stdio.Out}, term.Writer{W: stdio.Err}
	a := &app{IO: stdio, raw: raw, args: args, version: version}
	root := a.root()
	root.SetArgs(args)
	cmd, err := root.ExecuteC()
	n := 0
	var ec exitCode
	switch {
	case errors.As(err, &ec):
		n = int(ec)
	case err != nil:
		path := cmd.CommandPath()
		fmt.Fprintf(stdio.Err, "%s: %s\n", path, strings.TrimRight(err.Error(), "\n"))
		use := cmd.UseLine()
		if !cmd.HasParent() {
			use = "ctxtra COMMAND [flags]"
		}
		fmt.Fprintf(stdio.Err, "Usage: %s\n", use)
		fmt.Fprintf(stdio.Err, "Run '%s --help' for more.\n", path)
		n = 2
	}
	if a.ran != nil && !slices.Contains(quiet, a.ran.Name()) && !dryRun(a.ran) && (n == 0 || !sourceCommand(a.ran)) {
		setupNotices(stdio.Err)
	}
	return n
}

// dryRun reports whether cmd ran with --dry-run, which changes nothing: no
// setup record, and no mark on the commits that the notices read.
func dryRun(cmd *cobra.Command) bool {
	f := cmd.Flags().Lookup("dry-run")
	return f != nil && f.Value.String() == "true"
}

// sourceCommand reports whether cmd is a source command. One that fails
// changed nothing, and its notices would not keep it so.
func sourceCommand(cmd *cobra.Command) bool {
	return cmd.Parent() != nil && cmd.Parent().Name() == "source" && cmd.Parent().Parent() == cmd.Root()
}

// run makes f a cobra RunE, and records that the command ran. f returns
// an exitCode after it has said what went wrong, and any other error for a
// usage error.
func (a *app) run(f func(cmd *cobra.Command, args []string) error) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		a.ran = cmd
		return f(cmd, args)
	}
}

// global applies the global flags before a command runs, and fails a
// command that reads the config when the config or its lock can't be used
// as a whole: before the command does anything.
func (a *app) global(cmd *cobra.Command, _ []string) error {
	source.NoPrompt = !a.prompts()
	if !readsConfig(cmd) {
		return nil
	}
	if err := loadEnv().Fatal(); err != nil {
		a.ran = cmd
		asJSON := false
		if f := cmd.Flags().Lookup("json"); f != nil {
			asJSON = f.Value.String() == "true"
		}
		return exitCode(failEnv(a.IO, strings.TrimPrefix(cmd.CommandPath(), "ctxtra "), asJSON, err))
	}
	return nil
}

// ownErrors are the commands that don't need the config, or that report
// a config they can't use in their own output: help, the version, the
// update of ctxtra, which can fix a config that a newer version reads, import's
// forms, a manifest's check, and the reports of what sessions get, which
// are how a broken config is found. check-updates fails on its own, and stays quiet
// in the background.
var ownErrors = []string{"ctxtra", "ctxtra version", "ctxtra update", "ctxtra help", "ctxtra import", "ctxtra source validate", "ctxtra skill show",
	"ctxtra doctor", "ctxtra context files", "ctxtra context show", "ctxtra context explain", "ctxtra check-updates"}

// readsConfig reports whether cmd reads the config.
func readsConfig(cmd *cobra.Command) bool {
	p := cmd.CommandPath()
	return !slices.Contains(ownErrors, p) && !strings.HasPrefix(p, "ctxtra completion") && !strings.HasPrefix(p, "ctxtra __complete")
}

// Interactive reports whether answers can be asked: stdin and stdout are
// terminals, so the user sees what a question is about. A variable so tests
// can replace it.
var Interactive = func(stdio IO) bool { return isTerminal(stdio.In) && isTerminal(stdio.Out) }

func isTerminal(x any) bool {
	if w, ok := x.(term.Writer); ok {
		x = w.W
	}
	f, ok := x.(*os.File)
	return ok && term.IsTerminal(f)
}

// prompts reports whether this run may ask questions.
func (a *app) prompts() bool { return !a.noInput && Interactive(a.IO) }

// jsonDoc is the output of --json.
type jsonDoc struct {
	SchemaVersion int          `json:"schema_version"`
	Data          any          `json:"data"`
	Diagnostics   []diagnostic `json:"diagnostics"`
}

// diagnostic is a problem or a notice, in --json output.
type diagnostic struct {
	Severity string `json:"severity"` // error, warning or notice
	Message  string `json:"message"`
	// Code names the kind of message where a command gives one.
	Code string `json:"code,omitempty"`
}

// diagnostics are messages of one severity.
func diagnostics(severity string, msgs []string) []diagnostic {
	out := make([]diagnostic, len(msgs))
	for i, m := range msgs {
		out[i] = diagnostic{Severity: severity, Message: m}
	}
	return out
}

// writeJSON writes data as the one JSON document of the output. It goes
// around term.Writer: JSON escapes control characters itself.
//
// data is the command's result, the list itself for a list command. A
// problem of this run, or an item the result leaves out, goes in diags,
// not in data. Keys are snake_case, a count ends in _cnt, and a key means
// one thing, with one type, in every command (docs/spec.md, CLI
// conventions).
func writeJSON(w io.Writer, data any, diags []diagnostic) {
	if t, ok := w.(term.Writer); ok {
		w = t.W
	}
	if diags == nil {
		diags = []diagnostic{}
	}
	e := json.NewEncoder(w)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	e.Encode(jsonDoc{1, data, diags})
}

// runHook reads an entry of the current setup contract. It never fails a
// session, and ignores unknown flags within that contract.
func runHook(args []string, stdio IO, version string) int {
	if slices.Equal(args, profile.CleanArgs[1:]) {
		if err := profile.Clean(); err != nil {
			fmt.Fprintf(stdio.Err, "ctxtra: can't delete old session records: %v\n", err)
			return 1
		}
		return 0
	}
	if len(args) == 0 || !slices.Contains(args, agent.SetupVersionArg) {
		fmt.Fprintln(stdio.Out, "{}")
		return 0
	}
	event := "SessionStart"
	if len(args) > 1 {
		event = args[1]
	}
	h := hook.Args{Slot: -1}
	if len(args) > 2 {
		h = hookArgs(args[2:])
	}
	h.Version = version
	return hook.RunArgs(args[0], event, h, hookInput(stdio.In), stdio.Out, term.Writer{W: stdio.Err})
}

// hookArgs reads --slot K and --of N wherever they are, and ignores other
// arguments, so a hook that a later version set up, with options this
// version doesn't know, still runs. Options that can't be read are an
// error: run without its slot, each hook of a slotted agent would add the
// whole text.
func hookArgs(args []string) hook.Args {
	out := hook.Args{Slot: -1}
	seen := map[string]bool{}
	for i := 0; i < len(args); i++ {
		name := args[i]
		if name != "--slot" && name != "--of" {
			continue
		}
		if seen[name] {
			out.Err = fmt.Errorf("%s given twice", name)
			return out
		}
		seen[name] = true
		i++
		if i == len(args) {
			out.Err = fmt.Errorf("%s without a value", name)
			return out
		}
		n, err := strconv.Atoi(args[i])
		if err != nil || strings.Trim(args[i], "0123456789") != "" {
			out.Err = fmt.Errorf("%s %q is not a non-negative integer", name, args[i])
			return out
		}
		if name == "--slot" {
			out.Slot = n
		} else {
			out.Slots = n
		}
	}
	switch {
	case !seen["--of"]:
	case !seen["--slot"]:
		out.Err = errors.New("--of without --slot")
	case out.Slots == 0:
		out.Err = errors.New("--of 0")
	case out.Slot >= out.Slots:
		out.Err = fmt.Errorf("--slot %d not below --of %d", out.Slot, out.Slots)
	}
	return out
}

// hookInput doesn't read from a terminal: that would wait for input forever
// when someone runs the hook by hand.
func hookInput(in io.Reader) io.Reader {
	if f, ok := in.(*os.File); ok {
		if st, err := f.Stat(); err != nil || st.Mode()&os.ModeCharDevice != 0 {
			return strings.NewReader("")
		}
	}
	return in
}
