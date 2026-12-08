package tui

// newHome is Home: one list of what needs the user, from every screen. It has no data of its own.
func newHome(*app) Screen { return placeholder{"Home"} }

// homeAttention is what needs the user on Home.
func homeAttention(*Snapshot) []Item { return nil }
