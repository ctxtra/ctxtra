package state

import (
	"os"
	"testing"
	"time"

	"github.com/ctxtra/ctxtra/internal/testenv"
)

func TestState(t *testing.T) {
	testenv.Home(t)
	now := time.Now().Round(time.Second)
	if err := Update("id", "u", "main", func(e *Source) { e.LastCheck = now; e.Dismissed = "d" }); err != nil {
		t.Fatal(err)
	}
	Update("id", "u", "dev", func(e *Source) { e.Dismissed = "x" })
	s := Load()
	if e := s.Get("id", "u", "main"); !e.LastCheck.Equal(now) || e.Dismissed != "d" {
		t.Errorf("main: %+v", e)
	}
	if e := s.Get("id", "u", "dev"); !e.LastCheck.IsZero() || e.Dismissed != "x" {
		t.Errorf("dev: %+v", e)
	}
	// An entry for another URL with the same ID isn't used.
	if e := s.Get("id", "other", "main"); !e.LastCheck.IsZero() || e.Dismissed != "" {
		t.Errorf("other URL: %+v", e)
	}
	// A broken file is an empty state, also when part of it decodes.
	for _, b := range []string{"{", `{"sources": {"id@main": {"url": "u", "branch": "main", "dismissed": "d"}, "x": 5}}`} {
		os.WriteFile(Path(), []byte(b), 0o600)
		if s := Load(); len(s.Sources) != 0 {
			t.Errorf("%s: %+v", b, s)
		}
	}
}

// A dismissal writes only while the head is the dismissed commit, the
// accepted one or none; clearing one only while the head is the accepted
// commit.
func TestGuardedDismissal(t *testing.T) {
	for _, tc := range []struct {
		head, dismissed string
		want, newer     string
	}{
		{"", "", "B", ""},
		{"B", "", "B", ""},
		{"A", "", "B", ""},
		{"C", "C", "C", "C"},
		{"C", "", "", "C"},
	} {
		testenv.Home(t)
		if err := Update("id", "u", "branch main", func(e *Source) { e.Head, e.Dismissed = tc.head, tc.dismissed }); err != nil {
			t.Fatal(err)
		}
		newer, err := Dismiss("id", "u", "branch main", "B", "A")
		if got := Load().Get("id", "u", "branch main").Dismissed; err != nil || newer != tc.newer || got != tc.want {
			t.Errorf("head %q: dismissed %q, newer %q, %v; want %q, %q", tc.head, got, newer, err, tc.want, tc.newer)
		}
	}
	for head, want := range map[string]string{"A": "", "C": "C"} {
		testenv.Home(t)
		if err := Update("id", "u", "branch main", func(e *Source) { e.Head, e.Dismissed = head, "C" }); err != nil {
			t.Fatal(err)
		}
		if err := ClearDismissed("id", "u", "branch main", "A"); err != nil {
			t.Fatal(err)
		}
		if got := Load().Get("id", "u", "branch main").Dismissed; got != want {
			t.Errorf("head %s: dismissed %q after clearing, want %q", head, got, want)
		}
	}
}
