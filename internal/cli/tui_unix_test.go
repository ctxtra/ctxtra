//go:build unix

package cli

import (
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ctxtra/ctxtra/internal/state"
	"github.com/ctxtra/ctxtra/internal/testenv"
)

// The app reads the release notes as other code does: a FIFO or a huge file
// there is no notes, and neither blocks the app.
func TestCheckResultsNotes(t *testing.T) {
	testenv.Home(t)
	testenv.Write(t, state.ReleaseNotesPath(), strings.Repeat("x", 64<<20))
	empty := checkResults()
	if strings.Contains(string(empty), "xxxx") {
		t.Error("a huge notes file was read")
	}
	if err := syscall.Unlink(state.ReleaseNotesPath()); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(state.ReleaseNotesPath(), 0o600); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		if got := checkResults(); got != empty {
			t.Errorf("a FIFO has notes: %s", got)
		}
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("reading a FIFO blocked")
	}
}
