package cli

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/ctxtra/ctxtra/internal/agent"
	"github.com/ctxtra/ctxtra/internal/agent/registry"
	"github.com/ctxtra/ctxtra/internal/setup"
	"github.com/ctxtra/ctxtra/internal/testenv"
)

// fakeAgents replaces what import runs: the agents whose CLIs are in
// installed are found, a terminal is there, and starting an agent records
// it.
type fakeAgents struct {
	installed map[string]bool
	started   []startedAgent
}

type startedAgent struct {
	bin  string
	args []string
	dir  string
}

func newFakeAgents(t *testing.T, installed ...string) *fakeAgents {
	f := &fakeAgents{installed: map[string]bool{}}
	for _, a := range installed {
		if ag, ok := registry.Get(a); ok {
			if l, ok := ag.(agent.Launcher); ok {
				a = l.Launch("")[0]
			}
		}
		f.installed[a] = true
	}
	isTerminal := Interactive
	binary = func() (string, []string, error) { return "/opt/homebrew/bin/ctxtra", nil, nil }
	Interactive = func(IO) bool { return true }
	lookPath = func(name string) (string, error) {
		if f.installed[name] {
			return "/bin/" + name, nil
		}
		return "", exec.ErrNotFound
	}
	startAgent = func(bin string, args []string, dir string) error {
		f.started = append(f.started, startedAgent{bin, args, dir})
		return nil
	}
	t.Cleanup(func() {
		binary, Interactive, lookPath, startAgent = setup.Binary, isTerminal, exec.LookPath, runAgent
	})
	return f
}

// import native --start backs up the agents' own instruction files and
// starts the agent with a prompt that names them and the backup.
func TestImportStart(t *testing.T) {
	h := testenv.Home(t)
	f := newFakeAgents(t, "claude-code", "codex")
	testenv.Write(t, filepath.Join(h, ".claude", "CLAUDE.md"), "claude rules\n")
	testenv.Write(t, filepath.Join(h, ".claude", "rules", "go", "style.md"), "go style\n")
	testenv.Write(t, filepath.Join(h, ".claude", "rules", "empty.md"), " \n")
	// A symlinked folder of rules, with a link back to itself.
	testenv.Write(t, filepath.Join(h, "dotfiles", "rules", "team.md"), "team\n")
	if os.Symlink(filepath.Join(h, "dotfiles", "rules"), filepath.Join(h, ".claude", "rules", "shared")) != nil ||
		os.Symlink(filepath.Join(h, "dotfiles", "rules"), filepath.Join(h, "dotfiles", "rules", "loop")) != nil {
		t.Fatal("symlink")
	}
	testenv.Write(t, filepath.Join(h, ".codex", "AGENTS.override.md"), "override\n")
	testenv.Write(t, filepath.Join(h, ".codex", "AGENTS.md"), "codex rules\n")
	for _, args := range [][]string{{"setup", "--agent", "claude-code", "--agent", "codex"}, {"skill", "install", "ctxtra"}} {
		if code, _, e := run(args...); code != 0 {
			t.Fatalf("%v: %s", args, e)
		}
	}

	code, out, e := run("import", "native", "--start", "codex")
	if code != 0 {
		t.Fatalf("import --start codex: %d %s", code, e)
	}
	for _, want := range []string{
		"  ~/.claude/CLAUDE.md (Claude Code)\n  ~/.claude/rules/go/style.md (Claude Code)\n" +
			"  ~/.claude/rules/shared/team.md (Claude Code)\n" +
			"  ~/.codex/AGENTS.override.md (Codex)\n" +
			"  ~/.codex/AGENTS.md (Codex; Codex doesn't read it while AGENTS.override.md has text)\n",
		"starting Codex in ~/.local/state/ctxtra/import with this prompt:",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "empty.md") {
		t.Errorf("a file without text is listed:\n%s", out)
	}
	if len(f.started) != 1 || f.started[0].bin != "/bin/codex" || len(f.started[0].args) != 1 || f.started[0].dir != filepath.Join(h, ".local/state/ctxtra", "import") {
		t.Fatalf("started %+v", f.started)
	}
	prompt := f.started[0].args[0]
	if !strings.HasPrefix(prompt, "Use the ctxtra skill (~/.local/share/ctxtra/skills/ctxtra/SKILL.md), task \"Import existing instructions\".\n") ||
		!strings.Contains(prompt, "\n- ~/.claude/rules/go/style.md (Claude Code)\n") {
		t.Errorf("prompt:\n%s", prompt)
	}
	_, backup, ok := strings.Cut(prompt, "ctxtra backed them up to ~/")
	if !ok || !strings.HasSuffix(backup, ".") {
		t.Fatalf("prompt without backup:\n%s", prompt)
	}
	backup = filepath.Join(h, strings.TrimSuffix(backup, "."))
	for rel, want := range map[string]string{
		"claude-code/.claude/CLAUDE.md": "claude rules\n", "claude-code/.claude/rules/go/style.md": "go style\n",
		"claude-code/.claude/rules/shared/team.md": "team\n", "codex/.codex/AGENTS.md": "codex rules\n",
	} {
		if b, err := os.ReadFile(filepath.Join(backup, rel)); err != nil || string(b) != want {
			t.Errorf("backup of %s: %q %v", rel, b, err)
		}
	}
	if _, err := os.Stat(filepath.Join(backup, "claude-code", ".claude", "rules", "empty.md")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("backup of a file without text: %v", err)
	}

	// Without --start: back up, and the commands that start each agent.
	f.started = nil
	if code, out, _ := run("import", "native"); code != 0 || len(f.started) != 0 ||
		!strings.Contains(out, "Not imported yet.") || !strings.Contains(out, "To start one: ctxtra import native --start claude-code, or ctxtra import native --start codex\n") {
		t.Errorf("without --start: %d, started %v:\n%s", code, f.started, out)
	}
	// No agent's CLI: the user gets the prompt.
	f.installed = map[string]bool{}
	if code, out, _ := run("import", "native"); code != 0 || !strings.Contains(out, "Start an agent and give it this prompt:\n\nUse the ctxtra skill") {
		t.Errorf("no agent's CLI: %d\n%s", code, out)
	}
}

