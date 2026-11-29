package cli

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/ctxtra/ctxtra/internal/testenv"
)

// jsonRuns are the args of each command with --json, run on the config of
// TestJSONConventions; HOME is the test's home folder.
var jsonRuns = map[string][]string{
	"ctxtra binding list":           {"binding", "list", "--json"},
	"ctxtra collection list":        {"collection", "list", "--json"},
	"ctxtra context explain":        {"context", "explain", "HOME", "--json"},
	"ctxtra context files":          {"context", "files", "HOME", "--json"},
	"ctxtra doctor":                 {"doctor", "HOME", "--json"},
	"ctxtra mcp list":               {"mcp", "list", "--json"},
	"ctxtra profile list":           {"profile", "list", "--json"},
	"ctxtra repo-set list":          {"repo-set", "list", "--json"},
	"ctxtra skill list":             {"skill", "list", "--json"},
	"ctxtra source list":            {"source", "list", "--json"},
	"ctxtra source show":            {"source", "show", "team", "--json"},
	"ctxtra source skills":          {"source", "skills", "team", "--json"},
	"ctxtra source update":          {"source", "update", "--dry-run", "--json"},
	"ctxtra source validate":        {"source", "validate", "HOME/team", "--json"},
	"ctxtra source skills (failed)": {"source", "skills", "gone", "--json"},
}

// Every command with --json follows the rules of its output that a test
// can check (docs/spec.md, CLI conventions): one object of schema_version,
// data and diagnostics; snake_case keys; a number's key ends in _cnt; no
// error or warning fields in data. A new command with --json fails here
// until jsonRuns runs it.
func TestJSONConventions(t *testing.T) {
	h := testenv.Home(t)
	testenv.Write(t, filepath.Join(h, "a.md"), "A")
	testenv.Write(t, filepath.Join(h, "team/ctxtra-source.yaml"), "schema: ctxtra/source/v1\ncollections:\n  base:\n    instructions: [a.md]\n")
	testenv.Write(t, filepath.Join(h, "team/a.md"), "A")
	testenv.Write(t, filepath.Join(h, "team/skills/deploy/SKILL.md"), "---\nname: deploy\ndescription: d\n---\n")
	testenv.Write(t, filepath.Join(h, "team/.claude/skills/deploy/SKILL.md"), "---\nname: deploy\ndescription: d\n---\n")
	testenv.Write(t, filepath.Join(h, "team/skills/broken/SKILL.md"), "no frontmatter")
	testenv.Config(t, h, `schema: ctxtra/config/v1
check-releases: false
mcp-servers:
  docs: {url: https://example.com/mcp}
collections:
  base: {instructions: [~/a.md]}
repo-sets:
  web: [github.com/acme/web]
bindings:
  - name: all
    instructions: [~/a.md, ~/gone.md]
    collections: [base]
    mcp-servers: [docs]
  - name: ops
    profiles: [ops]
    instructions: [~/a.md]
`)
	if code, out, errOut := run("source", "add", "--dir", filepath.Join(h, "team"), "--name", "team"); code != 0 {
		t.Fatalf("source add: %d\n%s%s", code, out, errOut)
	}
	if code, out, errOut := run("binding", "add", "team", "--skill", "team:deploy"); code != 0 {
		t.Fatalf("binding add: %d\n%s%s", code, out, errOut)
	}

	var covered []string
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		if c.Flags().Lookup("json") != nil {
			covered = append(covered, c.CommandPath())
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk((&app{}).root())
	for _, path := range covered {
		if _, ok := jsonRuns[path]; !ok {
			t.Errorf("%s has --json: add it to jsonRuns", path)
		}
	}

	for name, args := range jsonRuns {
		args = slices.Clone(args)
		for i, a := range args {
			args[i] = strings.Replace(a, "HOME", h, 1)
		}
		_, out, _ := run(args...)
		var doc map[string]any
		if err := json.Unmarshal([]byte(out), &doc); err != nil {
			t.Errorf("%s: not one JSON object: %v\n%s", name, err, out)
			continue
		}
		if keys := slices.Sorted(maps.Keys(doc)); !slices.Equal(keys, []string{"data", "diagnostics", "schema_version"}) {
			t.Errorf("%s: top-level keys %q", name, keys)
		}
		for _, p := range jsonProblems(doc["data"], "data") {
			t.Errorf("%s: %s", name, p)
		}
	}
}

var snakeCase = regexp.MustCompile(`^[a-z][a-z0-9]*(_[a-z0-9]+)*$`)

// notCounts are the numbers that count nothing: a line in the config, and
// a limit named as its config key.
var notCounts = []string{"line", "max_ctx_chars"}

// jsonProblems are where v, at path, breaks the rules of data.
func jsonProblems(v any, path string) []string {
	var out []string
	switch v := v.(type) {
	case map[string]any:
		for k, x := range v {
			at := path + "." + k
			switch {
			case k == "last_hook_runs":
				// The hook log's own records, as the log keeps them.
				continue
			case !snakeCase.MatchString(k):
				out = append(out, at+": not snake_case")
			case k == "error" || k == "errors" || k == "warnings":
				out = append(out, at+": a problem belongs in diagnostics")
			}
			if _, isNum := x.(float64); isNum && !strings.HasSuffix(k, "_cnt") && !slices.Contains(notCounts, k) {
				out = append(out, at+": a count ends in _cnt")
			}
			out = append(out, jsonProblems(x, at)...)
		}
	case []any:
		for _, x := range v {
			out = append(out, jsonProblems(x, path+"[]")...)
		}
	}
	return out
}
