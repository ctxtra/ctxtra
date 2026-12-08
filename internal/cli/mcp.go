package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
	"go.yaml.in/yaml/v3"

	"github.com/ctxtra/ctxtra/internal/agent"
	"github.com/ctxtra/ctxtra/internal/agent/registry"
	"github.com/ctxtra/ctxtra/internal/catalog"
	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/edit"
	"github.com/ctxtra/ctxtra/internal/mcp/creds"
	"github.com/ctxtra/ctxtra/internal/mcp/names"
	"github.com/ctxtra/ctxtra/internal/mcp/oauth"
	"github.com/ctxtra/ctxtra/internal/mcp/proxy"
	"github.com/ctxtra/ctxtra/internal/mcp/upstream"
	"github.com/ctxtra/ctxtra/internal/paths"
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/setup"
	"github.com/ctxtra/ctxtra/internal/state"
	"github.com/ctxtra/ctxtra/internal/term"
	"github.com/ctxtra/ctxtra/internal/yamlx"
)

// mcpConnectTimeout bounds how long add and show wait for a server.
const mcpConnectTimeout = 30 * time.Second

func (a *app) mcpCmd() *cobra.Command {
	c := &cobra.Command{
		Use:                   "mcp",
		DisableFlagsInUseLine: true,
		Short:                 "Add, list, show and remove MCP servers",
		Long: `MCP servers that sessions get by folder, like instructions and skills, through one
MCP server named ctxtra-proxy that ctxtra setup adds to each agent.`,
		Example: `  ctxtra mcp add pg -- npx -y @modelcontextprotocol/server-postgres postgresql://localhost/dev
  ctxtra mcp list`,
		GroupID: "config",
		RunE:    group,
	}
	c.AddCommand(a.mcpAddCmd(), a.mcpListCmd(), a.mcpShowCmd(), a.mcpStatusCmd(), a.mcpLoginCmd(), a.mcpLogoutCmd(), a.mcpRemoveCmd(), a.mcpApprovalCmd(false), a.mcpApprovalCmd(true), mcpProxyCmd())
	return c
}

// mcpProxyCmd documents the proxy entry point. Run calls the proxy before
// the command tree, so this command never runs.
func mcpProxyCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "proxy AGENT",
		Short: "The MCP server that ctxtra setup adds to each agent",
		Long: `The command of the MCP server named ctxtra-proxy that ctxtra setup adds to each agent:
it serves the tools of the MCP servers bound to its working directory, the
session folder, and forwards each call. It ignores arguments it doesn't know
and never fails a session. You don't run it yourself.`,
		Hidden:                true,
		DisableFlagParsing:    true,
		DisableFlagsInUseLine: true,
		Run:                   func(*cobra.Command, []string) {},
	}
}

type mcpAddOptions struct {
	env, passEnv    []string
	headers, scopes []string
	use             string
	secretEnv       []string
	secretHeaders   []string
	clientID        string
	clientSecret    bool
	notes           string
	noLogin         bool
	dryRun          bool
	noInput         bool
	interactive     bool
	signIn          signInOptions
}

