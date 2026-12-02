package resolve

import "testing"

// An escaped glob character in a folder pattern matches only itself.
func TestDirMatchEscaped(t *testing.T) {
	t.Setenv("HOME", "/nonexistent/h")
	for f, want := range map[string]bool{
		"/nonexistent/h/app[1]":   true,
		"/nonexistent/h/app[1]/x": true,
		"/nonexistent/h/app1":     false,
	} {
		if got := dirMatch(`~/app\[1\]/**`, []string{f}, false); got != want {
			t.Errorf("%s: %v, want %v", f, got, want)
		}
	}
}

// The home folder's name is literal too.
func TestDirMatchHome(t *testing.T) {
	t.Setenv("HOME", "/nonexistent/h[1]")
	for f, want := range map[string]bool{
		"/nonexistent/h[1]/app":   true,
		"/nonexistent/h[1]/app/x": true,
		"/nonexistent/h1/app":     false,
	} {
		if got := dirMatch("~/app/**", []string{f}, false); got != want {
			t.Errorf("%s: %v, want %v", f, got, want)
		}
	}
}
