package tui

import (
	"context"
	"fmt"
	"image/color"
	"os/exec"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// MCPBackend is what MCP servers asks the backend for and does through it.
// A server is named by its Ref, as ctxtra mcp commands take it.
type MCPBackend interface {
	// MCPApproval is what the approve dialog of a server shows. It reads
	// local files only: it creates no key and writes nothing.
	MCPApproval(ctx context.Context, ref string) (*MCPApproval, error)
	// Approve approves the server, as ctxtra mcp approve does, if its
	// definition is still the one with fingerprint; otherwise it saves
	// nothing. It connects to nothing.
	Approve(ctx context.Context, ref, fingerprint string) error
	// Revoke withdraws the approval, as ctxtra mcp revoke does.
	Revoke(ctx context.Context, ref string) error
	// Logout deletes the sign-in and secret values, as ctxtra mcp logout
	// does.
	Logout(ctx context.Context, ref string) error
	// LoginCommand is ctxtra mcp login for the server, to run in the
	// terminal.
	LoginCommand(ref string) *exec.Cmd
}

// MCPData is MCP servers' part of the snapshot.
type MCPData struct {
	// Servers are every declared server: the config's and the sources'.
	Servers []MCPServer
	// Credentials says where the key of the credentials is; KeyFile is set
	// when it is in a file, which any process of the user's can read.
	Credentials Line
	KeyFile     bool
	// Session is what the last session here got; nil when no session has
	// started here with ctxtra's MCP proxy.
	Session *MCPSession
}

// MCPServer is one row of MCP servers.
type MCPServer struct {
	// Ref names the server in actions.
	Ref    string
	ID     Line
	Remote bool
	// Source is the source that declares it, with the source's commit;
	// empty for a server of the config.
	Source, Commit Line
	// Approval is the approval state, with the text ctxtra mcp list gives.
	Approval     Approval
	ApprovalText Line
	// SignIn is the sign-in state from the server's state file, with its
	// text, and when the state file recorded it.
	SignIn     SignIn
	SignInText Line
	SignInAt   time.Time
	// Here is whether a session here gets it, for the default agent and
	// the active profiles.
	Here  Here
	Notes Line
}

// Approval is a server's approval state.
type Approval int

const (
	// ApprovalNotRequired is a server of the config or of a dir source.
	ApprovalNotRequired Approval = iota
	Approved
	// ApprovalNeeded is a source's server that was never approved here.
	ApprovalNeeded
	// ApprovalChanged is a server whose definition changed since it was
	// approved.
	ApprovalChanged
	ApprovalDeclined
	// ApprovalUnknown is an approval record that can't be read.
	ApprovalUnknown
)

// pinned reports whether the server is a source's that needs approval.
func (a Approval) pinned() bool { return a != ApprovalNotRequired }

// toApprove reports whether the server waits for an approval.
func (a Approval) toApprove() bool { return a == ApprovalNeeded || a == ApprovalChanged }

// SignIn is a server's sign-in state.
type SignIn int

const (
	// SignInNotNeeded is a local server without secret values.
	SignInNotNeeded SignIn = iota
	SignedIn
	// SignInNeeded is a state file that says only a sign-in makes the
	// server work again.
	SignInNeeded
	// SignInNotKnown is a remote server without a state file: no session
	// has tried it yet.
	SignInNotKnown
	// SignInNotDone is a server whose sign-in or secret values aren't
	// there.
	SignInNotDone
	// SignInUnknown is a state file that can't be read.
	SignInUnknown
)

// Here is whether a session here gets a server.
type Here int

const (
	NotServed Here = iota
	Served
	// BoundUnapproved is bound here but not served until it is approved.
	BoundUnapproved
)

// MCPSession is what the last session here got, as ctxtra mcp status
// shows it.
type MCPSession struct {
	Agent   Line
	Started time.Time
	// DeadlineMs is how long the proxy waits for the first tool list;
	// ListMs when it answered it, ResolveMs when ctxtra's own start ended,
	// both 0 when not known.
	DeadlineMs, ListMs, ResolveMs int64
	// KeepsFirstList is set for an agent that keeps the first tool list:
	// a later server's tools don't reach the session.
	KeepsFirstList bool
	Servers        []MCPSessionServer
}

// MCPSessionServer is what happened to one server in the last session.
type MCPSessionServer struct {
	Name   Line
	State  SessionState
	Reason Line
	// Ms is how long it took to answer; CredMs the part spent reading its
	// credentials.
	Ms, CredMs int64
}

// SessionState is what a server gave the last session.
type SessionState int

const (
	Ready SessionState = iota
	Late
	Missing
)

// MCPApproval is what the approve dialog shows.
type MCPApproval struct {
	ID             Line
	Source, Commit Line
	// State is the server's approval state.
	State Approval
	// Fingerprint is the definition shown; approving checks it.
	Fingerprint string
	// Known is set when Lines are the change from the approved earlier
	// definition; otherwise they are the whole definition.
	Known bool
	Lines []DefLine
	// Hosts are the hosts the definition adds to the approved earlier one,
	// or all its hosts when that isn't known.
	Hosts []Line
}

// DefLine is a line of a definition: Op is ' ', '-' or '+'.
type DefLine struct {
	Op   byte
	Text Line
}

// execProcess runs a command in the terminal; tests replace it.
var execProcess = tea.ExecProcess

// The keys of MCP servers.
var (
	keyApprove = key.NewBinding(key.WithKeys("a"), key.WithHelp("a", "approve"))
	keySignIn  = key.NewBinding(key.WithKeys("l"), key.WithHelp("l", "sign in"))
	keySignOut = key.NewBinding(key.WithKeys("o"), key.WithHelp("o", "sign out"))
	keyRevoke  = key.NewBinding(key.WithKeys("v"), key.WithHelp("v", "revoke"))
)

// mcpScreen is MCP servers: approval and sign-in of each server, and what
// the last session here got.
type mcpScreen struct {
	a    *app
	data MCPData
	sel  int
	// note is what the last action did, or why it failed.
	note   string
	failed bool
	// more is how far the lines below the table are scrolled: down on the
	// last row scrolls them.
	more int
	// reading is the number of the approve dialog whose data is being
	// read, 0 for none.
	reading, asked int
}

func newMCP(a *app) Screen { return &mcpScreen{a: a} }

func (s *mcpScreen) Load(snap *Snapshot) {
	ref := ""
	if r := s.row(); r != nil {
		ref = r.Ref
	}
	s.data = snap.MCP
	s.sel = 0
	for i, r := range s.data.Servers {
		if r.Ref == ref {
			s.sel = i
		}
	}
}

// row is the selected server, nil for none.
func (s *mcpScreen) row() *MCPServer {
	if s.sel < 0 || s.sel >= len(s.data.Servers) {
		return nil
	}
	return &s.data.Servers[s.sel]
}

// The actions each server offers.
func canApprove(r *MCPServer) bool { return r.Approval.pinned() && r.Approval != Approved }
func canRevoke(r *MCPServer) bool  { return r.Approval == Approved }
func canSignIn(r *MCPServer) bool  { return r.SignIn != SignInNotNeeded }
func canSignOut(r *MCPServer) bool { return r.SignIn != SignInNotNeeded }

// mcpViewMsg is the approve dialog's data, read in the background.
type mcpViewMsg struct {
	n    int
	view *MCPApproval
	ref  string
	err  error
}

// mcpDoneMsg is the end of an action: from names the dialog it was
// decided in.
type mcpDoneMsg struct {
	from dialog
	note string
	err  error
}

// mcpLoginMsg is the end of a sign-in in the terminal.
type mcpLoginMsg struct {
	id  string
	err error
}

func (s *mcpScreen) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case mcpViewMsg:
		// A key pressed since a asked for it, such as esc, cancels the
		// dialog.
		if msg.n != s.reading {
			return nil, true
		}
		s.reading = 0
		if msg.err != nil {
			s.note, s.failed = msg.err.Error(), true
			return nil, true
		}
		return openDialog(&approveDialog{a: s.a, ref: msg.ref, view: msg.view}), true
	case mcpDoneMsg:
		s.note, s.failed = msg.note, false
		if msg.err != nil {
			s.note, s.failed = msg.err.Error(), true
		}
		return reload, true
	case goToMsg:
		return s.goTo(msg), true
	case mcpLoginMsg:
		// The sign-in said what happened in the terminal; its state comes
		// with the new snapshot.
		s.note, s.failed = "back from signing in to "+msg.id, false
		if msg.err != nil {
			s.note, s.failed = "signing in to "+msg.id+" ended: "+msg.err.Error(), true
		}
		return reload, true
	case tea.KeyPressMsg:
		if !key.Matches(msg, keyApprove) {
			s.reading = 0
		}
		return s.key(msg)
	}
	return nil, false
}