func (a *app) mcpAddCmd() *cobra.Command {
	var o mcpAddOptions
	c := &cobra.Command{
		Use:   "add NAME (URL | -- COMMAND [ARG]... | --use SOURCE:SERVER)",
		Short: "Add an MCP server to the config",
		Long: `Add an MCP server to the config: a local one, started as COMMAND in the
session folder, or a remote one at URL. Then it lists the tools that sessions
will see. Bind the server to folders with ctxtra binding add --mcp-server NAME.

NAME is 1 to 20 characters of a-z, 0-9 and _. The program must be an absolute
path or a name in PATH. A local server gets only its --env, --pass-env and
--secret-env variables and a few base ones (PATH, HOME, proxy settings), not
the agent's.

A remote server that uses OAuth is signed in to right away, in your browser,
unless --no-login is given; signing in needs a terminal.

ctxtra asks for the values of --secret-env, --secret-header and
--client-secret in the terminal, or reads them from stdin, one per line, and
stores them encrypted, never in the config. --header NAME=VALUE writes a
fixed header in the config; --scope SCOPE writes an OAuth scope. Both repeat
and apply only to remote servers.

--use SOURCE:SERVER gives a source's server this name everywhere in the
config. It contacts no server and changes no sign-in or approval. Give no
URL, command or definition flags with --use.`,
		Example: `  ctxtra mcp add pg --env PGUSER=dev --secret-env PGPASSWORD -- npx -y @modelcontextprotocol/server-postgres postgresql://localhost/dev
  ctxtra mcp add linear_work https://mcp.linear.app/mcp --notes 'the work workspace'
  ctxtra mcp add internal https://mcp.internal.example/mcp --secret-header Authorization --no-login`,
		Args: func(c *cobra.Command, args []string) error {
			if len(args) == 0 {
				return errors.New("expected NAME")
			}
			return nil
		},
		RunE: a.run(func(c *cobra.Command, args []string) error {
			if c.Flags().Changed("use") {
				if len(args) != 1 || c.ArgsLenAtDash() >= 0 {
					return errors.New("--use takes only NAME and SOURCE:SERVER; leave out the URL or command")
				}
				var other []string
				c.Flags().Visit(func(f *pflag.Flag) {
					if f.Name != "use" && f.Name != "dry-run" && f.Name != "no-input" {
						other = append(other, "--"+f.Name)
					}
				})
				if len(other) > 0 {
					return fmt.Errorf("--use gives the source's server a new name; leave out %s", strings.Join(other, ", "))
				}
				return code(mcpUse(a.IO, args[0], o.use, o.dryRun))
			}
			dash := c.ArgsLenAtDash()
			var url string
			var command []string
			switch {
			case dash == 1 && len(args) > 1:
				command = args[1:]
			case dash < 0 && len(args) == 2:
				url = args[1]
			case dash < 0 && len(args) > 2:
				return fmt.Errorf("unexpected argument %q; put a local server's command after --", args[2])
			default:
				return errors.New("expected a URL, or -- and a command")
			}
			o.noInput, o.interactive = a.noInput, !a.noInput && Interactive(a.IO)
			return code(mcpAdd(a.IO, args[0], url, command, o))
		}),
	}
	f := c.Flags()
	f.StringVar(&o.use, "use", "", "give the source's server `SOURCE:SERVER` this name everywhere in the config")
	f.StringArrayVar(&o.headers, "header", nil, "send a remote server the header `NAME=VALUE` (repeatable)")
	f.StringArrayVar(&o.scopes, "scope", nil, "request the OAuth scope `SCOPE` from a remote server (repeatable)")
	f.StringArrayVar(&o.env, "env", nil, "give a local server the variable `NAME=VALUE` (repeatable)")
	f.StringArrayVar(&o.passEnv, "pass-env", nil, "pass a local server the variable `NAME` from the agent's environment (repeatable)")
	f.StringArrayVar(&o.secretEnv, "secret-env", nil, "give a local server the variable `NAME`, with a value ctxtra asks for and stores (repeatable)")
	f.StringArrayVar(&o.secretHeaders, "secret-header", nil, "send a remote server the header `NAME`, with a value ctxtra asks for and stores (repeatable)")
	f.StringVar(&o.clientID, "client-id", "", "the `ID` of your own OAuth app for a remote server")
	f.BoolVar(&o.clientSecret, "client-secret", false, "ask for the secret of the --client-id app, and store it")
	f.StringVar(&o.notes, "notes", "", "your notes about the server, such as which account to use")
	f.BoolVar(&o.noLogin, "no-login", false, "don't sign in now (remote servers)")
	f.BoolVar(&o.signIn.noBrowser, "no-browser", false, "print the sign-in link instead of opening a browser, and accept the address it ends at")
	f.IntVar(&o.signIn.callbackPort, "callback-port", 0, "listen for the sign-in on this `PORT`, as your own app expects; it is stored")
	f.BoolVar(&o.dryRun, "dry-run", false, "show the change; change nothing, start and connect to nothing")
	return c
}

