package cli

import (
	"fmt"
	"strings"

	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/setup"
	"github.com/ctxtra/ctxtra/internal/skill"
	"github.com/ctxtra/ctxtra/internal/state"
	"github.com/ctxtra/ctxtra/internal/term"
)

// binary finds the binary the hooks run; a variable so tests can replace it.
var binary = setup.Binary

func setupCmd(stdio IO, o setup.Options) int {
	code := setupHooks(stdio, o, reportAll)
	if code == 0 && !o.Remove && !o.DryRun {
		nextSteps(stdio)
	}
	return code
}

// setupView is what setupHooks prints.
type setupView int

const (
	reportAll setupView = iota
	// reportPlan leaves out the steps for after the setup: it comes before
	// onboard's question.
	reportPlan
	// reportResult leaves out what the plan showed: the files, and the
	// warnings about the binary.
	reportResult
)

func setupHooks(stdio IO, o setup.Options, view setupView) int {
	if !o.Remove {
		bin, warnings, err := binary()
		if err != nil {
			fmt.Fprintf(stdio.Err, "ctxtra setup: %v\n", err)
			return 1
		}
		o.Binary = bin
		if view != reportResult {
			for _, w := range warnings {
				term.Fprintf(stdio.Err, term.Yellow, "warning: %s\n", w)
			}
		}
	}
	mcp, err := setup.LoadMCP()
	if err != nil {
		return failEnv(stdio, "setup", false, err)
	}
	o.MCP = mcp
	r, err := setup.Run(o)
	if err != nil {
		fmt.Fprintf(stdio.Err, "ctxtra setup: %v\n", err)
		return 1
	}
	setupReport(stdio, o, r, view != reportResult || len(r.Errors) > 0)
	for _, w := range r.Warnings {
		term.Fprintf(stdio.Err, term.Yellow, "warning: %s\n", w)
	}
	if view != reportPlan {
		for _, n := range r.Notes {
			fmt.Fprintln(stdio.Out)
			term.Fprintf(stdio.Out, term.Yellow, "%s\n", n)
		}
	}
	for _, e := range r.Errors {
		term.Fprintf(stdio.Err, term.Red, "%s\n", e)
	}
	if r.Record != nil {
		fmt.Fprintf(stdio.Err, "ctxtra setup: can't write %s: %v; the changes above stay, and the next setup writes it\n",
			paths.Tilde(state.SetupsPath()), r.Record)
		return 1
	}
	if len(r.Errors) > 0 {
		return 1
	}
	return 0
}

// setupReport says what setup did for the agents without an error, and
// lists the files it changed, by agent, when files is set.
func setupReport(stdio IO, o setup.Options, r setup.Report, files bool) {
	var ok []string
	width := 0
	for _, a := range r.Agents {
		title := a.Delivery().Title
		if a.Err == nil {
			ok = append(ok, title)
		}
		if len(a.Changes) > 0 {
			width = max(width, len(title))
		}
	}
	agents := and(ok)
	changed := len(r.Changes) > 0
	var head string
	switch {
	case len(r.Agents) == 0:
		head = "ctxtra found no agents to set up."
	case o.DryRun && changed:
		head = "Setup would change these files:"
	case len(ok) == 0:
	case o.DryRun:
		head = "Nothing to change for " + agents + "."
	case o.Remove && changed:
		head = "ctxtra is removed from " + agents + ":"
	case o.Remove:
		head = "ctxtra isn't set up for " + agents + "."
	case changed:
		head = "ctxtra is set up for " + agents + ":"
	default:
		head = "ctxtra is already set up for " + agents + "."
	}
	if !files {
		if s, ok := strings.CutSuffix(head, ":"); ok {
			head = s + "."
		}
	}
	if head != "" {
		term.Fprintf(stdio.Out, term.Bold, "%s\n", head)
	}
	if !files {
		return
	}
	for _, a := range r.Agents {
		title := a.Delivery().Title
		for _, c := range a.Changes {
			fmt.Fprintf(stdio.Out, "  %-*s   %s\n", width, title, paths.Tilde(c))
			title = ""
		}
	}
}

// and is "a", "a and b", or "a, b and c".
func and(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// follow is the skill that gets the bindings of a folder an agent's work
// moves to.
const follow = "ctxtra-follow"

// nextSteps suggests installing bundled skills and importing instructions
// when they haven't been set up.
func nextSteps(stdio IO) {
	var steps [][2]string
	if !systemSkillReady(skill.Base) {
		steps = append(steps, [2]string{"ctxtra skill install ctxtra", "let your agents set up ctxtra for you"})
	}
	if !systemSkillReady(follow) {
		steps = append(steps, [2]string{"ctxtra skill install " + follow, "give agents your context for other folders they work in"})
	}
	if !hasInstructions() {
		if files, _, err := importCandidates(); err == nil && len(files) > 0 {
			steps = append(steps, [2]string{"ctxtra import native", "move your agents' own instruction files into ctxtra"})
		}
	}
	if len(steps) == 0 {
		return
	}
	fmt.Fprintln(stdio.Out)
	term.Fprintf(stdio.Out, term.Bold, "Next:\n")
	for _, s := range steps {
		fmt.Fprintf(stdio.Out, "  %-34s %s\n", s[0], s[1])
	}
	fmt.Fprintln(stdio.Out, "\nTo be guided through these, run `ctxtra onboard`.")
}