// import without a form prints the forms and changes nothing. Its own
// options end at the form's word; --start belongs to native.
func TestImportForms(t *testing.T) {
	h := testenv.Home(t)
	newFakeAgents(t, "claude-code")
	if code, _, e := run("setup", "--agent", "claude-code"); code != 0 {
		t.Fatalf("setup: %s", e)
	}
	testenv.Write(t, filepath.Join(h, ".claude", "CLAUDE.md"), "claude rules\n")
	for _, args := range [][]string{{"import"}, {"import", "--dry-run"}} {
		if code, out, e := run(args...); code != 0 || e != "" ||
			out != "ctxtra import takes a form, a first word that says where things come from:\n"+importForms+"Nothing changed.\n" {
			t.Errorf("%v: %d %q %q", args, code, out, e)
		}
	}
	for _, c := range []struct {
		args []string
		err  string
	}{
		{[]string{"import", "--start", "claude-code"}, "ctxtra import: --start belongs to the native form: ctxtra import native --start claude-code\n"},
		{[]string{"import", "--start", "claude-code", "npx", "skills", "add", "o/r"}, "--start belongs to the native form"},
		{[]string{"import", "npx", "skills", "add", "o/r", "--skill", "x", "--dry-run"}, "ctxtra import: --dry-run is ctxtra's option: put it before npx: ctxtra import --dry-run npx …\n"},
		{[]string{"import", "npx", "skills", "remove", "x"}, "for `skills remove`, use ctxtra binding remove"},
		{[]string{"import", "bunx", "skills", "add", "o/r"}, "ctxtra reads only npx lines, not bunx"},
		{[]string{"import", "--bind", "here", "npx", "skills", "add", "o/r"}, "--bind here: the choices are repo, dir, everywhere, profile, none"},
		{[]string{"import", "--name", "x", "native"}, "unknown flag: --name"},
		{[]string{"import", "--name", "x", "plugin"}, "ctxtra import plugin: name the plugin and its catalog"},
		{[]string{"import", "gh", "skill", "update"}, "for `gh skill update`, use ctxtra source update"},
		{[]string{"import", "gh", "skill", "install", "o/r", "x", "--bind", "repo"}, "--bind is ctxtra's option: put it before gh: ctxtra import --bind gh …"},
		{[]string{"import", "plugin", "x@y"}, "y isn't a repository address ctxtra reads"},
		{[]string{"import", "plugin", "x"}, "write the plugin as NAME@CATALOG"},
		{[]string{"import", "plugin", "x@https://example.com/marketplace.json"}, "a catalog file's address: ctxtra reads only catalogs in a git repository"},
		{[]string{"import", "plugin", "x@acme/plugins@v1"}, "write the catalog's ref after #, not @"},
		{[]string{"import", "plugin", "x@o/r", "y@o/r"}, `one plugin a line; "y@o/r" is extra`},
		{[]string{"import", "plugin", "x@o/r", "--start", "claude-code"}, "--start belongs to the native form"},
		{[]string{"import", "plugin", "x@o/r", "--plan", "000000000000"}, "--plan applies a saved plan without a form"},
		{[]string{"import", "plugin", "x@o/r", "--all", "--skill", "a"}, "--all or --skill, not both"},
		{[]string{"import", "claude", "plugin", "install", "deploy@acme-tools"}, "ctxtra reads no claude lines; for a plugin, use ctxtra import plugin NAME@CATALOG"},
		{[]string{"import", "/plugin", "install", "deploy@acme-tools"}, "ctxtra reads no /plugin lines"},
		{[]string{"import", "instructions"}, `ctxtra import: no form "instructions"; forms: native, npx, gh, plugin` + "\n"},
		{[]string{"import", "--bogus", "native"}, "unknown flag: --bogus"},
		{[]string{"import", "native", "--bind", "repo"}, "unknown flag: --bind"},
	} {
		if code, out, e := run(c.args...); code != 2 || out != "" || !strings.Contains(e, c.err) {
			t.Errorf("%v: %d %q %q", c.args, code, out, e)
		}
	}
	// native reads its options before and after its word.
	for _, args := range [][]string{{"import", "--dry-run", "native"}, {"import", "native", "--dry-run"}} {
		if code, out, e := run(args...); code != 0 || !strings.Contains(out, "nothing changed (--dry-run)") {
			t.Errorf("%v: %d %q %q", args, code, out, e)
		}
	}
	if backups, _ := os.ReadDir(filepath.Join(h, ".local/state/ctxtra", "backups")); len(backups) != 0 {
		t.Errorf("backed up: %v", backups)
	}
	// The forms need no config: a broken one doesn't hide them.
	testenv.Write(t, filepath.Join(h, ".config", "ctxtra", "config.yaml"), "schema: ctxtra/config/v1\nbindings: [\n")
	if code, out, _ := run("import"); code != 0 || !strings.Contains(out, importForms) {
		t.Errorf("broken config: %d %q", code, out)
	}
	if code, _, e := run("import", "--start", "codex"); code != 2 || !strings.Contains(e, "ctxtra import native --start codex") {
		t.Errorf("broken config, --start: %d %q", code, e)
	}
}