func mcpAdd(stdio IO, name, url string, command []string, o mcpAddOptions) int {
	s := newSources(stdio)
	fail := func(err error) int { return s.fail("mcp add", err) }
	if err := config.CheckServerName(name); err != nil {
		return fail(err)
	}
	if o.clientSecret && o.clientID == "" {
		return fail(errors.New("--client-secret needs --client-id"))
	}
	n := &yaml.Node{Kind: yaml.MappingNode}
	add := func(key string, v *yaml.Node) { n.Content = append(n.Content, yamlx.Text(key), v) }
	if url != "" {
		add("url", yamlx.Text(url))
	} else {
		add("command", textListNode(command))
	}
	for _, m := range []struct {
		flag, key string
		values    []string
	}{{"env", "env", o.env}, {"header", "headers", o.headers}} {
		if len(m.values) == 0 {
			continue
		}
		node := &yaml.Node{Kind: yaml.MappingNode}
		for _, kv := range m.values {
			k, v, ok := strings.Cut(kv, "=")
			if !ok || k == "" {
				return fail(fmt.Errorf("--%s %q: expected NAME=VALUE", m.flag, kv))
			}
			node.Content = append(node.Content, yamlx.Text(k), yamlx.Text(v))
		}
		add(m.key, node)
	}
	for _, l := range []struct {
		key    string
		values []string
	}{{"pass-env", o.passEnv}, {"secret-env", o.secretEnv}, {"secret-headers", o.secretHeaders}, {"scopes", o.scopes}} {
		if len(l.values) > 0 {
			add(l.key, textListNode(l.values))
		}
	}
	if o.clientID != "" {
		add("client-id", yamlx.Text(o.clientID))
	}
	if o.notes != "" {
		add("notes", yamlx.Text(o.notes))
	}
	var added upstream.Server
	var changed bool
	change := func(ed *config.Editor) error {
		ok, err := ed.Add(config.MCPServers, name, n, config.Place{})
		if err != nil {
			return err
		}
		changed = ok
		env := resolve.LoadData(s.file, ed.Bytes(), registry.Names())
		srv := env.Config.MCPServer(name)
		if srv == nil || srv.Broken() {
			var problems []string
			if srv != nil {
				for _, e := range srv.Errs {
					problems = append(problems, e.Error())
				}
			}
			return fmt.Errorf("the server would be left out; nothing changed:\n  %s", strings.Join(problems, "\n  "))
		}
		found, _ := env.Catalog.Server(name)
		added = found.Server
		return nil
	}
	data, err := readConfig(s.file)
	if err == nil {
		var ed *config.Editor
		if ed, err = config.NewEditor(data); err == nil {
			err = change(ed)
		}
	}
	if err != nil {
		return fail(err)
	}
	if !changed {
		fmt.Fprintf(s.Out, "the MCP server %s is in the config already\n", name)
		return 0
	}
	if o.dryRun {
		fmt.Fprintf(s.Out, "would add the MCP server %s to %s: %s\n", name, paths.Tilde(s.file), describeServer(added))
		fmt.Fprintln(s.Out, "nothing changed (--dry-run)")
		return 0
	}
	store := openStore()
	existing, generation, err := store.Binding(added)
	if err != nil {
		return fail(err)
	}
	reuse := existing != nil
	if reuse && (o.clientSecret || o.signIn.callbackPort != 0) {
		return fail(fmt.Errorf("%s already has credentials shared by agent sessions; add does not replace secrets or callback settings. Add without --client-secret and --callback-port, then use ctxtra mcp login %s to change them", name, name))
	}
	var secrets secretValues
	filled := false
	if reuse {
		// Values for secret names the shared record lacks are added; the
		// generation guard makes sure no other write came in between.
		if env, headers := existing.MissingSecrets(added); len(env)+len(headers) > 0 {
			if secrets, err = askSecrets(stdio, o.noInput, name, env, headers, false); err != nil {
				return fail(err)
			}
			maps.Copy(secrets.env, existing.Secrets.Env)
			maps.Copy(secrets.headers, existing.Secrets.Headers)
			filled = true
		}
	} else {
		secrets, err = askSecrets(stdio, o.noInput, name, added.SecretEnv, added.SecretHeaders, o.clientSecret)
		if err != nil {
			return fail(err)
		}
	}
	ctx, stop := signalContext()
	defer stop()
	// A remote server that answers a request without a token with 401
	// uses OAuth: sign in now, in the terminal, or later with login.
	var ch *oauth.Challenge
	if !reuse && !added.Local() && !o.noLogin {
		if ch, err = detectOAuth(ctx, added, secrets.headers); err != nil {
			return fail(fmt.Errorf("can't reach %s: %w; to add it anyway, add --no-login", name, err))
		}
		if ch != nil && !o.interactive {
			return fail(fmt.Errorf("%w; nothing changed: add --no-login, and run ctxtra mcp login %s in your terminal later", errNeedsTerminal, name))
		}
	}
	// Validate shared credentials before writing config, then save settings
	// only after that write succeeds, keeping both locks until completion.
	commit := func(write func() error) error {
		guard := creds.WriteGuard{ExpectedGeneration: &generation, CreateOnly: !reuse}
		if secrets.empty() && o.signIn.callbackPort == 0 {
			_, err := store.CommitSettings(added, guard, nil, write)
			return err
		}
		r, err := storeSecretsAfter(s.Err, store, added, secrets, o.signIn.callbackPort, guard, write)
		if err == nil {
			generation = r.Generation
		}
		return err
	}
	if err := s.writeCommit(func(tx *edit.Tx) error { return change(tx.Config) }, commit); err != nil {
		return fail(err)
	}
	fmt.Fprintf(s.Out, "added the MCP server %s to %s: %s\n", name, paths.Tilde(s.file), describeServer(added))
	switch {
	case filled:
		fmt.Fprintf(s.Out, "reusing the existing shared credentials of %s; stored the values of its new secret names, without changing other values or the authorization\n", name)
	case reuse:
		if existing.Token.Access == "" && len(existing.Secrets.Env) == 0 && len(existing.Secrets.Headers) == 0 {
			fmt.Fprintf(s.Out, "retained the shared registration of %s; no access token or secret values are stored. Run ctxtra mcp login %s if sign-in is needed.\n", name, name)
		} else {
			fmt.Fprintf(s.Out, "reusing the existing shared credentials of %s; no secret values or authorization changed. Run ctxtra mcp login %s to change them.\n", name, name)
		}
	case !secrets.empty():
		fmt.Fprintf(s.Out, "stored its secret values, encrypted, in %s\n", paths.Tilde(store.Dir))
	}
	signedIn := ch == nil
	if ch != nil {
		o.signIn.clientSecret = secrets.clientSecret
		o.signIn.expectedGeneration = &generation
		o.signIn.createOnly = secrets.empty() && o.signIn.callbackPort == 0
		if err := signInTo(ctx, stdio, store, added, ch, o.signIn); err != nil {
			fmt.Fprintf(s.Err, "ctxtra mcp add: the sign-in failed: %v\nThe server is added; sign in with ctxtra mcp login %s\n", err, name)
		} else {
			signedIn = true
		}
	}
	if added.Local() || !o.noLogin && signedIn {
		wd, _ := os.Getwd()
		if tools, err := serverTools(added, wd, false); err != nil {
			fmt.Fprintf(s.Err, "warning: couldn't list its tools: %v; check it with ctxtra mcp show %s\n", err, name)
		} else {
			printTools(s.Out, tools)
		}
	}
	fmt.Fprintf(s.Out, "\nNext: bind it to folders, for example ctxtra binding add %s --dir '~/dev/**' --mcp-server %s\n", name, name)
	if stale := agentsNeedingSetup(); len(stale) > 0 {
		fmt.Fprintf(s.Out, "and run ctxtra setup: ctxtra's MCP proxy in %s needs it\n", strings.Join(stale, ", "))
	}
	return 0
}