// goTo selects the server that msg names and starts its action as its key
// does: the approve dialog or the sign-in. FixNone only selects it.
func (s *mcpScreen) goTo(msg goToMsg) tea.Cmd {
	i := slices.IndexFunc(s.data.Servers, func(r MCPServer) bool { return r.Ref == msg.name })
	if i < 0 {
		return nil
	}
	s.sel, s.more = i, 0
	if msg.action == FixNone {
		return nil
	}
	k := keyApprove
	if msg.action == FixSignIn {
		k = keySignIn
	}
	cmd, _ := s.key(tea.KeyPressMsg{Code: rune(k.Keys()[0][0]), Text: k.Keys()[0]})
	return cmd
}

func (s *mcpScreen) key(k tea.KeyPressMsg) (tea.Cmd, bool) {
	switch {
	case key.Matches(k, keyUp) && s.more > 0:
		s.more--
		return nil, true
	case key.Matches(k, keyUp):
		s.sel = max(s.sel-1, 0)
		return nil, true
	case key.Matches(k, keyDown) && s.sel >= len(s.data.Servers)-1:
		s.more++
		return nil, true
	case key.Matches(k, keyDown):
		s.sel++
		return nil, true
	}
	r := s.row()
	if r == nil {
		return nil, false
	}
	b, ctx, id, ref := s.a.backend, s.a.ctx, r.ID.String(), r.Ref
	switch {
	case key.Matches(k, keyApprove) && canApprove(r):
		if s.reading != 0 {
			return nil, true
		}
		s.asked++
		s.note, s.reading = "", s.asked
		n := s.asked
		return func() tea.Msg {
			v, err := b.MCPApproval(ctx, ref)
			return mcpViewMsg{n, v, ref, err}
		}, true
	case key.Matches(k, keyRevoke) && canRevoke(r):
		s.note = ""
		return openDialog(&confirmDialog{
			a: s.a, title: "Revoke " + short(id), what: "revoking " + id,
			text: []string{
				"Revoking withdraws the approval of " + id + " on this machine: new sessions don't start it until you approve it again.",
				"Its credentials and the provider's grants stay. Sessions that run now keep their connections; close them to stop those.",
			},
			key: keyRevoke, label: "Revoke",
			run: func() (string, error) {
				return "revoked approval of " + id + "; credentials and provider grants remain", b.Revoke(ctx, ref)
			},
		}), true
	case key.Matches(k, keySignOut) && canSignOut(r):
		s.note = ""
		text := []string{"Signing out deletes the tokens and secret values of " + id + " on this machine, for every agent. The server stays in the config."}
		if r.Remote {
			text = append(text,
				"Its client registration and callback port stay, so signing in again reuses them.",
				"The provider isn't told: the sign-in stays valid there until it expires or you remove it in the provider's settings.")
		}
		return openDialog(&confirmDialog{
			a: s.a, title: "Sign out of " + short(id), what: "signing out of " + id,
			text: text, key: keySignOut, label: "Sign out",
			run: func() (string, error) {
				return "deleted the sign-in and secret values of " + id + " on this machine", b.Logout(ctx, ref)
			},
		}), true
	case key.Matches(k, keySignIn) && canSignIn(r):
		s.note = ""
		return execProcess(b.LoginCommand(ref), func(err error) tea.Msg { return mcpLoginMsg{id, err} }), true
	}
	return nil, false
}

