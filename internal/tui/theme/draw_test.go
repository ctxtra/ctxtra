package theme

import (
	"strings"
	"testing"
)

// A box wider than the rows, or partly left of them, is cut to the rows:
// each keeps its width.
func TestOverlayWideBox(t *testing.T) {
	base := []string{strings.Repeat(".", 10), strings.Repeat(".", 10)}
	box := []string{strings.Repeat("#", 30), "ab"}
	for _, x := range []int{-5, 0, 4, 10, 15} {
		out := Overlay(base, box, x, 0, nil)
		for i, l := range out {
			if Width(l) != 10 {
				t.Errorf("x=%d: row %d is %d cells: %q", x, i, Width(l), l)
			}
		}
		if want := strings.Repeat(".", min(max(x, 0), 10)) + strings.Repeat("#", 10-min(max(x, 0), 10)); out[0] != want {
			t.Errorf("x=%d: %q, want %q", x, out[0], want)
		}
	}
}