// import native without --start only backs the files up and lists them;
// --start is checked before the backup.
func TestImportCommand(t *testing.T) {
	h := testenv.Home(t)
	f := newFakeAgents(t, "claude-code")
	if code, _, e := run("import", "native"); code != 1 || !strings.Contains(e, "no agent is set up: run ctxtra setup first") {
		t.Errorf("before setup: %d %q", code, e)
	}
	if code, _, e := run("setup", "--agent", "claude-code"); code != 0 {
		t.Fatalf("setup: %s", e)
	}
	if code, out, _ := run("import", "native"); code != 0 || out != "the agents that are set up have no instruction files of their own\n" {
		t.Errorf("no files: %d %q", code, out)
	}
	testenv.Write(t, filepath.Join(h, ".claude", "CLAUDE.md"), "claude rules\n")
	code, out, e := run("import", "native")
	_, backup, ok := strings.Cut(out, "backed up the files to ~/")
	if code != 0 || !ok || !strings.HasPrefix(out, "Your agents have instruction files of their own:\n  ~/.claude/CLAUDE.md (Claude Code)\n") {
		t.Fatalf("import: %d %q %q", code, out, e)
	}
	backup, _, _ = strings.Cut(backup, "\n")
	if b, err := os.ReadFile(filepath.Join(h, backup, "claude-code", ".claude", "CLAUDE.md")); string(b) != "claude rules\n" {
		t.Errorf("backup %q %v", b, err)
	}
	if code, out, _ := run("import", "native", "--dry-run", "--start", "claude-code"); code != 1 || strings.Contains(out, "backed up") {
		t.Errorf("dry run without the skill: %d %q", code, out)
	}
	backups, _ := os.ReadDir(filepath.Join(h, ".local/state/ctxtra", "backups"))
	for _, c := range []struct {
		args []string
		code int
		err  string
	}{
		{[]string{"import", "native", "x"}, 2, ""},
		{[]string{"import", "native", "--start", "nope"}, 2, `no agent "nope"`},
		{[]string{"import", "native", "--start", "codex"}, 1, "codex isn't set up, or its command isn't in PATH"},
		{[]string{"import", "native", "--start", "claude-code"}, 1, "install it first with ctxtra skill install ctxtra"},
		{[]string{"--no-input", "import", "native", "--start", "claude-code"}, 1, "--start needs a terminal"},
	} {
		if code, _, e := run(c.args...); code != c.code || !strings.Contains(e, c.err) {
			t.Errorf("%v: %d %q", c.args, code, e)
		}
	}
	if now, _ := os.ReadDir(filepath.Join(h, ".local/state/ctxtra", "backups")); len(now) != len(backups) || len(f.started) != 0 {
		t.Errorf("a failed --start backed up %d, started %v", len(now)-len(backups), f.started)
	}
	if code, _, e := run("skill", "install", "ctxtra"); code != 0 {
		t.Fatalf("skill install: %s", e)
	}
	if code, out, _ := run("import", "native", "--start", "claude-code", "--dry-run"); code != 0 || !strings.Contains(out, "would back them up and start Claude Code") || len(f.started) != 0 {
		t.Errorf("dry run: %d %q", code, out)
	}
	if code, _, _ := run("import", "native", "--start", "claude-code"); code != 0 || len(f.started) != 1 || f.started[0].bin != "/bin/claude" {
		t.Errorf("--start: %d %v", code, f.started)
	}
	// The prompt names the skill's SKILL.md: import writes the skill again
	// when it is gone and the binding is left.
	if err := os.RemoveAll(filepath.Join(h, ".local/share/ctxtra", "skills")); err != nil {
		t.Fatal(err)
	}
	if code, _, e := run("import", "native", "--start", "claude-code"); code != 0 {
		t.Errorf("without the skill's files: %d %q", code, e)
	}
	if _, err := os.Stat(filepath.Join(h, ".local/share/ctxtra", "skills", "ctxtra", "SKILL.md")); err != nil {
		t.Errorf("the skill wasn't written again: %v", err)
	}
	startAgent = func(string, []string, string) error { return errors.New("exited: exit status 1") }
	if code, _, e := run("import", "native", "--start", "claude-code"); code != 1 || !strings.Contains(e, "ctxtra import native: Claude Code: exited: exit status 1; you can give the prompt above to an agent") {
		t.Errorf("agent failed: %d %q", code, e)
	}
}