func (s *mcpScreen) Keys() []key.Binding {
	ks := []key.Binding{keyMove}
	if r := s.row(); r != nil {
		for _, k := range []struct {
			b  key.Binding
			ok bool
		}{{keyApprove, canApprove(r)}, {keySignIn, canSignIn(r)}, {keySignOut, canSignOut(r)}, {keyRevoke, canRevoke(r)}} {
			if k.ok {
				ks = append(ks, k.b)
			}
		}
	}
	return ks
}

func (s *mcpScreen) Status(p theme.Palette) (string, string) {
	here := 0
	for _, r := range s.data.Servers {
		if r.Here == Served {
			here++
		}
	}
	sub := theme.Paint(fmt.Sprintf("%s · %d used here", plural(len(s.data.Servers), "server"), here), p.Sub, p.Bg, false)
	return sub, ""
}

func (s *mcpScreen) View(p theme.Palette, w, h int) []string {
	bg := p.Bg
	text := func(t string, fg color.Color) string { return theme.Row(w, bg, theme.Paint("  "+t, fg, bg, false)) }
	if len(s.data.Servers) == 0 {
		below := s.below(p, w)
		s.more = max(min(s.more, len(below)-(h-2)), 0)
		out := []string{text("No MCP servers in the config or the manifests of its sources.", p.Sub)}
		return theme.Block(append(out, below[s.more:]...), w, h, bg)
	}
	below := append([]string{theme.Space(w, bg)}, s.details(p, w)...)
	below = append(below, s.below(p, w)...)
	// The table keeps at least three rows; what is below it gives way, and
	// scrolls.
	room := max(h-2-min(len(s.data.Servers), 3), 0)
	s.more = max(min(s.more, len(below)-room), 0)
	below = below[s.more:]
	below = below[:min(len(below), room)]
	n := max(h-2-len(below), 1)
	top := min(max(s.sel-n+1, 0), max(len(s.data.Servers)-n, 0))
	return theme.Block(append(s.table(p, w, top, n), below...), w, h, bg)
}

