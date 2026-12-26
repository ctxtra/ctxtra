package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/ctxtra/ctxtra/internal/agent"
	"github.com/ctxtra/ctxtra/internal/agent/registry"
	"github.com/ctxtra/ctxtra/internal/catalog"
	"github.com/ctxtra/ctxtra/internal/chunk"
	"github.com/ctxtra/ctxtra/internal/hook"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/profile"
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/state"
	"github.com/ctxtra/ctxtra/internal/term"
	"github.com/ctxtra/ctxtra/internal/update"
)

// report implements the commands that show what a session gets.
type report struct {
	IO
	version string
	// agent is the session's agent, "" for none: then bindings with
	// agents don't apply.
	agent string
	// profiles are the session's active profiles.
	profiles profile.Active
}

// newReport is a report for a session of agentName with the profiles a new
// session gets, or with the --profile names given.
func (a *app) newReport(agentName string, given []string) (report, error) {
	r := report{IO: a.IO, version: a.version, agent: agentName, profiles: profile.Current()}
	if len(given) > 0 {
		var err error
		if r.profiles, err = profile.Given(given); err != nil {
			return r, err
		}
	}
	return r, nil
}

// as is r for a session of agentName.
func (r report) as(agentName string) report {
	r.agent = agentName
	return r
}

// checkAgent fails for an agent name that no agent has.
func (r report) checkAgent() error {
	if r.agent == "" {
		return nil
	}
	if _, ok := registry.Get(r.agent); !ok {
		return fmt.Errorf("unknown agent %q (one of: %s)", r.agent, strings.Join(registry.Names(), ", "))
	}
	return nil
}

// resolve is what a session of r.agent in dir gets, with the release
// notice that sessions show.
func (r report) resolve(dir string) (*resolve.Result, *resolve.Env) {
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}
	env := loadEnv()
	res := env.Resolve(resolve.Input{Dir: dir, Agent: r.agent, Profiles: r.profiles})
	// A session of a known agent gets what fits in it.
	if a, ok := registry.Get(r.agent); ok {
		a.Delivery().Fit(res)
	}
	if n := update.ReleaseNotice(update.FromConfig(env.Config, env.Lock), state.Load(), r.version); n != "" {
		res.Notices = append([]string{n}, res.Notices...)
	}
	return res, env
}

// profilesNote tells, on stderr, which profiles are active when the
// output is only the session's files or text.
func (r report) profilesNote() {
	if r.profiles.Shown() {
		fmt.Fprintf(r.Err, "profiles: %s\n", r.profiles)
	}
}

// profilesInfo is the active profiles in --json output.
func profilesInfo(a profile.Active) map[string]any {
	names := a.Names
	if names == nil {
		names = []string{}
	}
	return map[string]any{"names": names, "from": string(a.Origin)}
}

// hookRunInfo is a hook run of the log, in doctor --json: the log's record
// under the names of the rest of the output.
type hookRunInfo struct {
	Ts           string         `json:"ts"`
	Agent        string         `json:"agent"`
	Event        string         `json:"event"`
	Dir          string         `json:"dir,omitempty"`
	Repo         string         `json:"repo,omitempty"`
	Files        []string       `json:"files,omitempty"`
	Skills       []string       `json:"skills,omitempty"`
	Dropped      []string       `json:"dropped,omitempty"`
	Errors       []string       `json:"errors,omitempty"`
	Chars        int            `json:"chars_cnt"`
	Start        string         `json:"start,omitempty"` // what started the session, such as resume
	AgentType    string         `json:"agent_type,omitempty"`
	Skipped      string         `json:"skipped,omitempty"`
	Reused       string         `json:"reused,omitempty"`
	Profiles     map[string]any `json:"profiles,omitempty"`
	ProfilesKept bool           `json:"profiles_kept,omitempty"`
}

func hookRunInfos(runs []hook.Entry) []hookRunInfo {
	out := []hookRunInfo{}
	for _, e := range runs {
		i := hookRunInfo{Ts: e.Ts, Agent: e.Harness, Event: e.Event, Dir: e.Dir, Repo: e.Repo, Files: e.Files, Skills: e.Skills,
			Dropped: e.Dropped, Errors: e.Errors, Chars: e.Chars, Start: e.Source, AgentType: e.AgentType, Skipped: e.Skipped,
			Reused: e.Reused, ProfilesKept: e.ProfilesKept}
		if e.Error != "" {
			i.Errors = append(i.Errors, e.Error)
		}
		if len(e.Profiles) > 0 || e.ProfilesFrom != "" {
			names := e.Profiles
			if names == nil {
				names = []string{}
			}
			i.Profiles = map[string]any{"names": names, "from": e.ProfilesFrom}
		}
		out = append(out, i)
	}
	return out
}

