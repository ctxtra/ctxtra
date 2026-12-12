package cli

import (
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/mcp/creds"
	sessionstatus "github.com/ctxtra/ctxtra/internal/mcp/status"
	"github.com/ctxtra/ctxtra/internal/mcp/upstream"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/profile"
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/source"
	"github.com/ctxtra/ctxtra/internal/state"
	"github.com/ctxtra/ctxtra/internal/term"
	"github.com/ctxtra/ctxtra/internal/tui"
	"github.com/ctxtra/ctxtra/internal/update"
)

// mcpData is the app's MCP part of the snapshot: the servers that mcp list
// knows, "here" for the snapshot's default agent and the active profiles,
// and the last session's record, as mcp status shows them.
func (b tuiBackend) mcpData(env *resolve.Env, snap *tui.Snapshot) tui.MCPData {
	var d tui.MCPData
	servers, _ := env.Catalog.AllServers()
	here := map[string]tui.Here{}
	if len(servers) > 0 {
		// The profiles of the header, read once.
		active := profile.Active{}
		for _, n := range snap.Header.Profiles {
			active.Names = append(active.Names, n.String())
		}
		res := env.Resolve(resolve.Input{Dir: b.dir, Agent: snap.Agent.String(), Profiles: active})
		for _, s := range res.MCPServers {
			here[s.ID] = tui.Served
			if s.Unapproved != "" {
				here[s.ID] = tui.BoundUnapproved
			}
		}
	}
	for _, s := range servers {
		row := tui.MCPServer{Ref: s.ID, ID: tui.NewLine(s.ID), Remote: !s.Local(), Source: tui.NewLine(s.Source), Here: here[s.ID], Notes: tui.NewLine(s.Notes)}
		if s.Source != "" && env.Lock != nil {
			if e := env.Lock.Entry(s.Source); e != nil {
				row.Commit = tui.NewLine(shortCommit(e.Commit))
			}
		}
		var text string
		row.Approval, text = approvalOf(s.Server)
		row.ApprovalText = tui.NewLine(text)
		row.SignIn, text, row.SignInAt = signInOf(s.Server)
		row.SignInText = tui.NewLine(text)
		d.Servers = append(d.Servers, row)
	}
	switch loc := keyLocation(); loc {
	case "":
		d.Credentials = tui.NewLine("none stored yet")
	case "keychain":
		d.Credentials = tui.NewLine("encrypted, the key in the OS keychain")
	default:
		d.Credentials, d.KeyFile = tui.NewLine("encrypted, the key in "+paths.Tilde(loc)), true
	}
	if rec, ok, err := sessionstatus.Read(b.dir); err == nil && ok {
		ss := &tui.MCPSession{Agent: tui.NewLine(rec.Agent), Started: rec.Started, DeadlineMs: rec.DeadlineMs, ListMs: rec.ListMs, ResolveMs: rec.ResolveMs, KeepsFirstList: keepsFirstList(rec.Agent)}
		for _, s := range rec.Servers {
			st := tui.Missing
			switch s.State {
			case sessionstatus.Ready:
				st = tui.Ready
			case sessionstatus.Late:
				st = tui.Late
			}
			ss.Servers = append(ss.Servers, tui.MCPSessionServer{Name: tui.NewLine(s.Name), State: st, Reason: tui.NewLine(s.Reason), Ms: s.Ms, CredMs: s.CredMs})
		}
		d.Session = ss
	}
	return d
}

func shortCommit(c string) string { return c[:min(len(c), 7)] }

// approvalOf is the approval state of s, with the words of mcp list.
func approvalOf(s upstream.Server) (tui.Approval, string) {
	text := approvalState(s)
	if !s.Pinned {
		return tui.ApprovalNotRequired, text
	}
	store := creds.Open()
	a, err := store.Approval(s)
	switch {
	case err != nil:
		return tui.ApprovalUnknown, text
	case a.Allowed:
		return tui.Approved, text
	case a.Version != 0:
		return tui.ApprovalDeclined, text
	case store.Unapproved(s) == creds.Changed:
		return tui.ApprovalChanged, text + ": " + creds.Changed
	}
	return tui.ApprovalNeeded, text
}

// signInOf is the sign-in state of s from its state file, with the words
// of mcp list, and when the state file recorded it. A remote server with
// no state file is not known yet: no session has tried it.
func signInOf(s upstream.Server) (tui.SignIn, string, time.Time) {
	if s.Local() && len(s.SecretEnv) == 0 {
		return tui.SignInNotNeeded, signInText(s, creds.State{}, nil), time.Time{}
	}
	st, err := creds.Open().State(s)
	text := signInText(s, st, err)
	switch {
	case err != nil:
		return tui.SignInUnknown, text, time.Time{}
	case st.NeedsLogin:
		return tui.SignInNeeded, text, st.Updated
	case st.SignedIn:
		return tui.SignedIn, text, st.Updated
	case !s.Local() && st.Version == 0:
		return tui.SignInNotKnown, "not known yet: no session has tried it", time.Time{}
	}
	return tui.SignInNotDone, text, st.Updated
}

