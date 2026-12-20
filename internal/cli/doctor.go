package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/ctxtra/ctxtra/internal/agent"
	"github.com/ctxtra/ctxtra/internal/agent/registry"
	"github.com/ctxtra/ctxtra/internal/catalog"
	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/fix"
	"github.com/ctxtra/ctxtra/internal/hook"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/setup"
	"github.com/ctxtra/ctxtra/internal/state"
	"github.com/ctxtra/ctxtra/internal/term"
	"github.com/ctxtra/ctxtra/internal/update"
)

// repairable reports whether a check says to run setup for the agent:
// Hermes, for one, asks the user to enable its plugin in Hermes instead.
func (h hookInfo) repairable() bool {
	return slices.ContainsFunc(h.notices, func(n string) bool { return strings.Contains(n, "ctxtra setup --agent "+h.Agent) })
}

// hookInfo is an agent's setup in doctor --json.
type hookInfo struct {
	Agent   string   `json:"agent"`
	State   string   `json:"state"`
	OK      bool     `json:"ok"`
	Config  string   `json:"file"`
	Details []string `json:"details"`
	// notices are what the agent's setup checks tell the user to do: each
	// says to run setup for the agent, unless the user changed its files.
	notices []string
	known   bool
	// mcp is set for an agent with an MCP entry; mcpOK when it works.
	mcp, mcpOK bool
}

// agentRun is what a session of one agent gets in doctor's folder; agent
// is "" when no agent is set up.
type agentRun struct {
	agent string
	res   *resolve.Result
}

// agentRuns resolves dir once for each agent that setup set up, or once
// for no agent when there is none.
func (r report) agentRuns(dir string, setups state.Setups) ([]agentRun, *resolve.Env) {
	var runs []agentRun
	var env *resolve.Env
	for _, a := range registry.All() {
		if setups.Known(a.Name(), a.ConfigPath()) {
			res, e := r.as(a.Name()).resolve(dir)
			runs, env = append(runs, agentRun{a.Name(), res}), e
		}
	}
	if len(runs) == 0 {
		res, e := r.resolve(dir)
		runs, env = []agentRun{{"", res}}, e
	}
	return runs, env
}

// issue is a problem or a notice that doctor reports.
type issue struct {
	// Severity is error or notice.
	Severity string
	// Message is what is wrong, without the agents.
	Message string
	// Agents are the agents whose sessions have it; empty when it isn't
	// about some agents' sessions only.
	Agents []string
	// Text is the message as doctor prints it, with the agents when it
	// names them.
	Text string
	// Details are more lines about it: the details of an agent's setup.
	Details []string
	// Fix is the command that the message names to fix it, if any.
	Fix fix.Fix
}

// plain is an issue with no agents.
func plain(severity, msg string, f fix.Fix) issue {
	return issue{Severity: severity, Message: msg, Text: msg, Fix: f}
}

// doctorReport is what doctor finds: doctor prints it, and the app's Doctor
// shows it.
type doctorReport struct {
	env      *resolve.Env
	checks   update.Config
	runs     []agentRun
	notFound bool
	// notes are about the config: MCP entries, secrets, an old folder.
	notes []issue
	// errors are the sessions' errors and capacity errors, by agent, then
	// the errors of bindings that apply to no agent here.
	errors []issue
	// others are the last of errors, apart for --json.
	others int
	// drops are the files that sessions leave out, by agent.
	drops []issue
	// notices are the sessions' notices, with the agents that get them
	// when some don't.
	notices []issue
	servers []catalog.Server
	hooks   []hookInfo
	// setups are the agents whose setup can't work as it is, and an
	// unreadable setup.json.
	setups []issue
	// warnings are the warnings in the details of agents whose setup
	// works, for the app; doctor prints them under hooks:.
	warnings []issue
	// records is setup.json; readable when it could be read.
	records   state.Setups
	readable  bool
	setupsErr error
	hookRuns  []hook.Entry
	ok        bool
	// checking is the update check that doctor started, or nil.
	checking *update.Started
}