// configInfo is the config file, in --json output.
func configInfo(env *resolve.Env) map[string]any {
	_, err := os.Stat(env.Path)
	return map[string]any{"file": env.Path, "exists": err == nil, "bindings_cnt": len(env.Config.Bindings)}
}

// status is the exit code of a command that shows res: 1 when a session
// wouldn't get all it should.
func status(res *resolve.Result) int {
	if len(res.Errors) > 0 || len(res.Dropped) > 0 {
		return 1
	}
	return 0
}

// errorTexts are errs as reported.
func errorTexts(errs []*catalog.Error) []string {
	out := make([]string, len(errs))
	for i, e := range errs {
		out[i] = e.Error()
	}
	return out
}

// sessionDiagnostics are res's errors, drops and notices, for --json.
func sessionDiagnostics(res *resolve.Result) []diagnostic {
	d := diagnostics("error", errorTexts(res.Errors))
	for _, h := range res.Dropped {
		d = append(d, diagnostic{Severity: "error", Message: fmt.Sprintf("dropped (over %s): %s", h.Over, h.Path)})
	}
	return append(d, diagnostics("notice", oneLine(res.Notices))...)
}

// hitInfo is a file or skill a session gets, in --json output.
type hitInfo struct {
	Path    string `json:"path"`
	Ref     string `json:"ref,omitempty"`  // SOURCE:PATH of a file in a source
	Name    string `json:"name,omitempty"` // skills
	Binding string `json:"binding"`
	Chars   int    `json:"chars_cnt,omitempty"` // files
}

func hits(hs []resolve.Hit, skills bool) []hitInfo {
	out := []hitInfo{}
	for _, h := range hs {
		i := hitInfo{Path: h.Path, Ref: h.Ref, Binding: h.Origin}
		if skills {
			i.Name = h.Name
		} else {
			i.Chars = resolve.Chars(h.Content)
		}
		out = append(out, i)
	}
	return out
}

// printIssues prints res's errors, drops and notices to w.
func printIssues(w interface{ Write([]byte) (int, error) }, res *resolve.Result) {
	for _, e := range res.Errors {
		fmt.Fprintf(w, "error: %s\n", e)
	}
	for _, h := range res.Dropped {
		fmt.Fprintf(w, "dropped (over %s): %s\n", h.Over, h.Path)
	}
	for _, n := range oneLine(res.Notices) {
		fmt.Fprintf(w, "notice: %s\n", n)
	}
}

func (r report) files(dir string, asJSON bool) int {
	if err := r.checkAgent(); err != nil {
		fmt.Fprintf(r.Err, "ctxtra context files: %v\n", err)
		return 2
	}
	res, _ := r.resolve(dir)
	if asJSON {
		writeJSON(r.Out, map[string]any{"dir": res.Dir, "profiles": profilesInfo(r.profiles), "files": hits(res.Files, false), "skills": hits(res.Skills, true)},
			sessionDiagnostics(res))
		return status(res)
	}
	r.profilesNote()
	for _, h := range res.Files {
		fmt.Fprintln(r.Out, h.Path)
	}
	for _, h := range res.Skills {
		fmt.Fprintln(r.Out, h.Path)
	}
	printIssues(r.Err, res)
	return status(res)
}

// showPart is the most bytes that context show --part prints. Agents cut a
// long command output: Codex shows the model about 10,000 bytes of it.
const showPart = 8000

// showTitle is the most bytes of a block's title in context show --part.
const showTitle = 1000

// showFooter ends a part of context show --part that isn't the last one.
const showFooter = "\n[ctxtra: part %d of %d; for the next part, run the same command with --part %d]\n"

type showOptions struct {
	exclude []string // leave out what sessions in these folders get
	part    int      // show only this part of the text, from 1; 0 for all of it
}

