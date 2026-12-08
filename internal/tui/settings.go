package tui

// SettingsBackend is what Settings asks the backend for and does through it.
type SettingsBackend interface{}

// SettingsData is Settings' part of the snapshot.
type SettingsData struct{}

// newSettings is Settings: program settings and ctxtra's own skills.
func newSettings(*app) Screen { return placeholder{"Settings"} }

// settingsAttention is what needs the user on Settings.
func settingsAttention(*Snapshot) []Item { return nil }