// issues are every error and notice of the report, errors first, as
// --json lists them.
func (d *doctorReport) issues() []issue {
	return slices.Concat(d.errors[:len(d.errors)-d.others], d.setups, d.drops, d.errors[len(d.errors)-d.others:], d.notices, d.notes)
}

// doctorData finds what doctor reports for a session in dir.
func (r report) doctorData(dir string) *doctorReport {
	d := &doctorReport{ok: true}
	setups, readable, setupsErr := state.LoadSetups()
	d.records, d.readable, d.setupsErr = setups, readable, setupsErr
	runs, env := r.agentRuns(dir, setups)
	d.env, d.runs = env, runs
	res := runs[0].res
	for _, n := range mcpOrphans(env) {
		d.notes = append(d.notes, plain("notice", n, fix.Fix{}))
	}
	d.notes = append(d.notes, missingSourceNotes(env.Config)...)
	d.servers, _ = env.Catalog.AllServers()
	for _, s := range d.servers {
		if s.Source == "" {
			for _, n := range secretNotes(s.ID, s.Server, "config") {
				d.notes = append(d.notes, plain("notice", n, fix.Fix{}))
			}
		}
	}
	if st, err := os.Stat(filepath.Join(paths.Home(), ".ctxtra")); err == nil && st.IsDir() {
		d.notes = append(d.notes, plain("notice", "~/.ctxtra can be deleted once every agent is set up again with ctxtra setup", fix.Fix{}))
	}
	_, statErr := os.Stat(env.Path)
	d.notFound = statErr != nil
	bin := running()
	// A config that can't be used is reported where it is read.
	mcp, _ := setup.LoadMCP()
	for _, a := range registry.All() {
		known := setups.Known(a.Name(), a.ConfigPath())
		st := a.Status(bin, known)
		details := append([]string{}, st.Details...)
		notices := a.Check(bin, known)
		info := hookInfo{Agent: a.Name(), State: st.State, Config: a.ConfigPath(), known: known}
		if m, isMCP := a.(agent.MCPAgent); isMCP {
			host := m.MCP()
			ms := host.MCPStatus(bin, agent.MCPCheck{Known: setups.Known(setup.MCPKey(a.Name()), host.MCPPath()), Want: known, EnvPass: mcp.EnvPass})
			details = append(details, "MCP: "+ms.State+" ("+paths.Tilde(host.MCPPath())+")")
			details = append(details, ms.Details...)
			info.mcp, info.mcpOK = true, ms.OK
			st.OK = st.OK && ms.OK
			notices = append(notices, mcpNotices(a, bin, known, setups, mcp)...)
		}
		d.ok = d.ok && st.OK
		info.OK, info.Details, info.notices = st.OK, details, notices
		d.hooks = append(d.hooks, info)
		if st.OK {
			for _, l := range details {
				if w, ok := strings.CutPrefix(l, "WARNING: "); ok {
					d.warnings = append(d.warnings, plain("notice", a.Name()+": "+w, fix.Fix{}))
				}
			}
		}
	}
	d.checkSetups(setupsErr)
	repo := ""
	if res.Repo != nil {
		repo = res.Repo.Root
	}
	d.hookRuns = hook.LastRuns(res.Dir, repo)

	fixes := map[string]fix.Fix{}
	for _, run := range runs {
		for _, e := range run.res.Errors {
			fixes[e.Error()] = e.Err.Fix
		}
		for _, n := range run.res.Notices {
			fixes[oneLine([]string{n})[0]] = run.res.NoticeFixes[n]
		}
	}
	// Errors of the session, for each agent that has them; then errors of
	// bindings that apply to no agent here.
	d.errors = byAgent(runs, true, "error", fixes, func(run agentRun) []string {
		return slices.Concat(errorTexts(run.res.Errors), r.as(run.agent).capacityErrors(run.res))
	})
	inSession := map[string]bool{}
	for _, run := range runs {
		for _, e := range run.res.Errors {
			inSession[e.Error()] = true
		}
	}
	var others []string
	for _, run := range runs {
		for _, e := range env.OtherErrors(run.res) {
			if t := e.Error(); !inSession[t] && !slices.Contains(others, t) {
				others = append(others, t)
				d.errors = append(d.errors, plain("error", t, e.Err.Fix))
			}
		}
	}
	d.others = len(others)
	d.notices = byAgent(runs, false, "notice", fixes, func(run agentRun) []string { return oneLine(run.res.Notices) })
	d.drops = byAgent(runs, true, "error", nil, func(run agentRun) []string {
		var out []string
		for _, h := range run.res.Dropped {
			out = append(out, fmt.Sprintf("dropped (over %s): %s", h.Over, h.Path))
		}
		return out
	})
	for _, run := range runs {
		rr := r.as(run.agent)
		d.ok = d.ok && status(run.res) == 0 && rr.overCapacity(run.res) == 0
	}
	d.ok = d.ok && len(others) == 0
	d.checks = update.FromConfig(env.Config, env.Lock)
	return d
}

