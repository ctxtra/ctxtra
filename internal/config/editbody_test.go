package config

import (
	"strings"
	"testing"
)

const bodyConfig = `schema: ctxtra/config/v1
bindings:
  # Above it.
  - name: go   # the name
    # Where.
    location: {dirs: [~/go]}   # folders

    instructions:
      - ~/a.md # first
  -   agents: [codex]
      name: late
      instructions: [~/b.md]
  - {name: flow, instructions: [~/c.md]}
  - name: tail
    instructions: [~/d.md]
`

func TestBindingBody(t *testing.T) {
	for name, want := range map[string]string{
		"go":   "# Where.\nlocation: {dirs: [~/go]}   # folders\n\ninstructions:\n  - ~/a.md # first\n",
		"late": "agents: [codex]\ninstructions: [~/b.md]\n",
		"flow": "instructions: [~/c.md]\n",
		"tail": "instructions: [~/d.md]\n",
	} {
		for _, eol := range []string{"\n", "\r\n"} {
			e, err := NewEditor([]byte(strings.ReplaceAll(bodyConfig, "\n", eol)))
			if err != nil {
				t.Fatal(err)
			}
			if got, err := e.BindingBody(name); err != nil || got != want {
				t.Errorf("%s: %v\n%q\nwant\n%q", name, err, got, want)
			}
		}
	}
}

// The new text is written as typed, under the name; the rest of the file
// stays.
func TestReplaceBindingBody(t *testing.T) {
	goOld := bodyConfig[strings.Index(bodyConfig, "    # Where."):strings.Index(bodyConfig, "  -   agents")]
	lateOld := bodyConfig[strings.Index(bodyConfig, "  -   agents"):strings.Index(bodyConfig, "  - {name")]
	for _, tc := range []struct{ name, binding, body, old, new string }{
		{"as typed", "go", "instructions: [ ~/x.md ]  # mine\n\n# Who.\nagents:\n- codex\n", goOld,
			"    instructions: [ ~/x.md ]  # mine\n\n    # Who.\n    agents:\n    - codex\n"},
		{"only a comment", "go", "# New.\nlocation: {dirs: [~/go]}   # folders\n\ninstructions:\n  - ~/a.md # first\n", "# Where.", "# New."},
		{"no last line break, CRLF", "go", "agents: [codex]\r\ninstructions: [~/x.md]", goOld, "    agents: [codex]\n    instructions: [~/x.md]\n"},
		{"indented", "go", "  # c\n  instructions: [~/x.md]\n", goOld, "    # c\n    instructions: [~/x.md]\n"},
		{"name not first", "late", "instructions: [~/x.md]\n", lateOld, "  -   name: late\n      instructions: [~/x.md]\n"},
		{"flow binding", "flow", "instructions: [~/x.md] # c\n", "  - {name: flow, instructions: [~/c.md]}\n", "  - name: flow\n    instructions: [~/x.md] # c\n"},
		{"block text", "tail", "instructions:\n  - |-\n    ~/x.md\n", "    instructions: [~/d.md]\n", "    instructions:\n      - |-\n        ~/x.md\n"},
	} {
		for _, eol := range []string{"\n", "\r\n"} {
			t.Run(tc.name, func(t *testing.T) {
				e, err := NewEditor([]byte(strings.ReplaceAll(bodyConfig, "\n", eol)))
				if err != nil {
					t.Fatal(err)
				}
				if err := e.ReplaceBindingBody(tc.binding, tc.body); err != nil {
					t.Fatal(err)
				}
				want := strings.ReplaceAll(strings.Replace(bodyConfig, tc.old, tc.new, 1), "\n", eol)
				if got := string(e.Bytes()); got != want {
					t.Errorf("got\n%q\nwant\n%q", got, want)
				}
			})
		}
	}
}

func TestReplaceBindingBodyRefuses(t *testing.T) {
	for body, want := range map[string]string{
		"":                             "the entry is empty",
		"name: x\nagents: [codex]\n":   "not as a name key",
		"{agents: [codex]} # keep\n":   "block style",
		"agents: [codex]\r# c\r":       "carriage return",
		"- a\n":                        "must be a map",
		"instructions: [~/a.md\n":      "line",
		"agents: [a]\nagents: [b]\n":   "agents",
		"agents: [a]\n---\nskills: []": "document",
	} {
		e, _ := NewEditor([]byte(bodyConfig))
		if err := e.ReplaceBindingBody("go", body); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: error %v, want %q", body, err, want)
		}
		if e.Changed() {
			t.Errorf("%q changed the config", body)
		}
	}
}

// A name that isn't whole on a line of its own is taken out of the YAML.
func TestBindingBodyOddNames(t *testing.T) {
	for _, binding := range []string{
		"  - instructions: [~/me.md]\u0085    name: me\n",
		"  - name: \"m\\\n      e\"\n    instructions: [~/me.md]\n",
		"  - name: |-\n      me\n    instructions: [~/me.md]\n",
		"  - ? name\n    : me\n    instructions: [~/me.md]\n",
	} {
		e, err := NewEditor([]byte("schema: ctxtra/config/v1\nbindings:\n" + binding))
		if err != nil {
			t.Fatalf("%q: %v", binding, err)
		}
		if got, err := e.BindingBody("me"); err != nil || got != "instructions: [~/me.md]\n" {
			t.Errorf("%q: body %q, %v", binding, got, err)
			continue
		}
		if err := e.ReplaceBindingBody("me", "agents: [codex]\n"); err != nil {
			t.Errorf("%q: %v", binding, err)
		} else if got := string(e.Bytes()); !strings.HasSuffix(got, "bindings:\n  - name: me\n    agents: [codex]\n") {
			t.Errorf("%q: config\n%s", binding, got)
		}
	}
}