// table is the servers' table, with rows top to top+n.
func (s *mcpScreen) table(p theme.Palette, w, top, n int) []string {
	heads := []string{"", "SERVER", "FROM", "APPROVAL", "SIGN-IN", "HERE"}
	widths := []int{3, 18, 16, 15, 20, 0}
	if w < 90 {
		heads = []string{"", "SERVER", "APPROVAL", "SIGN-IN", "HERE"}
		widths = []int{3, 16, 15, 20, 0}
	}
	var rows [][]theme.Cell
	end := min(top+n, len(s.data.Servers))
	for _, r := range s.data.Servers[top:end] {
		icon := theme.Cell{S: "✓", C: p.Ok, Bold: true}
		if r.Approval.toApprove() || r.SignIn == SignInNeeded || r.Approval == ApprovalUnknown || r.SignIn == SignInUnknown {
			icon = theme.Cell{S: "!", C: p.Warn, Bold: true}
		}
		from := theme.Cell{S: "config", C: p.Sub}
		if !r.Source.Empty() {
			from.S = "source " + r.Source.String()
		}
		row := []theme.Cell{icon, {S: r.ID.String(), C: p.Server, Bold: true}}
		if w >= 90 {
			row = append(row, from)
		}
		rows = append(rows, append(row, approvalCell(p, r), s.signInCell(p, r), hereCell(p, r)))
	}
	return p.Table(w, heads, widths, rows, s.sel-top)
}