// missingSourceNotes are a note for each source that parts of c name but c
// doesn't have: they load nothing, and would load a source added later
// under that name.
func missingSourceNotes(c *config.Config) []issue {
	var out []issue
	for _, name := range c.MissingSources() {
		u := c.SourceUses(name)
		if len(u.Parts) == 0 {
			continue
		}
		var parts []string
		for _, p := range u.Parts {
			parts = append(parts, p.Section.Kind()+" "+p.Name)
		}
		// Bindings that use it only through a collection that stays.
		for _, b := range u.Bindings {
			if l := "binding " + b; !slices.Contains(parts, l) {
				parts = append(parts, l)
			}
		}
		msg := fmt.Sprintf("the config has no source %s, but these use it: %s. They load nothing from it, "+
			"and would load a source added later as %s. Remove those entries with ctxtra source remove %s, or add the source again",
			name, strings.Join(parts, ", "), name, name)
		out = append(out, plain("notice", msg, fix.Fix{}))
	}
	return out
}

// checkSetups adds an issue for each agent whose setup can't work as it is,
// and for an unreadable setup.json.
func (d *doctorReport) checkSetups(setupsErr error) {
	for _, a := range d.hooks {
		if a.OK {
			continue
		}
		msg := fmt.Sprintf("%s: %s (%s)", a.Agent, a.State, paths.Tilde(a.Config))
		it := plain("error", msg, fix.Fix{})
		it.Details = a.Details
		if a.repairable() {
			it.Fix = fix.Fix{Kind: fix.Setup, Arg: a.Agent}
		}
		d.setups = append(d.setups, it)
	}
	if setupsErr != nil {
		d.ok = false
		d.setups = append(d.setups, plain("error", fmt.Sprintf("%v: which agents ctxtra set up isn't known; ctxtra setup writes it again", setupsErr), fix.Fix{Kind: fix.SetupAll}))
	}
}

// byAgent are msgs of each run as issues of severity, once each in
// first-seen order, with the agents that have them when agents are set up;
// unless always, Text names the agents only for those that some agents
// don't have. fixes are the fixes of the messages that have one.
func byAgent(runs []agentRun, always bool, severity string, fixes map[string]fix.Fix, msgs func(agentRun) []string) []issue {
	var order []string
	agents := map[string][]string{}
	for _, run := range runs {
		for _, m := range msgs(run) {
			if _, ok := agents[m]; !ok {
				order = append(order, m)
			}
			if run.agent != "" && !slices.Contains(agents[m], run.agent) {
				agents[m] = append(agents[m], run.agent)
			}
		}
	}
	out := make([]issue, len(order))
	for i, m := range order {
		out[i] = issue{Severity: severity, Message: m, Text: m, Agents: agents[m], Fix: fixes[m]}
		if as := agents[m]; len(as) > 0 && (always || len(as) < len(runs)) {
			out[i].Text += " (" + strings.Join(as, ", ") + ")"
		}
	}
	return out
}