func (r report) show(dir string, o showOptions) int {
	if err := r.checkAgent(); err != nil {
		fmt.Fprintf(r.Err, "ctxtra context show: %v\n", err)
		return 2
	}
	res, _ := r.resolve(dir)
	r.profilesNote()
	for _, e := range res.Errors {
		fmt.Fprintf(r.Err, "error: %s\n", e)
	}
	for _, h := range res.Dropped {
		fmt.Fprintf(r.Err, "dropped (over %s): %s\n", h.Over, h.Path)
	}
	empty := "(nothing is added here)"
	if len(o.exclude) > 0 {
		// A file the session has from another folder is listed, without its
		// text: its header there doesn't say that it applies here too.
		for _, s := range o.exclude {
			base, _ := r.resolve(s)
			// Only the files that every agent's session gets in full: the
			// command doesn't know which agent runs it.
			base.Fit(func(c *resolve.Result) bool {
				return !slices.ContainsFunc(registry.All(), func(a agent.Agent) bool { return !a.Delivery().Fits(c) })
			}, "")
			res.Files = slices.DeleteFunc(res.Files, func(h resolve.Hit) bool {
				i := slices.IndexFunc(base.Files, func(b resolve.Hit) bool { return b.Path == h.Path })
				if i < 0 {
					return false
				}
				if !h.Global || !base.Files[i].Global {
					res.Known = append(res.Known, h)
				}
				return true
			})
			res.Skills = slices.DeleteFunc(res.Skills, func(h resolve.Hit) bool {
				return slices.ContainsFunc(base.Skills, func(b resolve.Hit) bool { return b.Path == h.Path })
			})
		}
		empty = "(nothing is added here beyond what sessions in the --exclude-session folders get)"
	}
	if o.part == 0 {
		if text := res.Render(); text != "" {
			fmt.Fprintln(r.Out, text)
		} else {
			fmt.Fprintln(r.Out, empty)
		}
		return status(res)
	}
	// Measured as printed: the output escapes control characters. Room is
	// kept for the line end and the footer.
	// A title repeats in the header of each continued part: a long one, such
	// as a path of escapes, is cut so that the parts keep room for the text.
	blocks := res.Blocks()
	for i, b := range blocks {
		blocks[i] = chunk.Block{Title: cut(term.Sanitize(b.Title), showTitle), Text: term.Sanitize(b.Text)}
	}
	room := 1 + len(fmt.Sprintf(showFooter, 99999, 99999, 99999))
	parts := chunk.Split(blocks, showPart-room, chunk.Bytes)
	switch {
	case len(parts) == 0 && o.part == 1:
		fmt.Fprintln(r.Out, empty)
		return status(res)
	case o.part < 1 || o.part > len(parts):
		fmt.Fprintf(r.Err, "ctxtra context show: --part %d: the text has %d parts\n", o.part, len(parts))
		return 2
	}
	fmt.Fprintln(r.Out, parts[o.part-1])
	if o.part < len(parts) {
		fmt.Fprintf(r.Out, showFooter, o.part, len(parts), o.part+1)
	}
	return status(res)
}

// cut is s cut to at most n bytes, at the start of a character, with "..."
// at the end when it is cut.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	n -= len("...")
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "..."
}

// sessionInfo is the session folder in --json output.
type sessionInfo struct {
	Dir        string   `json:"dir"`
	Agent      string   `json:"agent,omitempty"`
	Repository string   `json:"repository,omitempty"`
	Remotes    []string `json:"remotes,omitempty"`
	Subpath    string   `json:"subpath,omitempty"`
}

func (r report) sessionInfo(res *resolve.Result) sessionInfo {
	s := sessionInfo{Dir: res.Dir, Agent: r.agent}
	if res.Repo != nil {
		s.Repository, s.Remotes, s.Subpath = res.Repo.Root, res.Repo.Remotes, res.Repo.Subpath
	}
	return s
}

func (r report) session(res *resolve.Result) {
	fmt.Fprintf(r.Out, "session folder: %s\n", res.Dir)
	if r.agent != "" {
		fmt.Fprintf(r.Out, "  agent: %s\n", r.agent)
	} else {
		fmt.Fprintln(r.Out, "  agent: none given (--agent): bindings with agents don't apply")
	}
	r.repository(res)
}

// repository prints the repository of res's folder.
func (r report) repository(res *resolve.Result) {
	switch {
	case res.RepoErr != nil:
		fmt.Fprintf(r.Out, "  repository: can't be told: %v\n", res.RepoErr)
	case res.Repo != nil:
		remotes := strings.Join(res.Repo.Remotes, ", ")
		if remotes == "" {
			remotes = "(none)"
		}
		fmt.Fprintf(r.Out, "  repository: %s\n  remotes: %s\n  subpath: %s\n", res.Repo.Root, remotes, res.Repo.Subpath)
	}
}

// serverTrace is an MCP server of a binding in explain --json.
type serverTrace struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

