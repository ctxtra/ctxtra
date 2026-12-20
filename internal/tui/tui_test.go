package tui

import (
	"context"
	"io"
	"testing"
	"time"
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

func TestCheckUpdatesReloads(t *testing.T) {
	f := &fake{}
	a := &app{backend: f, ctx: context.Background(), now: func() time.Time { return now }}
	if msg := a.checkUpdates()(); msg != nil {
		t.Errorf("no new results: %#v", msg)
	}
	f.checked = true
	if _, ok := a.checkUpdates()().(reloadMsg); !ok {
		t.Error("new results read no new snapshot")
	}
}
