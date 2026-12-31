package cli

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zalando/go-keyring"

	"github.com/ctxtra/ctxtra/internal/mcp/creds"
	"github.com/ctxtra/ctxtra/internal/mcp/upstream"
	"github.com/ctxtra/ctxtra/internal/testenv"
)

// inputHook runs before the first read, which is when mcp add asks for the
// first secret value.
type inputHook struct {
	before func()
	*strings.Reader
}

func (r *inputHook) Read(p []byte) (int, error) {
	if r.before != nil {
		r.before()
		r.before = nil
	}
	return r.Reader.Read(p)
}

func credentialFiles(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(openStore().Dir, "credentials", "*.age"))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestMCPAddFailureWritesNothing(t *testing.T) {
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	for _, c := range []struct {
		name, url string
		command   []string
		o         mcpAddOptions
		input     string
		want      string
	}{
		{name: "env without a value", command: []string{"absent-mcp"}, o: mcpAddOptions{env: []string{"TEAM"}},
			want: `ctxtra mcp add: --env "TEAM": expected NAME=VALUE`},
		{name: "header without a name", url: gone.URL, o: mcpAddOptions{headers: []string{"=x"}},
			want: `ctxtra mcp add: --header "=x": expected NAME=VALUE`},
		{name: "a server that sessions would leave out", url: "ftp://example.com",
			want: "ctxtra mcp add: the server would be left out; nothing changed:\n  "},
		{name: "unreachable, after the secret prompt", url: gone.URL, o: mcpAddOptions{secretHeaders: []string{"X-Api-Key"}, interactive: true}, input: "value\n",
			want: "; to add it anyway, add --no-login"},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := testenv.Home(t)
			keyring.MockInit()
			const config = "schema: ctxtra/config/v1\n"
			file := testenv.Config(t, h, config)
			var out, errOut bytes.Buffer
			n := mcpAdd(IO{In: strings.NewReader(c.input), Out: &out, Err: &errOut}, "web", c.url, c.command, c.o)
			if n != 1 || out.Len() > 0 || !strings.Contains(errOut.String(), c.want) {
				t.Errorf("exit %d\n%s%s", n, &out, &errOut)
			}
			if b, _ := os.ReadFile(file); string(b) != config {
				t.Errorf("the config changed:\n%s", b)
			}
			if files := credentialFiles(t); len(files) > 0 {
				t.Errorf("credentials were stored: %v", files)
			}
		})
	}
}

func TestMCPAddTwiceChangesNothing(t *testing.T) {
	h := testenv.Home(t)
	keyring.MockInit()
	const config = "schema: ctxtra/config/v1\nmcp-servers:\n  web:\n    url: https://example.com/mcp\n"
	file := testenv.Config(t, h, config)
	code, out, errOut := run("mcp", "add", "web", "https://example.com/mcp")
	if code != 0 || out != "the MCP server web is in the config already\n" || errOut != "" {
		t.Errorf("exit %d\n%s%s", code, out, errOut)
	}
	if b, _ := os.ReadFile(file); string(b) != config {
		t.Errorf("the config changed:\n%s", b)
	}
}

// The config is checked again under its lock: another command can write it
// while add waits for a secret value.
func TestMCPAddConfigChangedDuringPrompt(t *testing.T) {
	h := testenv.Home(t)
	keyring.MockInit()
	file := testenv.Config(t, h, "schema: ctxtra/config/v1\n")
	const other = "schema: ctxtra/config/v1\nmcp-servers:\n  web:\n    url: https://other.example/mcp\n"
	in := &inputHook{func() { testenv.Write(t, file, other) }, strings.NewReader("value\n")}
	var out, errOut bytes.Buffer
	n := mcpAdd(IO{In: in, Out: &out, Err: &errOut}, "web", "https://example.com/mcp", nil, mcpAddOptions{noLogin: true, secretHeaders: []string{"X-Api-Key"}})
	if n != 1 || out.Len() > 0 || !strings.Contains(errOut.String(), "named web already exists") {
		t.Errorf("exit %d\n%s%s", n, &out, &errOut)
	}
	if b, _ := os.ReadFile(file); string(b) != other {
		t.Errorf("the other change was lost:\n%s", b)
	}
	if files := credentialFiles(t); len(files) > 0 {
		t.Errorf("credentials were stored: %v", files)
	}
}

// A sign-in that fails keeps the server and its secret values, and still
// says what to do next.
func TestMCPAddKeepsServerWhenSignInFails(t *testing.T) {
	h := testenv.Home(t)
	keyring.MockInit()
	file := testenv.Config(t, h, "schema: ctxtra/config/v1\n")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/mcp" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("WWW-Authenticate", "Bearer")
		w.WriteHeader(http.StatusUnauthorized)
	}))
	t.Cleanup(server.Close)
	t.Setenv("BROWSER", "/usr/bin/false")
	url := server.URL + "/mcp"
	var out, errOut bytes.Buffer
	n := mcpAdd(IO{In: strings.NewReader("value\n"), Out: &out, Err: &errOut}, "web", url, nil,
		mcpAddOptions{secretHeaders: []string{"X-Api-Key"}, interactive: true})
	if n != 0 || !strings.Contains(errOut.String(), "ctxtra mcp add: the sign-in failed: ") ||
		!strings.Contains(errOut.String(), "\nThe server is added; sign in with ctxtra mcp login web\n") {
		t.Errorf("exit %d\n%s", n, &errOut)
	}
	added := strings.Index(out.String(), "added the MCP server web to ")
	stored := strings.Index(out.String(), "stored its secret values, encrypted, in ")
	next := strings.Index(out.String(), "\nNext: bind it to folders")
	if added < 0 || stored < added || next < stored || strings.Contains(out.String(), "tools") {
		t.Errorf("output:\n%s", &out)
	}
	if b, _ := os.ReadFile(file); !strings.Contains(string(b), url) {
		t.Errorf("the server is not in the config:\n%s", b)
	}
	_, headers, err := openStore().Secrets(upstream.Server{ID: "web", Name: "web", URL: url, SecretHeaders: []string{"X-Api-Key"}})
	if err != nil || headers["X-Api-Key"] != "value" {
		t.Errorf("secret values: %v, %v", headers, err)
	}
}

func TestMCPAddKeepsRegistrationWithoutSecrets(t *testing.T) {
	h := testenv.Home(t)
	keyring.MockInit()
	testenv.Config(t, h, "schema: ctxtra/config/v1\n")
	srv := upstream.Server{ID: "shared", Name: "shared", URL: "https://example.com/mcp"}
	store := openStore()
	if _, err := store.EnsureKey(); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Update(srv, true, func(r *creds.Record) error {
		r.Client = creds.Client{ID: "app", Registered: true}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	code, out, errOut := run("mcp", "add", "shared", srv.URL, "--no-login")
	if code != 0 || !strings.Contains(out, "retained the shared registration of shared; no access token or secret values are stored.") {
		t.Errorf("exit %d\n%s%s", code, out, errOut)
	}
}