// traceItem is a file or skill of a binding in explain --json.
type traceItem struct {
	Path   string `json:"path"`
	Status string `json:"status"` // added, dropped
	Chars  int    `json:"chars_cnt,omitempty"`
	Name   string `json:"name,omitempty"` // skills
	Over   string `json:"over,omitempty"` // dropped files: the limit
}

// conditionInfo is a condition of a binding in explain --json.
type conditionInfo struct {
	Key  string `json:"key"`
	Held bool   `json:"held"`
	Why  string `json:"why"`
	Not  string `json:"excluded_by,omitempty"`
}

// exclusionInfo is what a ! entry removed, in explain --json.
type exclusionInfo struct {
	Entry string `json:"entry"`
	Item  string `json:"item"`
}

// traceInfo is a binding in explain --json.
type traceInfo struct {
	Binding     string          `json:"binding"`
	Matched     bool            `json:"matched"`
	Why         string          `json:"why"`
	Conditions  []conditionInfo `json:"conditions"`
	Files       []traceItem     `json:"files"`
	Skills      []traceItem     `json:"skills"`
	MCPServers  []serverTrace   `json:"mcp_servers,omitempty"`
	Excluded    []exclusionInfo `json:"excluded,omitempty"`
	Names       []nameInfo      `json:"names,omitempty"`
	Unavailable []string        `json:"unavailable,omitempty"`
}

// nameInfo is a skill name that a binding's skills entry resolved to, in
// explain --json: the SKILL.md of the skill that has it, as skills are
// shown elsewhere, and the refs of the others with that name.
type nameInfo struct {
	Entry  string   `json:"entry"`
	Name   string   `json:"name"`
	Path   string   `json:"path"`
	Ref    string   `json:"ref,omitempty"` // SOURCE:PATH of a skill in a source
	Hidden []string `json:"hidden,omitempty"`
}

// boundNames are how the skills entries of t resolved.
func boundNames(t resolve.Trace) []nameInfo {
	var out []nameInfo
	for _, u := range t.Names {
		for _, n := range u.Named {
			i := nameInfo{Entry: u.Entry, Name: n.Name, Path: filepath.Join(n.Path, "SKILL.md")}
			if n.Source != "" {
				i.Ref = n.Ref() + "/SKILL.md"
			}
			for _, h := range n.Hidden {
				i.Hidden = append(i.Hidden, h.Ref()+"/SKILL.md")
			}
			out = append(out, i)
		}
	}
	return out
}

// nameLine is a resolved skill name, for text output.
func nameLine(n nameInfo) string {
	// The text shows the folders.
	to := strings.TrimSuffix(n.Ref, "/SKILL.md")
	if to == "" {
		to = paths.Tilde(filepath.Dir(n.Path))
	}
	line := n.Entry + " -> " + to
	if n.Entry != n.Name && !strings.HasSuffix(n.Entry, ":"+n.Name) && !strings.HasSuffix(n.Entry, ": "+n.Name) {
		line = n.Entry + " (" + n.Name + ") -> " + to
	}
	if len(n.Hidden) > 0 {
		var hidden []string
		for _, h := range n.Hidden {
			hidden = append(hidden, strings.TrimSuffix(h, "/SKILL.md"))
		}
		line += "; hidden behind it: " + strings.Join(hidden, ", ")
	}
	return line
}

// agentDrop is an agent whose sessions don't get all of a text, in --json.
type agentDrop struct {
	Agent   string   `json:"agent"`
	Over    string   `json:"over"`
	Dropped []string `json:"dropped"`
	// Still is set when what is left after dropping every file it can is
	// still over: the skills of these bindings.
	Still []string `json:"still_over,omitempty"`
	// fitted is set when the result was fit to the agent already.
	fitted bool
}