// doctor reports on a session in dir. With startChecks, it also starts the
// update checks that are due, as a session does.
func (r report) doctor(dir string, asJSON, startChecks bool) int {
	d := r.doctorData(dir)
	if startChecks {
		d.checking, _ = update.StartDue(d.checks, r.version)
	}
	if asJSON {
		r.doctorJSON(d)
	} else {
		r.printDoctor(d)
	}
	if d.ok {
		return 0
	}
	return 1
}

func (r report) doctorJSON(d *doctorReport) {
	env, runs := d.env, d.runs
	sources := []sourceInfo{}
	for _, cs := range env.Catalog.Sources() {
		sources = append(sources, info(env, cs))
	}
	sessions := []map[string]any{}
	over := []agentDrop{}
	for _, run := range runs {
		rr := r.as(run.agent)
		sessions = append(sessions, map[string]any{"agent": run.agent, "files": hits(run.res.Files, false), "skills": hits(run.res.Skills, true)})
		over = append(over, rr.agentDrops(run.res)...)
	}
	out := map[string]any{
		"folders":  map[string]string{"config_dir": paths.ConfigDir(), "data_dir": paths.DataDir(), "state_dir": paths.StateDir(), "cache_dir": paths.CacheDir()},
		"ctxtra":   releaseInfo(d.checks, state.Load(), r.version),
		"config":   configInfo(env),
		"profiles": profilesInfo(r.profiles),
		"sources":  sources, "session": r.sessionInfo(runs[0].res), "sessions": sessions, "agents_over": over,
		"hooks": d.hooks, "last_hook_runs": hookRunInfos(d.hookRuns),
	}
	if len(d.servers) > 0 {
		out["mcp"] = map[string]any{"key": keyLocation(), "servers": mcpInfos(d.servers)}
	}
	var diags []diagnostic
	for _, it := range d.issues() {
		diags = append(diags, diagnostic{Severity: it.Severity, Message: it.Text})
	}
	writeJSON(r.Out, out, diags)
}

func (r report) printDoctor(d *doctorReport) {
	env, runs := d.env, d.runs
	fmt.Fprintf(r.Out, "ctxtra %s: %s\n", r.version, releaseStatus(d.checks, state.Load(), r.version))
	if d.checking != nil {
		fmt.Fprintln(r.Out, "  checking for updates in the background; run `ctxtra doctor` again for the result")
	}
	fmt.Fprintf(r.Out, "folders:\n  config: %s\n  data: %s\n  state: %s\n  cache: %s\n", paths.ConfigDir(), paths.DataDir(), paths.StateDir(), paths.CacheDir())
	fmt.Fprintf(r.Out, "profiles: %s\n", r.profiles)
	fmt.Fprintf(r.Out, "config: %s\n", env.Path)
	if d.notFound {
		fmt.Fprintln(r.Out, "  not found: nothing is added (the format: ctxtra help config)")
	}
	fmt.Fprintf(r.Out, "  bindings: %d\n", len(env.Config.Bindings))
	for _, cs := range env.Catalog.Sources() {
		fmt.Fprintf(r.Out, "  source %s: %s\n", cs.Name, describeSource(env, cs))
	}
	for _, n := range d.notes {
		fmt.Fprintf(r.Out, "  NOTE: %s\n", n.Text)
	}
	// Each agent's session can apply other bindings.
	var lines []string
	for _, run := range runs {
		for _, t := range run.res.Trace {
			for _, n := range boundNames(t) {
				if l := fmt.Sprintf("  skill name %s (binding %s)", nameLine(n), t.Origin); !slices.Contains(lines, l) {
					lines = append(lines, l)
				}
			}
		}
	}
	for _, l := range lines {
		fmt.Fprintln(r.Out, l)
	}
	for _, e := range d.errors {
		fmt.Fprintf(r.Out, "  ERROR: %s\n", e.Text)
	}
	fmt.Fprintln(r.Out)
	r.doctorSessions(runs)
	for _, n := range d.notices {
		fmt.Fprintf(r.Out, "  NOTICE: %s\n", n.Text)
	}

	if len(d.servers) > 0 {
		fmt.Fprintln(r.Out, "\nMCP servers:")
		fmt.Fprintf(r.Out, "  credentials: %s\n", keyNote())
		for _, s := range mcpInfos(d.servers) {
			fmt.Fprintf(r.Out, "  %s: %s, %s", s.ID, s.Kind, term.Sanitize(s.SignIn))
			if s.Source != "" {
				fmt.Fprintf(r.Out, ", %s", s.Approval)
			}
			fmt.Fprintln(r.Out)
		}
	}

	fmt.Fprintln(r.Out, "\nhooks:")
	for _, it := range d.setups {
		if it.Fix.Kind == fix.SetupAll {
			fmt.Fprintf(r.Out, "  ERROR: %s\n", it.Text)
		}
	}
	for _, a := range d.hooks {
		fmt.Fprintf(r.Out, "  %s: %s  (%s)\n", a.Agent, a.State, a.Config)
		for _, l := range a.Details {
			fmt.Fprintf(r.Out, "    %s\n", l)
		}
	}
	fmt.Fprintln(r.Out, "\nlast hook runs here:")
	if len(d.hookRuns) == 0 {
		fmt.Fprintln(r.Out, "  none yet")
	}
	for _, e := range d.hookRuns {
		status := fmt.Sprintf("files=%d skills=%d errors=%d", len(e.Files), len(e.Skills), len(e.Errors))
		if e.Error != "" {
			status = "error: " + e.Error
		}
		if e.Skipped != "" {
			status = "skipped: " + e.Skipped
		}
		fmt.Fprintf(r.Out, "  %s %s: %s %s\n", e.Harness, e.Event, e.Ts, status)
	}
}

