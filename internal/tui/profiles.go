package tui

// ProfilesBackend is what Profiles asks the backend for and does through it.
type ProfilesBackend interface{}

// ProfilesData is Profiles' part of the snapshot.
type ProfilesData struct{}

// newProfiles is Profiles: the stored selection of active profiles.
func newProfiles(*app) Screen { return placeholder{"Profiles"} }

// profilesAttention is what needs the user on Profiles.
func profilesAttention(*Snapshot) []Item { return nil }