// traces is how each binding of res added its files, skills and servers.
func traces(res *resolve.Result) []traceInfo {
	files := map[string]resolve.Hit{}
	for _, h := range res.Files {
		files[h.Path] = h
	}
	skills := map[string]resolve.Hit{}
	for _, h := range res.Skills {
		skills[h.Path] = h
	}
	dropped := map[string]resolve.Hit{}
	for _, h := range res.Dropped {
		dropped[h.Path] = h
	}
	out := []traceInfo{}
	for _, t := range res.Trace {
		ti := traceInfo{Binding: t.Origin, Matched: t.Matched, Why: t.Reason, Conditions: []conditionInfo{},
			Files: []traceItem{}, Skills: []traceItem{}, Unavailable: t.Unavailable}
		for _, c := range t.Conditions {
			ti.Conditions = append(ti.Conditions, conditionInfo{c.Key, c.Held, c.Why, c.Not})
		}
		for _, f := range t.Files {
			if h, ok := dropped[f]; ok {
				ti.Files = append(ti.Files, traceItem{Path: f, Status: "dropped", Over: h.Over})
			} else {
				ti.Files = append(ti.Files, traceItem{Path: f, Status: "added", Chars: resolve.Chars(files[f].Content)})
			}
		}
		for _, s := range t.Skills {
			ti.Skills = append(ti.Skills, traceItem{Path: s, Status: "added", Name: skills[s].Name})
		}
		for _, id := range t.MCPServers {
			i := slices.IndexFunc(res.MCPServers, func(m resolve.MCPServer) bool { return m.ID == id })
			switch {
			case i >= 0 && res.MCPServers[i].Unapproved != "":
				ti.MCPServers = append(ti.MCPServers, serverTrace{id, "not approved; run ctxtra mcp approve " + id})
			case i >= 0 && res.MCPServers[i].Origin == t.Origin:
				ti.MCPServers = append(ti.MCPServers, serverTrace{id, "added"})
			case i >= 0:
				ti.MCPServers = append(ti.MCPServers, serverTrace{id, "already added by an earlier binding"})
			default:
				ti.MCPServers = append(ti.MCPServers, serverTrace{id, "same name as an earlier server; see the notices"})
			}
		}
		for _, x := range t.Excluded {
			ti.Excluded = append(ti.Excluded, exclusionInfo{x.Entry, x.Item})
		}
		ti.Names = boundNames(t)
		out = append(out, ti)
	}
	return out
}

// overCapacity is the exit code of res's agent capacity: 1 when an agent
// wouldn't get all of it.
func (r report) overCapacity(res *resolve.Result) int {
	if len(r.agentDrops(res)) > 0 {
		return 1
	}
	return 0
}

// capacityErrors are the errors of the agents that wouldn't get all of res.
// A result fit to an agent has that agent's error already.
func (r report) capacityErrors(res *resolve.Result) []string {
	var out []string
	for _, d := range r.agentDrops(res) {
		if d.fitted {
			continue
		}
		if len(d.Dropped) > 0 {
			out = append(out, fmt.Sprintf("over %s, %s sessions don't get %s", d.Over, d.Agent, agent.Names(d.Dropped)))
		}
		if len(d.Still) > 0 {
			out = append(out, fmt.Sprintf("over %s even without instruction files: the skills from %s are too long for %s sessions",
				d.Over, resolve.SkillOriginsLabel(d.Still), d.Agent))
		}
	}
	return out
}

// agentDrops are the agents that wouldn't get all of res, with the files
// their sessions don't get.
func (r report) agentDrops(res *resolve.Result) []agentDrop {
	out := []agentDrop{}
	for _, a := range registry.All() {
		if r.agent != "" && a.Name() != r.agent {
			continue
		}
		d := a.Delivery()
		c := *res
		fitted := r.agent != "" && slices.ContainsFunc(res.Dropped, func(h resolve.Hit) bool { return h.Over == d.Over() })
		if !fitted {
			if d.Fits(res) {
				continue
			}
			c.Dropped = nil
			d.Fit(&c)
		}
		c.Dropped = slices.DeleteFunc(slices.Clone(c.Dropped), func(h resolve.Hit) bool { return h.Over != d.Over() })
		name := c.Namer()
		drop := agentDrop{Agent: a.Name(), Over: d.Over(), Dropped: make([]string, len(c.Dropped)), fitted: fitted}
		for i, h := range c.Dropped {
			drop.Dropped[i] = name(h)
		}
		if !d.Fits(&c) {
			drop.Still = c.SkillOrigins()
		}
		out = append(out, drop)
	}
	return out
}

