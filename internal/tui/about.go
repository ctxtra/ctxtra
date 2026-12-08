package tui

// AboutBackend is what About asks the backend for and does through it.
type AboutBackend interface{}

// AboutData is About's part of the snapshot.
type AboutData struct{}

// newAbout is About: the version, a new release, a star and feedback.
func newAbout(*app) Screen { return placeholder{"About"} }

// aboutAttention is what needs the user on About.
func aboutAttention(*Snapshot) []Item { return nil }
