package tui

// StartBackend is what Get started asks the backend for and does through it.
type StartBackend interface{}

// StartData is Get started's part of the snapshot.
type StartData struct{}

// newStart is Get started: the steps of ctxtra onboard.
func newStart(*app) Screen { return placeholder{"Get started"} }

// startAttention is what needs the user on Get started.
func startAttention(*Snapshot) []Item { return nil }