func (r report) explain(dir string, asJSON bool) int {
	if err := r.checkAgent(); err != nil {
		fmt.Fprintf(r.Err, "ctxtra context explain: %v\n", err)
		return 2
	}
	res, env := r.resolve(dir)
	total := resolve.Chars(res.Render())
	var systemSkills []resolve.Hit
	for _, h := range res.Skills {
		if h.Origin == "" {
			systemSkills = append(systemSkills, h)
		}
	}
	if asJSON {
		data := map[string]any{
			"config": configInfo(env), "profiles": profilesInfo(r.profiles), "session": r.sessionInfo(res), "bindings": traces(res),
			"total":         map[string]int{"files_cnt": len(res.Files), "skills_cnt": len(res.Skills), "chars_cnt": total, "tokens_cnt": total / 4},
			"max_ctx_chars": res.MaxChars, "agents_over": r.agentDrops(res),
		}
		if len(systemSkills) > 0 {
			data["system_skills"] = hits(systemSkills, true)
		}
		writeJSON(r.Out, data, slices.Concat(sessionDiagnostics(res), diagnostics("error", r.capacityErrors(res))))
		return max(status(res), r.overCapacity(res))
	}
	fmt.Fprintf(r.Out, "config: %s\n", env.Path)
	fmt.Fprintf(r.Out, "profiles: %s\n", r.profiles)
	r.session(res)
	fmt.Fprintln(r.Out)
	if len(res.Trace) == 0 {
		fmt.Fprintln(r.Out, "no bindings")
	}
	for _, h := range systemSkills {
		fmt.Fprintf(r.Out, "system skill %s (%s)\n", h.Name, h.Path)
	}
	for i, t := range traces(res) {
		mark := "-"
		if t.Matched {
			mark = "+"
		}
		fmt.Fprintf(r.Out, "%s %s: %s\n", mark, t.Binding, t.Why)
		for _, c := range t.Conditions {
			if c.Not != "" {
				fmt.Fprintf(r.Out, "    %s: left out by %s\n", c.Key, c.Not)
			}
		}
		for _, f := range t.Files {
			if f.Status == "dropped" {
				fmt.Fprintf(r.Out, "    dropped  %s (over %s)\n", f.Path, f.Over)
			} else {
				fmt.Fprintf(r.Out, "    file     %s (%d chars)\n", f.Path, f.Chars)
			}
		}
		for _, n := range t.Names {
			fmt.Fprintf(r.Out, "    name     %s\n", nameLine(n))
		}
		for _, s := range t.Skills {
			fmt.Fprintf(r.Out, "    skill    %s (%s)\n", s.Path, s.Name)
		}
		for _, m := range t.MCPServers {
			if m.Status == "added" {
				fmt.Fprintf(r.Out, "    mcp      %s\n", m.ID)
			} else {
				fmt.Fprintf(r.Out, "    skip     mcp %s (%s)\n", m.ID, m.Status)
			}
		}
		for _, x := range t.Excluded {
			fmt.Fprintf(r.Out, "    excluded %s (by %s)\n", x.Item, x.Entry)
		}
		for _, u := range t.Unavailable {
			fmt.Fprintf(r.Out, "    unavailable source %s: %s\n", u, env.Catalog.Source(u).Why)
		}
		for _, e := range errorTexts(res.Trace[i].Errors) {
			fmt.Fprintf(r.Out, "    error    %s\n", e)
		}
	}
	if len(res.Errors) > 0 {
		fmt.Fprintln(r.Out, "\nerrors:")
		for _, e := range res.Errors {
			fmt.Fprintf(r.Out, "  %s\n", e)
		}
	}
	if len(res.Notices) > 0 {
		fmt.Fprintln(r.Out, "\nnotices:")
		for _, n := range oneLine(res.Notices) {
			fmt.Fprintf(r.Out, "  %s\n", n)
		}
	}
	fmt.Fprintf(r.Out, "\ntotal: %s, %s, %d chars (about %d tokens)", term.Plural(len(res.Files), "file"), term.Plural(len(res.Skills), "skill"), total, total/4)
	if n := len(res.MCPServers); n > 0 {
		fmt.Fprintf(r.Out, ", %s", term.Plural(n, "MCP server"))
	}
	if res.MaxChars > 0 {
		fmt.Fprintf(r.Out, ", max-ctx-chars %d", res.MaxChars)
	}
	fmt.Fprintln(r.Out)
	r.sizeWarnings(res, "")
	return max(status(res), r.overCapacity(res))
}

// sizeWarnings reports each agent that wouldn't get all of res: the files
// its sessions don't get. Over capacity is an error.
func (r report) sizeWarnings(res *resolve.Result, indent string) {
	for _, e := range r.capacityErrors(res) {
		fmt.Fprintf(r.Out, "%serror: %s\n", indent, e)
	}
}

// oneLine is notices with their command on the same line, for reports.
func oneLine(notices []string) []string {
	out := make([]string, len(notices))
	for i, n := range notices {
		out[i] = strings.ReplaceAll(n, "\n", "; ")
	}
	return out
}