// MCPApproval is the approve dialog's data: the definition, as its change
// from the definition approved earlier when that one is known, and the
// hosts it adds. It reads local files only.
func (b tuiBackend) MCPApproval(_ context.Context, ref string) (*tui.MCPApproval, error) {
	env := loadEnv()
	found, ok := env.Catalog.Server(ref)
	if !ok {
		return nil, fmt.Errorf("no MCP server %q", ref)
	}
	cur := found.Server
	if !cur.Pinned {
		return nil, fmt.Errorf("%s is a server of the config or of a dir source: it needs no approval", cur.ID)
	}
	v := &tui.MCPApproval{ID: tui.NewLine(cur.ID), Source: tui.NewLine(cur.Source), Fingerprint: creds.Fingerprint(cur)}
	v.State, _ = approvalOf(cur)
	if env.Lock != nil {
		if e := env.Lock.Entry(cur.Source); e != nil {
			v.Commit = tui.NewLine(shortCommit(e.Commit))
		}
	}
	now, hosts := definition(cur), serverHosts(cur)
	if prev := approvedEarlier(env, cur); prev != nil {
		v.Known = true
		for _, l := range definitionDiffLines(definition(*prev), now) {
			v.Lines = append(v.Lines, tui.DefLine{Op: l.op, Text: tui.NewLine(l.text)})
		}
		old := serverHosts(*prev)
		hosts = slices.DeleteFunc(hosts, func(h string) bool { return slices.Contains(old, h) })
	} else {
		for _, l := range now {
			v.Lines = append(v.Lines, tui.DefLine{Op: ' ', Text: tui.NewLine(l)})
		}
	}
	for _, h := range hosts {
		v.Hosts = append(v.Hosts, tui.NewLine(h))
	}
	return v, nil
}

// approvedEarlier is cur's definition in the commit its source accepted
// before the current one, when that commit is still in the store and an
// allowed approval record holds that definition's fingerprint; else nil.
// No copy of definitions is kept for this.
func approvedEarlier(env *resolve.Env, cur upstream.Server) *upstream.Server {
	src := env.Catalog.Source(cur.Source)
	if src == nil || src.Repo == "" || env.Lock == nil {
		return nil
	}
	e := env.Lock.Entry(cur.Source)
	if e == nil {
		return nil
	}
	prev := state.Load().Get(update.StateKey(src.Source)).Previous
	if prev == "" || prev == e.Commit {
		return nil
	}
	remote := e.Repo
	if config.IsLocalRepo(remote) {
		remote = filepath.Clean(paths.Expand(remote))
	}
	dir := source.GenDir(remote, config.CleanSubdir(e.Subdir), prev)
	if fi, err := os.Stat(dir); err != nil || !fi.IsDir() {
		return nil
	}
	servers, _ := env.Catalog.WithFiles(cur.Source, source.StoredFiles(dir), dir).SourceServers(cur.Source)
	for _, s := range servers {
		if s.ID != cur.ID {
			continue
		}
		if a, err := creds.Open().Approval(s.Server); err == nil && a.Allowed {
			return &s.Server
		}
	}
	return nil
}

// definition is s's operational definition as lines, a value per line,
// with the keys of the config: everything its fingerprint covers but its
// identity.
func definition(s upstream.Server) []string {
	var out []string
	if s.Origin != "" {
		out = append(out, "origin: "+shown(s.Origin))
	}
	if s.Local() {
		out = append(out, "type: local", "command:")
		for _, a := range s.Command {
			out = append(out, "  - "+shown(a))
		}
	} else {
		out = append(out, "type: remote", "url: "+shown(s.URL))
	}
	kv := func(key string, m map[string]string) {
		if len(m) == 0 {
			return
		}
		out = append(out, key+":")
		for _, k := range slices.Sorted(maps.Keys(m)) {
			out = append(out, "  "+shown(k)+": "+shown(m[k]))
		}
	}
	list := func(key string, vs []string) {
		if len(vs) == 0 {
			return
		}
		out = append(out, key+":")
		for _, v := range vs {
			out = append(out, "  - "+shown(v))
		}
	}
	kv("env", s.Env)
	list("pass-env", s.EnvPass)
	list("secret-env", s.SecretEnv)
	kv("headers", s.Headers)
	list("secret-headers", s.SecretHeaders)
	if s.ClientID != "" {
		out = append(out, "client-id: "+shown(s.ClientID))
	}
	list("scopes", s.Scopes)
	return out
}

// shown is a value as a definition line shows it: quoted when spaces at
// its ends, runs of spaces, an empty value, or characters that the screen
// escapes would not show apart otherwise.
func shown(v string) string {
	if v == "" || strings.TrimSpace(v) != v || strings.Contains(v, "  ") || strings.ContainsAny(v, `\"`) || term.Sanitize(v) != v || strings.ContainsAny(v, "\t\n\r") {
		return strconv.Quote(v)
	}
	return v
}