// doctorSessions prints the session folder and what each set-up agent's
// session gets there: once for agents whose sessions get the same.
func (r report) doctorSessions(runs []agentRun) {
	var names []string
	var groups [][]string
	lines := map[string][]string{}
	for _, run := range runs {
		l := sessionLines(run.res)
		key := strings.Join(l, "\n")
		if _, ok := lines[key]; !ok {
			groups = append(groups, nil)
			names = append(names, key)
			lines[key] = l
		}
		i := slices.Index(names, key)
		if run.agent != "" {
			groups[i] = append(groups[i], run.agent)
		}
	}
	res := runs[0].res
	fmt.Fprintf(r.Out, "session folder: %s\n", res.Dir)
	switch {
	case runs[0].agent == "":
		fmt.Fprintln(r.Out, "  agent: none set up: bindings with agents don't apply")
	case len(groups) == 1:
		fmt.Fprintf(r.Out, "  agents: %s\n", strings.Join(groups[0], ", "))
	}
	r.repository(res)
	for i, key := range names {
		indent := "  "
		if len(groups) > 1 {
			fmt.Fprintf(r.Out, "  %s:\n", strings.Join(groups[i], ", "))
			indent = "    "
		}
		for _, l := range lines[key] {
			fmt.Fprintf(r.Out, "%s%s\n", indent, l)
		}
	}
}

// sessionLines are what doctor prints of a session's files, skills, drops
// and notices.
func sessionLines(res *resolve.Result) []string {
	var out []string
	for _, h := range res.Files {
		out = append(out, fmt.Sprintf("file: %s (%d chars, %s)", h.Path, resolve.Chars(h.Content), h.Origin))
	}
	for _, h := range res.Skills {
		origin := h.Origin
		if origin == "" {
			origin = h.SkillOrigin()
		}
		out = append(out, fmt.Sprintf("skill: %s (%s, %s)", h.Name, h.Path, origin))
	}
	for _, s := range res.MCPServers {
		out = append(out, fmt.Sprintf("mcp: %s (%s)", s.ID, s.Origin))
	}
	for _, h := range res.Dropped {
		out = append(out, fmt.Sprintf("DROPPED (over %s): %s", h.Over, h.Path))
	}
	return out
}
