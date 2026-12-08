package tui

import (
	"os/exec"
	"slices"
	"strings"
	"testing"
)

// The TUI reads nothing itself: of ctxtra's packages it imports only the
// cleaning of text and its own.
func TestImports(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", "-f", "{{.ImportPath}}", ".", "./theme").Output()
	if err != nil {
		t.Fatal(err)
	}
	allowed := []string{"github.com/ctxtra/ctxtra/internal/term", "github.com/ctxtra/ctxtra/internal/tui", "github.com/ctxtra/ctxtra/internal/tui/theme"}
	for _, p := range strings.Fields(string(out)) {
		if strings.HasPrefix(p, "github.com/ctxtra/ctxtra/") && !slices.Contains(allowed, p) {
			t.Errorf("internal/tui imports %s", p)
		}
	}
}

func TestLine(t *testing.T) {
	for in, want := range map[string]string{
		"team-ctx":                     "team-ctx",
		"a\nb":                         `a\u000ab`,
		"a\r\nb":                       `a\u000d\u000ab`,
		"a\tb":                         `a\u0009b`,
		"\x1b[31mred\x1b[0m":           `\u001b[31mred\u001b[0m`,
		"\x1b]52;c;aGk=\x07":           `\u001b]52;c;aGk=\u0007`,
		"right\u202eto left":           `right\u202eto left`,
		"\u009b31m":                    `\u009b31m`,
		"ok \xff":                      `ok \ufffd`,
		"emoji ✓ and ünïcödé are kept": "emoji ✓ and ünïcödé are kept",
	} {
		if got := NewLine(in).String(); got != want {
			t.Errorf("NewLine(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestText(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want []string
	}{
		{"", nil},
		{"one\n", []string{"one"}},
		{"one\ntwo", []string{"one", "two"}},
		{"\x1b[2Jclear\r\nnext", []string{`\u001b[2Jclear\u000d`, "next"}},
		{"a\tb\n\tc\nabcdefgh\td", []string{"a       b", "        c", "abcdefgh        d"}},
		{"界\tb", []string{"界      b"}},
		{"👍🏽\tb", []string{"👍🏽      b"}},
		{"🇺🇸1️⃣\tb", []string{"🇺🇸1️⃣    b"}},
	} {
		if got := NewText(tc.in).Lines(); !slices.Equal(got, tc.want) {
			t.Errorf("NewText(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
