package state

import (
	"encoding/json"
	"path/filepath"
	"unicode/utf8"

	"github.com/ctxtra/ctxtra/internal/fsutil"
	"github.com/ctxtra/ctxtra/internal/paths"
)

// MaxNotes is the most bytes of a release's notes that are kept.
const MaxNotes = 16 << 10

// ReleaseNotes is release-notes.json: the notes and the page of the release
// that the release check offers. They have their own file, so that long
// notes don't count against state.json's size.
type ReleaseNotes struct {
	Version string `json:"version"`
	Notes   string `json:"notes,omitempty"`
	URL     string `json:"url,omitempty"`
}

// ReleaseNotesPath is ~/.local/state/ctxtra/release-notes.json.
func ReleaseNotesPath() string { return filepath.Join(paths.StateDir(), "release-notes.json") }

// LoadReleaseNotes reads release-notes.json. A missing or broken file has
// no notes.
func LoadReleaseNotes() ReleaseNotes {
	var n ReleaseNotes
	if b, err := fsutil.ReadBounded(ReleaseNotesPath(), maxBytes); err == nil {
		if json.Unmarshal(b, &n) != nil {
			return ReleaseNotes{}
		}
	}
	return n
}

// WriteReleaseNotes writes n with its notes cut to MaxNotes bytes, at the
// start of a character. The release check writes them through
// RecordReleaseWithin instead.
func WriteReleaseNotes(n ReleaseNotes) error {
	unlock, err := fsutil.LockTimeout(lockPath(), starWait)
	if err != nil {
		return err
	}
	defer unlock()
	return writeReleaseNotes(n)
}

func writeReleaseNotes(n ReleaseNotes) error {
	n.Notes = cut(n.Notes, MaxNotes)
	b, err := json.MarshalIndent(n, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.WriteFile(ReleaseNotesPath(), append(b, '\n'), 0o600)
}

// cut is s cut to at most max bytes, at the start of a character.
func cut(s string, max int) string {
	if len(s) <= max {
		return s
	}
	i := max
	for i > 0 && !utf8.RuneStart(s[i]) {
		i--
	}
	return s[:i]
}