func approvalCell(p theme.Palette, r MCPServer) theme.Cell {
	switch r.Approval {
	case Approved:
		return theme.Cell{S: "approved", C: p.Sub}
	case ApprovalNeeded:
		return theme.Cell{S: "needs approval", C: p.Warn}
	case ApprovalChanged:
		return theme.Cell{S: "approve again", C: p.Warn}
	case ApprovalDeclined:
		return theme.Cell{S: "declined", C: p.Dim}
	case ApprovalUnknown:
		return theme.Cell{S: "can't be read", C: p.Err}
	}
	return theme.Cell{S: "not needed", C: p.Dim}
}

func (s *mcpScreen) signInCell(p theme.Palette, r MCPServer) theme.Cell {
	switch r.SignIn {
	case SignedIn:
		return theme.Cell{S: "signed in", C: p.Sub}
	case SignInNeeded:
		c := theme.Cell{S: "needs sign-in", C: p.Warn}
		if !r.SignInAt.IsZero() {
			c.S += " · " + ago(max(s.a.now().Sub(r.SignInAt), 0))
		}
		return c
	case SignInNotKnown:
		return theme.Cell{S: "not known yet", C: p.Dim}
	case SignInNotDone:
		return theme.Cell{S: "not signed in", C: p.Sub}
	case SignInUnknown:
		return theme.Cell{S: "can't be read", C: p.Err}
	}
	return theme.Cell{S: "none needed", C: p.Dim}
}

func hereCell(p theme.Palette, r MCPServer) theme.Cell {
	switch r.Here {
	case Served:
		return theme.Cell{S: "yes", C: p.Text}
	case BoundUnapproved:
		return theme.Cell{S: "bound, unapproved", C: p.Warn}
	}
	return theme.Cell{S: "no", C: p.Dim}
}

// details are the selected server's states in full, with the CLI's words.
func (s *mcpScreen) details(p theme.Palette, w int) []string {
	r := s.row()
	if r == nil {
		return nil
	}
	bg := p.Bg
	kind := "local"
	if r.Remote {
		kind = "remote"
	}
	from := "the config"
	if !r.Source.Empty() {
		from = "source " + r.Source.String()
		if !r.Commit.Empty() {
			from += " at " + r.Commit.String()
		}
	}
	var out []string
	for _, l := range cut(r.ID.String(), w-4) {
		out = append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Paint(l, p.Server, bg, true)))
	}
	field := func(name, value string, fg color.Color) {
		for i, l := range theme.Wrap(value, w-14) {
			label := ""
			if i == 0 {
				label = name
			}
			out = append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Fit(theme.Paint(label, p.Dim, bg, false), 10, bg), theme.Paint(l, fg, bg, false)))
		}
	}
	field("from", from+", "+kind, p.Sub)
	if r.Approval.pinned() {
		fg := p.Sub
		if r.Approval.toApprove() || r.Approval == ApprovalUnknown {
			fg = p.Warn
		}
		field("approval", r.ApprovalText.String(), fg)
	}
	signIn, fg := r.SignInText.String(), p.Sub
	if r.SignIn == SignInNeeded {
		fg = p.Warn
		if !r.SignInAt.IsZero() {
			signIn += " (" + ago(max(s.a.now().Sub(r.SignInAt), 0)) + " ago)"
		}
	}
	field("sign-in", signIn, fg)
	switch r.Here {
	case Served:
		field("here", "sessions here get it", p.Sub)
	case BoundUnapproved:
		field("here", "bound here, but sessions don't get it until it is approved", p.Warn)
	default:
		field("here", "not bound here", p.Dim)
	}
	if !r.Notes.Empty() {
		field("notes", r.Notes.String(), p.Sub)
	}
	return out
}

