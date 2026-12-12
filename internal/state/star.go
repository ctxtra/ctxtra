package state

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/ctxtra/ctxtra/internal/fsutil"
	"github.com/ctxtra/ctxtra/internal/paths"
)

// StarRequest is star-request.json: when the app may ask for a GitHub star,
// and the user's answers. It has its own file because older binaries
// rewrite state.json and setup.json from their own fields and would drop
// these.
type StarRequest struct {
	// Since is the first setup: setup.json's first, or when the app first
	// saw a setup that has none.
	Since time.Time `json:"since,omitzero"`
	// Later is when the user answered "not now".
	Later time.Time `json:"later,omitzero"`
	// Never is "don't ask again".
	Never bool `json:"never,omitempty"`
	// Starred is set once gh starred ctxtra, or found it starred.
	Starred bool `json:"starred,omitempty"`
}

// StarRequestPath is ~/.local/state/ctxtra/star-request.json.
func StarRequestPath() string { return filepath.Join(paths.StateDir(), "star-request.json") }

// LoadStarRequest reads star-request.json. A missing file is an empty
// request; a broken one is an error.
func LoadStarRequest() (StarRequest, error) {
	var r StarRequest
	b, err := fsutil.ReadBounded(StarRequestPath(), maxBytes)
	if errors.Is(err, os.ErrNotExist) {
		return r, nil
	}
	if err == nil {
		err = json.Unmarshal(b, &r)
	}
	return r, err
}

// starWait limits how long a change of star-request.json waits for the
// lock.
const starWait = 5 * time.Second

// ChangeStarRequest changes star-request.json under the state lock. A
// broken file is an error and stays as it is.
func ChangeStarRequest(change func(*StarRequest)) error {
	unlock, err := fsutil.LockTimeout(lockPath(), starWait)
	if err != nil {
		return err
	}
	defer unlock()
	r, err := LoadStarRequest()
	if err != nil {
		return err
	}
	change(&r)
	return writeJSON(StarRequestPath(), r)
}
