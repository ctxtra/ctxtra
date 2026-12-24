package muse

import (
	"encoding/json"
	"os"

	"github.com/ctxtra/ctxtra/internal/agent"
	"github.com/ctxtra/ctxtra/internal/profile"
)

// SessionEvent: at a subagent's start, child_session_id is the subagent and
// MUSE_SESSION_ID its parent. session_id is the subagent before Muse 1.5,
// and the parent from then on.
func (Agent) SessionEvent(event string, raw []byte) profile.Event {
	e := agent.HookSession(event, raw)
	if e.Kind == profile.Subagent {
		var in struct {
			Child string `json:"child_session_id"`
		}
		_ = json.Unmarshal(raw, &in)
		if in.Child != "" {
			e.Session = in.Child
		}
		e.Parent = os.Getenv("MUSE_SESSION_ID")
		if e.Parent == e.Session {
			e.Parent = ""
		}
	}
	return e
}