// below are the last action's note, the key file's warning and the last
// session here.
func (s *mcpScreen) below(p theme.Palette, w int) []string {
	bg := p.Bg
	var out []string
	if s.note != "" {
		icon, fg := "✓ ", p.Ok
		if s.failed {
			icon, fg = "✕ ", p.Err
		}
		for i, l := range theme.Wrap(NewLine(s.note).String(), w-6) {
			if i > 0 {
				icon = "  "
			}
			out = append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Paint(icon, fg, bg, true), theme.Paint(l, fg, bg, false)))
		}
	}
	if !s.data.Credentials.Empty() {
		creds, fg := "credentials: "+s.data.Credentials.String(), p.Dim
		if s.data.KeyFile {
			creds, fg = creds+" (no OS keychain was usable: any process of yours can read the credentials)", p.Warn
		}
		for _, l := range theme.Wrap(creds, w-4) {
			out = append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Paint(l, fg, bg, false)))
		}
	}
	out = append(out, theme.Space(w, bg))
	ss := s.data.Session
	if ss == nil {
		return append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Paint("LAST SESSION HERE", p.Dim, bg, true), theme.Paint("  none yet with ctxtra's MCP proxy", p.Dim, bg, false)))
	}
	age := ""
	if !ss.Started.IsZero() {
		age = ", " + ago(max(s.a.now().Sub(ss.Started), 0)) + " ago"
	}
	out = append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Paint("LAST SESSION HERE", p.Dim, bg, true), theme.Paint("  "+ss.Agent.String()+age, p.Sub, bg, false)))
	own := fmt.Sprintf(" · ctxtra's own start %.2f s", float64(ss.ResolveMs)/1000)
	var times string
	switch {
	case ss.ListMs > 0:
		times = fmt.Sprintf("first tool list after %s (waits up to %s)%s", seconds(ss.ListMs), seconds(ss.DeadlineMs), own)
	case ss.ResolveMs > 0:
		times = fmt.Sprintf("no tool list answered yet (waits up to %s)%s", seconds(ss.DeadlineMs), own)
	default:
		times = "first tool list waits up to " + seconds(ss.DeadlineMs)
	}
	for _, l := range theme.Wrap(times, w-4) {
		out = append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Paint(l, p.Sub, bg, false)))
	}
	late := "added with a tool list change"
	if ss.KeepsFirstList {
		late = "this session didn't get its tools"
	}
	for _, sv := range ss.Servers {
		var t string
		fg := p.Sub
		switch sv.State {
		case Ready:
			t = "ready after " + seconds(sv.Ms) + credTime(sv)
		case Late:
			t = "later: " + sv.Reason.String() + ", after " + seconds(sv.Ms) + credTime(sv) + "; " + late
			fg = p.Warn
		default:
			t = "missing: " + sv.Reason.String() + credTime(sv)
			fg = p.Warn
		}
		for i, l := range theme.Wrap(t, w-18) {
			name := ""
			if i == 0 {
				name = sv.Name.String()
			}
			out = append(out, theme.Row(w, bg, theme.Space(2, bg), theme.Fit(theme.Paint(name, p.Text, bg, false), 14, bg), theme.Paint(l, fg, bg, false)))
		}
	}
	return out
}

func seconds(ms int64) string { return fmt.Sprintf("%.1f s", float64(ms)/1000) }

func credTime(s MCPSessionServer) string {
	if s.CredMs < 10 {
		return ""
	}
	return fmt.Sprintf(" (reading its credentials: %.2f s)", float64(s.CredMs)/1000)
}

// mcpAttention is what needs the user on MCP servers: servers to approve,
// and sign-ins that a state file says are needed.
func mcpAttention(s *Snapshot) []Item {
	var out []Item
	for _, r := range s.MCP.Servers {
		if r.Approval.toApprove() {
			out = append(out, Item{Screen: MCP, Title: NewLine("Approve " + r.ID.String()), Detail: r.ApprovalText, Icon: "◇",
				Open: goTo(MCP, FixApprove, r.Ref)})
		}
		if r.SignIn == SignInNeeded {
			out = append(out, Item{Screen: MCP, Title: NewLine("Sign in to " + r.ID.String()), Detail: r.SignInText, Icon: "◇",
				At: r.SignInAt, Open: goTo(MCP, FixNone, r.Ref)})
		}
	}
	return out
}

