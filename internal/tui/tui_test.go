package tui

import (
	"context"
	"fmt"
	"io"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
)

type cancelBackend struct {
	*fake
	started chan context.Context
	stopped chan struct{}
}

func (b cancelBackend) Snapshot(ctx context.Context) (*Snapshot, error) {
	b.started <- ctx
	<-ctx.Done()
	close(b.stopped)
	return nil, ctx.Err()
}

func TestRunCancelsBackendOnQuit(t *testing.T) {
	in, keys := io.Pipe()
	defer in.Close()
	defer keys.Close()
	b := cancelBackend{fake: newFake(), started: make(chan context.Context, 1), stopped: make(chan struct{})}
	done := make(chan error, 1)
	go func() {
		done <- Run(t.Context(), b, Options{In: in, Out: io.Discard, NoColor: true, Width: 120, Height: 34})
	}()
	var ctx context.Context
	select {
	case ctx = <-b.started:
	case err := <-done:
		t.Fatalf("Run ended before the backend started: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("backend did not start")
	}
	if _, err := keys.Write([]byte{3}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not end after ctrl+c")
	}
	if ctx.Err() != context.Canceled {
		t.Fatalf("backend context after quit: %v", ctx.Err())
	}
	select {
	case <-b.stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("backend did not stop")
	}
	if t.Context().Err() != nil {
		t.Fatal("Run canceled its caller's context")
	}
}

// The app waits for update check results from what its first snapshot saw,
// and reads a new snapshot for each new result, until it quits.
func TestCheckUpdatesReloads(t *testing.T) {
	f := &fake{updates: []UpdatesSeen{"next"}}
	f.snap.UpdatesSeen = "first"
	m := newModel(&app{backend: f, ctx: context.Background(), now: func() time.Time { return now }}, true)
	m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	run(m, m.app.load())
	if got := fmt.Sprint(f.watched); got != "[first next]" {
		t.Errorf("waited from %s, want [first next]", got)
	}
	if f.readCount() != 2 {
		t.Errorf("%d snapshots, want one more for the new results", f.readCount())
	}
	// A later snapshot starts no second wait.
	run(m, reload)
	if len(f.watched) != 2 {
		t.Errorf("waits %v after a reload", f.watched)
	}
}
