package tui

// DoctorBackend is what Doctor asks the backend for and does through it.
type DoctorBackend interface{}

// DoctorData is Doctor's part of the snapshot.
type DoctorData struct{}

// newDoctor is Doctor: issues and their fixes, recent hook runs and ctxtra's folders.
func newDoctor(*app) Screen { return placeholder{"Doctor"} }

// doctorAttention is what needs the user on Doctor.
func doctorAttention(*Snapshot) []Item { return nil }