// approveDialog shows a server's definition, as its change from the
// approved earlier one when that is known, and approves it on a.
type approveDialog struct {
	a    *app
	ref  string
	view *MCPApproval
	// off is the first line shown; page the number shown at the last draw.
	off, page int
	busy      bool
	// lines are the content drawn at width, kept between draws.
	lines []string
	width int
	text  color.Color
}

func (d *approveDialog) Title() string   { return "Approve " + short(d.view.ID.String()) }
func (d *approveDialog) Width(w int) int { return min(w-20, 88) }

var keyMCPScroll = key.NewBinding(key.WithKeys("up", "down"), key.WithHelp("↑↓", "scroll"))

func (d *approveDialog) Keys() []key.Binding { return []key.Binding{keyMCPScroll, keyApprove} }

// Busy is set while the approval is written.
func (d *approveDialog) Busy() bool { return d.busy }

func (d *approveDialog) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case mcpDoneMsg:
		if msg.from == d {
			return closeDialog(d), true
		}
	case tea.KeyPressMsg:
		switch {
		case key.Matches(msg, keyUp):
			d.off--
		case key.Matches(msg, keyDown):
			d.off++
		case msg.String() == "pgup":
			d.off -= max(d.page-1, 1)
		case msg.String() == "pgdown", msg.String() == "space":
			d.off += max(d.page-1, 1)
		case msg.String() == "home":
			d.off = 0
		case msg.String() == "end":
			d.off = 1 << 30
		case key.Matches(msg, keyApprove):
			if d.busy {
				return nil, true
			}
			d.busy = true
			b, ctx, ref, fp, id := d.a.backend, d.a.ctx, d.ref, d.view.Fingerprint, d.view.ID.String()
			return d.a.write("approving "+id, func() tea.Msg {
				return mcpDoneMsg{d, "approved " + id + " on this machine; no connection or command started", b.Approve(ctx, ref, fp)}
			}), true
		default:
			return nil, false
		}
		return nil, true
	}
	return nil, false
}

func (d *approveDialog) View(p theme.Palette, w, h int) []string {
	c := p.Panel
	if d.lines == nil || d.width != w || d.text != p.Text {
		d.lines, d.width, d.text = d.content(p, w), w, p.Text
	}
	lines := d.lines
	page := max(h-2, 1)
	d.page = page
	d.off = max(min(d.off, len(lines)-page), 0)
	end := min(d.off+page, len(lines))
	out := append([]string(nil), lines[d.off:end]...)
	out = append(out, theme.Space(w, c))
	where := ""
	if len(lines) > page {
		where = theme.Paint(fmt.Sprintf("lines %d–%d of %d", d.off+1, end, len(lines)), p.Dim, c, false)
	}
	bs := p.Button("esc", "Cancel", false, c) + theme.Space(2, c) + p.Button("a", "Approve", true, c)
	if d.busy {
		bs = p.Button("a", "Approving…", true, c)
	}
	return append(out, theme.Split(where, bs, w, c))
}

