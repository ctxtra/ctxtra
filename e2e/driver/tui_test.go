package driver

import (
	"slices"
	"testing"
)

// The data-sharing box is never submitted ticked.
func TestAntigravityDeclinesDataSharing(t *testing.T) {
	const title = "Terms of Service & Data Use\n"
	for _, c := range []struct{ screen, want string }{
		{"  > [ ] Yes, I agree\n    [Previous]      [Done]", "Down"},
		{"    [ ] Yes, I agree\n  >  Previous       [Done]", "Right"},
		{"    [ ] Yes, I agree\n    [Previous]    >  Done", "Enter"},
		{"  > [x] Yes, I agree\n    [Previous]      [Done]", "Enter"},
		{"    [x] Yes, I agree\n  >  Previous       [Done]", "Up"},
		{"    [x] Yes, I agree\n    [Previous]    >  Done", "Up"},
	} {
		if got := (Antigravity{}).Answer(title + c.screen); !slices.Equal(got, []string{c.want}) {
			t.Errorf("%q: %v, want %s", c.screen, got, c.want)
		}
	}
}