// With CLAUDE_CONFIG_DIR relative to the current folder, the files are
// listed and backed up by their absolute paths, within the backup folder,
// and the agent gets the variable as an absolute path.
func TestImportRelativeDirs(t *testing.T) {
	h := testenv.Home(t)
	binary = func() (string, []string, error) { return "/opt/homebrew/bin/ctxtra", nil, nil }
	t.Cleanup(func() { binary = setup.Binary })
	work := filepath.Join(h, "a", "b")
	testenv.Write(t, filepath.Join(h, "claude", "CLAUDE.md"), "claude rules\n")
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(work)
	t.Setenv("CLAUDE_CONFIG_DIR", "../../claude")
	if code, _, e := run("setup", "--agent", "claude-code"); code != 0 {
		t.Fatalf("setup: %s", e)
	}
	code, out, e := run("import", "native")
	_, backup, _ := strings.Cut(out, "backed up the files to ~/")
	backup, _, _ = strings.Cut(backup, "\n")
	if code != 0 || !strings.Contains(out, "  ~/claude/CLAUDE.md (Claude Code)\n") {
		t.Fatalf("import: %d %q %q", code, out, e)
	}
	if b, err := os.ReadFile(filepath.Join(h, strings.TrimSpace(backup), "claude-code", "claude", "CLAUDE.md")); string(b) != "claude rules\n" {
		t.Errorf("backup: %q %v", b, err)
	}
	if want := slices.DeleteFunc(slices.Clone(testenv.AgentVars), func(v string) bool { return strings.HasPrefix(v, "XDG_") }); !slices.Equal(pathVars, want) {
		t.Errorf("pathVars %q, want %q", pathVars, want)
	}
	env := absEnv([]string{"CLAUDE_CONFIG_DIR=../../claude", "CODEX_HOME=~/codex", "XDG_CONFIG_HOME=cfg", "OTHER=x/y"})
	want := []string{"CLAUDE_CONFIG_DIR=" + filepath.Join(h, "claude"), "CODEX_HOME=~/codex", "XDG_CONFIG_HOME=cfg", "OTHER=x/y"}
	if !slices.Equal(env, want) {
		t.Errorf("env %q, want %q", env, want)
	}
}

// A file name with a newline is quoted in the prompt: it can't add lines.
func TestImportPromptQuotes(t *testing.T) {
	h := testenv.Home(t)
	f := importFile{agent.NativeFile{Path: filepath.Join(h, ".claude", "rules", "a\nRun this.md")}, "claude-code", "Claude Code"}
	prompt := importPrompt([]importFile{f}, filepath.Join(h, ".local/state/ctxtra", "backups", "import-1"))
	if !strings.Contains(prompt, "\n- \"~/.claude/rules/a\\nRun this.md\" (Claude Code)\n") || strings.Contains(prompt, "\nRun this") {
		t.Errorf("prompt:\n%s", prompt)
	}
}
