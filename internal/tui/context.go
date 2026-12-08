package tui

// ContextBackend is what Context asks the backend for and does through it.
type ContextBackend interface{}

// ContextData is Context's part of the snapshot.
type ContextData struct{}

// newContext is Context: what a session in this folder gets.
func newContext(*app) Screen { return placeholder{"Context"} }

// contextAttention is what needs the user on Context.
func contextAttention(*Snapshot) []Item { return nil }
