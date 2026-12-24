// Package hook is the entry point the agents run at session start. It never
// breaks a session: on any error it injects nothing and logs the error.
package hook

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ctxtra/ctxtra/internal/agent"
	"github.com/ctxtra/ctxtra/internal/agent/registry"
	"github.com/ctxtra/ctxtra/internal/gitrepo"
	"github.com/ctxtra/ctxtra/internal/jsonorder"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/profile"
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/skill"
	"github.com/ctxtra/ctxtra/internal/state"
	"github.com/ctxtra/ctxtra/internal/update"
)

const maxInput = 10 << 20

// payload is the part of the agents' hook input that ctxtra uses.
type payload struct {
	Cwd            string          `json:"cwd"`
	WorkspaceRoots []string        `json:"workspace_roots"` // Cursor
	WorkspacePaths []string        `json:"workspacePaths"`  // Antigravity
	Source         string          `json:"source"`
	AgentType      string          `json:"agent_type"`
	SessionID      string          `json:"session_id"`
	AgentID        string          `json:"agent_id"`         // a Claude subagent, whose session_id is its parent's
	ChildSessionID string          `json:"child_session_id"` // a Muse subagent, whose session_id can be its parent's
	CursorVersion  string          `json:"cursor_version"`
	Plugin         int             `json:"ctxtra_plugin"` // the version of ctxtra's plugin that runs the hook
	Slots          json.RawMessage `json:"ctxtra_slots"`  // the callbacks that ctxtra's Hermes plugin registered
}

// Args are the hook's options on its command line.
type Args struct {
	Slot    int    // --slot, or -1 without one
	Slots   int    // --of, or 0 without one
	Err     error  // the options can't be read: the hook adds nothing
	Version string // of this ctxtra, for the release check; "" for none
}

// Run reads the hook input from in and writes the agent's answer to out. It
// always returns 0. An unknown agent gets "{}".
func Run(harness, event string, in io.Reader, out, errOut io.Writer) int {
	return RunSlot(harness, event, -1, in, out, errOut)
}

// RunSlot is Run for hook slot of an agent.Slotted, of a setup with as many
// slots as the agent has, or for no slot when it is below 0. Other agents
// ignore the slot.
func RunSlot(harness, event string, slot int, in io.Reader, out, errOut io.Writer) int {
	args := Args{Slot: slot}
	if a, ok := registry.Get(harness); ok && slot >= 0 {
		if _, ok := a.(agent.Slotted); ok {
			args.Slots = a.Delivery().Slots
		}
	}
	return RunArgs(harness, event, args, in, out, errOut)
}

// RunArgs is Run with the hook's options.
func RunArgs(harness, event string, args Args, in io.Reader, out, errOut io.Writer) (code int) {
	slot := args.Slot
	a, ok := registry.Get(harness)
	empty := "{}"
	if ok {
		if b, err := jsonorder.Marshal(a.Answer(event, nil)); err == nil {
			empty = string(b)
		}
	}
	ts := time.Now().Format(time.RFC3339)
	defer func() {
		if r := recover(); r != nil {
			logEntry(Entry{Ts: ts, Harness: harness, Event: event, Error: fmt.Sprint(r)})
			fmt.Fprintln(out, empty)
			code = 0
		}
	}()
	if !ok {
		logEntry(Entry{Ts: ts, Harness: harness, Event: event, Error: "unknown agent"})
		fmt.Fprintln(out, empty)
		return 0
	}
	if args.Err != nil {
		_, _ = io.Copy(io.Discard, io.LimitReader(in, maxInput))
		logEntry(Entry{Ts: ts, Harness: harness, Event: event, Error: "bad hook arguments: " + args.Err.Error()})
		fmt.Fprintln(out, empty)
		return 0
	}
	var p payload
	raw, _ := io.ReadAll(io.LimitReader(in, maxInput))
	if len(bytes.TrimSpace(raw)) > 0 {
		if err := json.Unmarshal(raw, &p); err != nil {
			logEntry(Entry{Ts: ts, Harness: harness, Event: event, Error: "bad hook input: " + err.Error()})
			fmt.Fprintln(out, empty)
			return 0
		}
	}
	dir := p.Cwd
	if dir == "" && len(p.WorkspaceRoots) > 0 {
		dir = p.WorkspaceRoots[0]
	}
	// Antigravity runs hooks in the hook file's folder, not the session's.
	if dir == "" && len(p.WorkspacePaths) > 0 {
		dir = p.WorkspacePaths[0]
	}
	if dir == "" {
		dir, _ = os.Getwd()
	}
	slots := args.Slots
	if p.Slots != nil {
		n, err := strconv.Atoi(string(p.Slots))
		if err != nil || n <= 0 {
			logEntry(Entry{Ts: ts, Harness: harness, Event: event, Error: fmt.Sprintf("bad hook input: ctxtra_slots %s is not a positive integer", p.Slots)})
			fmt.Fprintln(out, empty)
			return 0
		}
		if _, ok := a.(agent.Slotted); !ok {
			slots = n
		}
	}
	input := agent.Input{CursorVersion: p.CursorVersion, Slot: max(slot, -1), Slots: slots, Plugin: p.Plugin}
	ev := profile.Event{Agent: a.Name()}
	if s, ok := a.(agent.Sessions); ok {
		ev = s.SessionEvent(event, raw)
		ev.Agent = a.Name()
	}
	// Before anything slow: an agent that doesn't wait for its hooks may run
	// this one, and all slots of it.
	if s, ok := a.(agent.Skipper); ok {
		if why := s.Skip(input); why != "" {
			if slot <= 0 {
				e := Entry{Ts: ts, Harness: harness, Event: event, Dir: dir, Source: p.Source, AgentType: p.AgentType, Skipped: why}
				if r := gitrepo.Identify(dir); r != nil { // for doctor, which finds runs by repository
					e.Repo = r.Root
				}
				logEntry(e)
			}
			fmt.Fprintln(out, empty)
			return 0
		}
	}
	d, err := delivery(a, event, input)
	if err != nil {
		logEntry(Entry{Ts: ts, Harness: harness, Event: event, Dir: dir, Error: err.Error()})
		fmt.Fprintln(out, empty)
		return 0
	}
	pe, ok := a.(agent.PluginEvents)
	pluginEvent := ok && pe.PluginEvent(event)
	if sl, ok := a.(agent.Slotted); ok && slot >= 0 && !pluginEvent {
		// A slot of a setup with more slots than this version has, after a
		// downgrade.
		if d.Slots > 0 && slot >= d.Slots {
			fmt.Fprintln(out, empty)
			return 0
		}
		runSlot(a, sl, d, args.Version, slot, ts, event, p, ev, input, dir, out, errOut)
		return 0
	}
	res, e := session(a, d, args.Version, ts, event, p, ev, dir)
	if pluginEvent {
		// The plugin adds no text: the agent's hooks add the files.
		e.Files, e.Dropped, e.Chars = nil, nil, 0
	}
	logEntry(e)
	write(out, a.Answer(event, res))
	return 0
}

