package tui

// SourcesBackend is what Sources asks the backend for and does through it.
type SourcesBackend interface{}

// SourcesData is Sources' part of the snapshot.
type SourcesData struct{}

// newSources is Sources: the sources, their updates and the review.
func newSources(*app) Screen { return placeholder{"Sources"} }

// sourcesAttention is what needs the user on Sources.
func sourcesAttention(*Snapshot) []Item { return nil }