// mcpUse writes only a name: approval and credentials still belong to
// the source's server, and adding a name never contacts that server.
func mcpUse(stdio IO, name, use string, dry bool) int {
	s := newSources(stdio)
	if err := config.CheckServerName(name); err != nil {
		return s.fail("mcp add", err)
	}
	n := &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{yamlx.Text("use"), yamlx.Text(use)}}
	var changed bool
	err := s.editEntry(dry, func(ed *config.Editor) error {
		var err error
		changed, err = ed.Add(config.MCPServers, name, n, config.Place{})
		if err != nil || !changed {
			return err
		}
		if err := ed.Check(config.Options{Agents: registry.Names()}); err != nil {
			return err
		}
		env := resolve.LoadData(s.file, ed.Bytes(), registry.Names())
		if _, ok := env.Catalog.Server(name); !ok {
			return fmt.Errorf("%s: no usable source server %s; nothing changed", name, use)
		}
		return nil
	})
	if err != nil {
		return s.fail("mcp add", err)
	}
	verb := "added"
	if dry {
		verb = "would add"
	}
	if !changed {
		fmt.Fprintf(s.Out, "the MCP server %s is in the config already: use %s\n", name, use)
	} else {
		fmt.Fprintf(s.Out, "%s MCP server %s: use %s\n", verb, name, use)
	}
	if dry {
		fmt.Fprintln(s.Out, "nothing changed (--dry-run)")
	}
	return 0
}