// content is every line of the dialog, w cells wide.
func (d *approveDialog) content(p theme.Palette, w int) []string {
	c, v := p.Panel, d.view
	var out []string
	para := func(s string, fg color.Color) {
		for _, l := range theme.Wrap(s, w) {
			out = append(out, theme.Row(w, c, theme.Paint(l, fg, c, false)))
		}
	}
	from := ""
	if !v.Source.Empty() {
		from = "   from source " + v.Source.String()
		if !v.Commit.Empty() {
			from += " at " + v.Commit.String()
		}
	}
	out = append(out, theme.Row(w, c, theme.Paint(v.ID.String(), p.Server, c, true), theme.Paint(from, p.Dim, c, false)))
	switch v.State {
	case ApprovalChanged:
		para("Its definition changed since you approved it. Approve it again to use it.", p.Sub)
	case ApprovalDeclined:
		para("You declined it on this machine. Approve it to use it.", p.Sub)
	default:
		para("It isn't approved on this machine. Approve it to use it.", p.Sub)
	}
	out = append(out, theme.Space(w, c), theme.Row(w, c, theme.Paint("Definition", p.Sub, c, true)))
	if !v.Known {
		para("The earlier approved definition isn't known: this is the whole definition.", p.Warn)
	}
	for _, l := range v.Lines {
		bg, fg, mark := p.Sunken, p.Sub, "  "
		switch l.Op {
		case '+':
			bg, fg, mark = p.AddBg, p.Ok, "+ "
		case '-':
			bg, fg, mark = p.DelBg, p.Err, "- "
		}
		for i, part := range cut(l.Text.String(), w-3) {
			if i > 0 {
				mark = "  "
			}
			out = append(out, theme.Row(w, bg, theme.Space(1, bg), theme.Paint(mark+part, fg, bg, false)))
		}
	}
	what := "new host: "
	if !v.Known {
		what = "host: "
	}
	for _, host := range v.Hosts {
		for i, l := range theme.Wrap("⚠ "+what+host.String(), w) {
			if i > 0 {
				l = "  " + l
			}
			out = append(out, theme.Row(w, c, theme.Paint(l, p.Warn, c, true)))
		}
	}
	out = append(out, theme.Space(w, c))
	para("Approving connects to nothing and starts no command. A new address may ask you to sign in again.", p.Dim)
	para("Accepting the commit, this approval and the sign-in are separate decisions.", p.Dim)
	return out
}

// cut breaks s into lines of at most w cells, keeping every space.
func cut(s string, w int) []string {
	w = max(w, 2)
	var out []string
	var b strings.Builder
	n := 0
	for _, r := range s {
		rw := ansi.StringWidth(string(r))
		if n+rw > w {
			out = append(out, b.String())
			b.Reset()
			n = 0
		}
		b.WriteRune(r)
		n += rw
	}
	return append(out, b.String())
}

// short is a server's ID cut to fit a dialog's title, which is narrower
// than the smallest dialog.
func short(id string) string {
	if theme.Width(id) > 40 {
		return ansi.Truncate(id, 40, "…")
	}
	return id
}

// confirmDialog asks before an action that changes what sessions get.
type confirmDialog struct {
	a     *app
	title string
	// what says what run does, while quitting waits for it.
	what  string
	text  []string
	key   key.Binding
	label string
	run   func() (note string, err error)
	busy  bool
}

func (d *confirmDialog) Title() string       { return d.title }
func (d *confirmDialog) Width(w int) int     { return min(w-20, 72) }
func (d *confirmDialog) Keys() []key.Binding { return []key.Binding{d.key} }

// Busy is set while the confirmed action runs.
func (d *confirmDialog) Busy() bool { return d.busy }

func (d *confirmDialog) Update(msg tea.Msg) (tea.Cmd, bool) {
	switch msg := msg.(type) {
	case mcpDoneMsg:
		if msg.from == d {
			return closeDialog(d), true
		}
	case tea.KeyPressMsg:
		if !key.Matches(msg, d.key) {
			return nil, false
		}
		if !d.busy {
			d.busy = true
			return d.a.write(d.what, func() tea.Msg {
				note, err := d.run()
				return mcpDoneMsg{d, note, err}
			}), true
		}
		return nil, true
	}
	return nil, false
}

func (d *confirmDialog) View(p theme.Palette, w, h int) []string {
	c := p.Panel
	var out []string
	for i, t := range d.text {
		if i > 0 {
			out = append(out, theme.Space(w, c))
		}
		for _, l := range theme.Wrap(t, w) {
			out = append(out, theme.Row(w, c, theme.Paint(l, p.Sub, c, false)))
		}
	}
	out = append(out[:min(len(out), max(h-2, 0))], theme.Space(w, c))
	ok := p.Button(d.key.Help().Key, d.label, true, c)
	if d.busy {
		return append(out, buttons(p, w, ok))
	}
	return append(out, buttons(p, w, p.Button("esc", "Cancel", false, c), ok))
}