// serverHosts are the hosts of the URLs in s's definition, sorted: its
// address and URLs in its command, variables and headers, also several in
// one value, and also in URLs that don't parse. The source's own address
// isn't one the server connects to.
func serverHosts(s upstream.Server) []string {
	var out []string
	s.Origin = ""
	for _, l := range definition(s) {
		for rest := l; ; {
			i := strings.Index(rest, "://")
			if i < 0 {
				break
			}
			rest = rest[i+3:]
			// The authority: up to the path, query or fragment.
			auth := rest[:strings.IndexFunc(rest+"/", func(r rune) bool { return strings.ContainsRune("/?# \t", r) })]
			// The whole authority, and each part of a list or quote: a
			// separator may also be part of user info, so both readings
			// warn.
			parts := strings.FieldsFunc(auth, func(r rune) bool { return strings.ContainsRune(",;|\"'<>\\", r) })
			for _, a := range append([]string{strings.TrimRight(auth, "\"'<>\\")}, parts...) {
				if h := host(a); h != "" && !slices.Contains(out, h) {
					out = append(out, h)
				}
			}
		}
	}
	slices.Sort(out)
	return out
}

// host is the host of an authority, "" for the scheme of a next URL in a
// list.
func host(a string) string {
	if strings.HasSuffix(a, ":") {
		return ""
	}
	if i := strings.LastIndex(a, "@"); i >= 0 {
		a = a[i+1:]
	}
	if end := strings.Index(a, "]"); strings.HasPrefix(a, "[") && end > 0 {
		a = a[1:end]
	} else if i := strings.LastIndex(a, ":"); i >= 0 {
		a = a[:i]
	}
	return strings.ToLower(a)
}

type defLine struct {
	op   byte
	text string
}

// maxDiffCells bounds the table of definitionDiffLines: past it, the lines between
// the common start and end show as removed, then added.
const maxDiffCells = 1 << 20

// definitionDiffLines is the change from a to b, line by line: the lines of a
// longest common subsequence as ' ', the others as '-' and '+'.
func definitionDiffLines(a, b []string) []defLine {
	var head, tail []defLine
	for len(a) > 0 && len(b) > 0 && a[0] == b[0] {
		head = append(head, defLine{' ', a[0]})
		a, b = a[1:], b[1:]
	}
	for len(a) > 0 && len(b) > 0 && a[len(a)-1] == b[len(b)-1] {
		tail = append(tail, defLine{' ', a[len(a)-1]})
		a, b = a[:len(a)-1], b[:len(b)-1]
	}
	slices.Reverse(tail)
	if (len(a)+1)*(len(b)+1) > maxDiffCells {
		for _, l := range a {
			head = append(head, defLine{'-', l})
		}
		for _, l := range b {
			head = append(head, defLine{'+', l})
		}
		return append(head, tail...)
	}
	return append(append(head, lcsDiff(a, b)...), tail...)
}

func lcsDiff(a, b []string) []defLine {
	n, m := len(a), len(b)
	lcs := make([][]int, n+1)
	for i := range lcs {
		lcs[i] = make([]int, m+1)
	}
	for i := n - 1; i >= 0; i-- {
		for j := m - 1; j >= 0; j-- {
			if a[i] == b[j] {
				lcs[i][j] = lcs[i+1][j+1] + 1
			} else {
				lcs[i][j] = max(lcs[i+1][j], lcs[i][j+1])
			}
		}
	}
	var out []defLine
	i, j := 0, 0
	for i < n || j < m {
		switch {
		case i < n && j < m && a[i] == b[j]:
			out = append(out, defLine{' ', a[i]})
			i++
			j++
		case j < m && (i == n || lcs[i][j+1] > lcs[i+1][j]):
			out = append(out, defLine{'+', b[j]})
			j++
		default:
			out = append(out, defLine{'-', a[i]})
			i++
		}
	}
	return out
}

// Approve approves server ref with the check of mcp approve: under the
// lock, only while its definition has fingerprint.
func (tuiBackend) Approve(_ context.Context, ref, fingerprint string) error {
	return decideApproval(ref, fingerprint, true)
}

func (tuiBackend) Revoke(_ context.Context, ref string) error {
	_, err := revokeMCP(ref)
	return err
}

func (tuiBackend) Logout(_ context.Context, ref string) error {
	_, err := logoutMCP(ref)
	return err
}

// LoginCommand is ctxtra mcp login REF with this binary. Bubble Tea gives
// it the app's terminal.
func (tuiBackend) LoginCommand(ref string) *exec.Cmd {
	bin, err := os.Executable()
	if err != nil {
		bin = os.Args[0]
	}
	return exec.Command(bin, "mcp", "login", ref)
}