// agentsNeedingSetup are the agents set up for ctxtra whose MCP entry is
// missing or out of date for the config, such as Codex's env_vars for a
// new pass-env name.
func agentsNeedingSetup() []string {
	setups, _, _ := state.LoadSetups()
	// A config that can't be used is reported where it is read.
	mcp, _ := setup.LoadMCP()
	var out []string
	for _, a := range registry.All() {
		m, ok := a.(agent.MCPAgent)
		if !ok || !setups.Known(a.Name(), a.ConfigPath()) {
			continue
		}
		if len(m.MCP().CheckMCP("", agent.MCPCheck{Want: true, EnvPass: mcp.EnvPass})) > 0 {
			out = append(out, a.Name())
		}
	}
	return out
}

// storeSecrets stores the secret values of srv, creating the store's key
// when there is none.
func storeSecrets(errOut io.Writer, store *creds.Store, srv upstream.Server, v secretValues, callbackPort int, guard creds.WriteGuard) (*creds.Record, error) {
	return storeSecretsAfter(errOut, store, srv, v, callbackPort, guard, nil)
}

func storeSecretsAfter(errOut io.Writer, store *creds.Store, srv upstream.Server, v secretValues, callbackPort int, guard creds.WriteGuard, commit func() error) (*creds.Record, error) {
	fileKey, err := store.EnsureKey()
	if err != nil {
		return nil, err
	}
	if fileKey {
		warnFileKey(errOut, store)
	}
	settings := creds.Settings{}
	if len(v.env) > 0 || len(v.headers) > 0 {
		settings.Secrets = &creds.Secrets{Env: v.env, Headers: v.headers}
	}
	if v.clientSecret != "" {
		settings.ClientSecret = &v.clientSecret
	}
	if callbackPort != 0 {
		settings.CallbackPort = &callbackPort
	}
	return store.CommitSettings(srv, guard, &settings, commit)
}

func describeServer(s upstream.Server) string {
	if s.Local() {
		return "local, " + term.Sanitize(strings.Join(s.Command, " "))
	}
	return "remote, " + term.Sanitize(s.URL)
}

// serverTools connects to s, started in dir, and names its tools as
// sessions see them. With stderr, a local server's stderr goes to ours.
func serverTools(s upstream.Server, dir string, stderr bool) ([]names.Name, error) {
	// A signal stops the server with every process it started.
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT, syscall.SIGHUP)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, mcpConnectTimeout)
	defer cancel()
	var errOut io.Writer
	if stderr {
		errOut = os.Stderr
	}
	// Started and stopped like the proxy starts and stops it, with every
	// process it starts.
	store := openStore()
	d := proxy.Dialer{Secrets: store, Tokens: store, Stderr: errOut}
	up, err := d.Dial(ctx, s, dir, mcp.NewClient(&mcp.Implementation{Name: "ctxtra"}, &mcp.ClientOptions{Capabilities: &mcp.ClientCapabilities{}}))
	if err != nil {
		return nil, err
	}
	defer up.Close()
	list, err := proxy.ListTools(ctx, up.Session)
	if err != nil {
		return nil, err
	}
	var tools []names.Tool
	for _, t := range list {
		tools = append(tools, names.Tool{Server: s.Name, Name: t.Name})
	}
	named, _ := names.Assign(tools)
	return named, nil
}

