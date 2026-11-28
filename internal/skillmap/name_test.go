package skillmap

import (
	"strings"
	"testing"
)

func TestName(t *testing.T) {
	for in, want := range map[string]string{
		"deploy":                      "deploy",
		"My Skill":                    "my-skill",
		"snake_case_name":             "snake-case-name",
		"a  -  b":                     "a-b",
		"--lead-and-trail--":          "lead-and-trail",
		"a--b---c":                    "a-b-c",
		"v1.2 release!":               "v12-release",
		"a.-b":                        "a-b",
		"Ünïcödé":                     "ncd",
		"tab\tand\nnewline":           "tab-and-newline",
		"__":                          "",
		"!!!":                         "",
		"":                            "",
		"vercel-react-best-practices": "vercel-react-best-practices",
	} {
		if got := Name(in); got != want {
			t.Errorf("Name(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestNameProblem(t *testing.T) {
	if nameProblem("") == "" {
		t.Error("an empty name is allowed")
	}
	if nameProblem(strings.Repeat("a", 64)) != "" {
		t.Error("a 64-character name is refused")
	}
	if nameProblem(strings.Repeat("a", 65)) == "" {
		t.Error("a 65-character name is allowed")
	}
}

func TestNameSpaces(t *testing.T) {
	// The white space of JavaScript's \s, which the skills CLI uses.
	for _, r := range []rune{0xA0, 0x2003, 0x3000, 0xFEFF, 0x2028} {
		if got := Name("a" + string(r) + "b"); got != "a-b" {
			t.Errorf("U+%04X: %q", r, got)
		}
	}
	if got := Name("a" + string(rune(0x85)) + "b"); got != "ab" {
		t.Errorf("U+0085: %q", got)
	}
}