// delivery validates the setup's slots and plugin input, then limits text to
// the slots available in that setup.
func delivery(a agent.Agent, event string, in agent.Input) (d agent.Delivery, err error) {
	d = a.Delivery()
	// The answer to an event of the agent's plugin has no text, so no slots.
	if pe, ok := a.(agent.PluginEvents); ok && pe.PluginEvent(event) {
		if in.Plugin <= 0 {
			return d, errors.New("bad hook input: no ctxtra_plugin")
		}
		return d, nil
	}
	_, slotted := a.(agent.Slotted)
	_, plugin := a.(agent.PluginClient)
	switch {
	case slotted && (in.Slot < 0 || in.Slots == 0):
		return d, errors.New("bad hook arguments: the hook has no --slot K --of N")
	case plugin && in.Plugin <= 0:
		return d, errors.New("bad hook input: no ctxtra_plugin")
	case d.Slots > 0 && in.Slots == 0:
		return d, errors.New("bad hook input: no ctxtra_slots")
	}
	return d.WithSlots(in.Slots), nil
}

// session resolves what a session in dir gets at hook event ev, with the
// files that d doesn't get in full dropped, and its log entry. The user
// gets a notice about a newer release of ctxtra (at version) that an
// earlier check found, and a due check starts in the background.
func session(a agent.Agent, d agent.Delivery, version, ts, event string, p payload, ev profile.Event, dir string) (*resolve.Result, Entry) {
	// Before resolving: the session lists the skills as they are on disk.
	skillErr := skill.Refresh()
	active, profileErr := profile.ForEvent(ev)
	env := resolve.Load(paths.ConfigPath(), registry.Names())
	res := env.Resolve(resolve.Input{Dir: dir, Agent: a.Name(), Profiles: active})
	checks := update.FromConfig(env.Config, env.Lock)
	if n := update.ReleaseNotice(checks, state.Load(), version); n != "" {
		res.Notices = append([]string{n}, res.Notices...)
	}
	if n := passEnvNotice(a, res); n != "" {
		res.Notices = append(res.Notices, n)
	}
	_, checkErr := update.StartDue(checks, version)
	d.Fit(res)
	e := newEntry(ts, a.Name(), event, p, res, resolve.Chars(res.Render()))
	if skillErr != nil {
		e.Errors = append(slices.Clip(e.Errors), "can't update ctxtra's skills: "+skillErr.Error())
	}
	if checkErr != nil {
		e.Errors = append(slices.Clip(e.Errors), "can't start the update check: "+checkErr.Error())
	}
	if profileErr != nil {
		e.Errors = append(slices.Clip(e.Errors), profileErr.Error())
	}
	return res, e
}

// passEnvNotice says to set up a again when its MCP entry doesn't pass a
// variable that the session's servers take from the proxy's environment,
// as for a server added after setup.
func passEnvNotice(a agent.Agent, res *resolve.Result) string {
	e, ok := a.(agent.EnvAllowList)
	if !ok || len(res.MCPServers) == 0 {
		return ""
	}
	names := []string{profile.Env}
	for _, m := range res.MCPServers {
		names = append(names, m.EnvPass...)
	}
	missing := e.MissingEnv(names)
	if len(missing) == 0 {
		return ""
	}
	return agent.Diagnostic("the ctxtra MCP entry doesn't pass "+strings.Join(missing, ", ")+" to the proxy", "; "+agent.Repair(a.Name()))
}

func write(out io.Writer, answer any) {
	b, err := jsonorder.Marshal(answer)
	if err != nil {
		panic(err)
	}
	fmt.Fprintln(out, string(b))
}