func printTools(w interface{ Write([]byte) (int, error) }, tools []names.Name) {
	if len(tools) == 0 {
		fmt.Fprintln(w, "it has no tools")
		return
	}
	fmt.Fprintln(w, "tools sessions see:")
	for _, t := range tools {
		if t.Shortened {
			fmt.Fprintf(w, "  %s (shortened from %s)\n", t.Shown, t.Name)
		} else {
			fmt.Fprintf(w, "  %s\n", t.Shown)
		}
	}
}

// mcpInfo is a server in mcp list --json.
type mcpInfo struct {
	ID       string   `json:"id"`
	Source   string   `json:"source,omitempty"`
	Approval string   `json:"approval"`
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`
	URL      string   `json:"url,omitempty"`
	Command  []string `json:"command,omitempty"`
	SignIn   string   `json:"sign_in"`
	Notes    string   `json:"notes,omitempty"`
}

// mcpInfos are servers with their sign-in state.
func mcpInfos(servers []catalog.Server) []mcpInfo {
	out := []mcpInfo{}
	for _, s := range servers {
		kind := "remote"
		if s.Local() {
			kind = "local"
		}
		out = append(out, mcpInfo{ID: s.ID, Name: s.Name, Source: s.Source, Approval: approvalState(s.Server), Kind: kind, URL: s.URL, Command: s.Command, SignIn: signIn(s.Server), Notes: s.Notes})
	}
	return out
}

// keyLocation is where the key of the credentials is: "keychain", the key
// file's path, or "" when nothing is stored yet.
func keyLocation() string {
	switch loc := creds.Open().KeyLocation(); loc {
	case "the OS keychain":
		return "keychain"
	default:
		return loc
	}
}

// keyNote says where the key of the credentials is, with the warning for
// a key file.
func keyNote() string {
	switch loc := keyLocation(); loc {
	case "":
		return "none stored yet"
	case "keychain":
		return "encrypted, the key in the OS keychain"
	default:
		return "encrypted, the key in " + paths.Tilde(loc) + " (no OS keychain was usable: any process of yours can read the credentials)"
	}
}

// signIn is a server's sign-in state, from local files only.
func signIn(s upstream.Server) string {
	switch {
	case s.Local() && len(s.SecretEnv) == 0:
		return "none needed"
	}
	st, err := creds.Open().State(s)
	return signInText(s, st, err)
}

// signInText is the sign-in state of s, from its state file st or the
// error of reading it.
func signInText(s upstream.Server, st creds.State, err error) string {
	switch {
	case s.Local() && len(s.SecretEnv) == 0:
		return "none needed"
	case err != nil:
		return "sign-in state unknown: " + err.Error()
	case s.Local() && st.SignedIn:
		return "secret values set"
	case s.Local():
		return "secret values not set"
	case st.NeedsLogin:
		return "needs sign-in: " + st.Reason
	case st.SignedIn && st.Issuer != "":
		return "signed in with " + st.Issuer
	case st.SignedIn:
		return "secret values set"
	}
	return "not signed in"
}

func (a *app) mcpListCmd() *cobra.Command {
	var asJSON bool
	c := &cobra.Command{
		Use:     "list",
		Short:   "List the MCP servers, with their sign-in state",
		Example: "  ctxtra mcp list\n  ctxtra mcp list --json",
		Args:    noArgs,
		RunE: a.run(func(*cobra.Command, []string) error {
			env := loadEnv()
			servers, merrs := env.Catalog.AllServers()
			out := mcpInfos(servers)
			problems := errorTexts(env.Errors)
			problems = append(problems, errorTexts(merrs)...)
			if asJSON {
				writeJSON(a.Out, out, diagnostics("error", problems))
				if len(problems) > 0 {
					return exitCode(1)
				}
				return nil
			}
			if len(out) == 0 {
				fmt.Fprintf(a.Out, "no MCP servers in %s\n", paths.Tilde(env.Path))
			}
			for _, s := range out {
				fmt.Fprintf(a.Out, "%s  %s, %s", s.ID, s.Kind, term.Sanitize(s.SignIn))
				if s.Source != "" {
					fmt.Fprintf(a.Out, ", %s", s.Approval)
				}
				fmt.Fprintln(a.Out)
			}
			if len(out) > 0 {
				fmt.Fprintf(a.Out, "credentials: %s\n", keyNote())
			}
			for _, p := range problems {
				fmt.Fprintf(a.Out, "ERROR: %s\n", p)
			}
			if len(problems) > 0 {
				return exitCode(1)
			}
			return nil
		}),
	}
	c.Flags().BoolVar(&asJSON, "json", false, "print JSON")
	return c
}

func (a *app) mcpShowCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "show NAME",
		Short: "Connect to an MCP server and list the tools sessions see",
		Long: `Start or connect to the server, and list its tools with the names that sessions
see. A local server runs in the current folder, with its stderr on yours, to
debug it: an agent that runs this command sees that output too.`,
		Example: `  ctxtra mcp show pg`,
		Args:    exactly("NAME"),
		RunE: a.run(func(_ *cobra.Command, args []string) error {
			env := loadEnv()
			found, ok := env.Catalog.Server(args[0])
			if !ok {
				fmt.Fprintf(a.Err, "ctxtra mcp show: no MCP server %q in %s or the manifests of its sources\n", args[0], paths.Tilde(paths.ConfigPath()))
				return exitCode(1)
			}
			s := found.Server
			fmt.Fprintf(a.Out, "%s: %s\n", s.ID, describeServer(s))
			if s.Notes != "" {
				fmt.Fprintf(a.Out, "notes: %s\n", term.Sanitize(s.Notes))
			}
			wd, _ := os.Getwd()
			tools, err := serverTools(s, wd, true)
			if err != nil {
				fmt.Fprintf(a.Err, "ctxtra mcp show: %s: %v\n", s.ID, err)
				return exitCode(1)
			}
			printTools(a.Out, tools)
			return nil
		}),
	}
}

func (a *app) mcpRemoveCmd() *cobra.Command {
	var dryRun bool
	c := &cobra.Command{
		Use:     "remove NAME",
		Short:   "Remove an MCP server from the config, with its credentials",
		Example: `  ctxtra mcp remove pg`,
		Args:    exactly("NAME"),
		RunE: a.run(func(_ *cobra.Command, args []string) error {
			name := args[0]
			s := newSources(a.IO)
			if strings.Contains(name, ":") {
				if err := a.removeMCPLeftover(name, dryRun); err != nil {
					return exitCode(s.fail("mcp remove", err))
				}
				return nil
			}
			change := func(ed *config.Editor) error { return ed.Remove(config.MCPServers, name) }
			// Its credentials go with it, also when its definition was
			// broken: after the config is written, under its lock, so a
			// later add of the same name keeps its own.
			deleteCreds := func(write func() error) error {
				if err := write(); err != nil {
					return err
				}
				if err := creds.Open().Delete(upstream.Server{ID: name, Name: name}); err != nil {
					return fmt.Errorf("removed it from the config, but couldn't delete its credentials: %w", err)
				}
				return nil
			}
			var err error
			if dryRun {
				var data []byte
				if data, err = readConfig(s.file); err == nil {
					var ed *config.Editor
					if ed, err = config.NewEditor(data); err == nil {
						err = change(ed)
					}
				}
			} else {
				err = s.writeCommit(func(tx *edit.Tx) error { return change(tx.Config) }, deleteCreds)
			}
			if err != nil {
				return exitCode(s.fail("mcp remove", err))
			}
			verb := "removed"
			if dryRun {
				verb = "would remove"
			}
			fmt.Fprintf(a.Out, "%s the MCP server %s from %s\n", verb, name, paths.Tilde(s.file))
			for _, b := range loadEnv().Config.Bindings {
				if slices.ContainsFunc(b.MCPServers, func(e config.Entry) bool { return !e.InSource && e.Value == name }) {
					fmt.Fprintf(a.Err, "warning: the binding %s names %s, which is unknown now\n", b.Name, name)
				}
			}
			if dryRun {
				fmt.Fprintln(a.Out, "nothing changed (--dry-run)")
			}
			return nil
		}),
	}
	c.Flags().BoolVar(&dryRun, "dry-run", false, "show the change; change nothing")
	return c
}
