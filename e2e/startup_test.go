package e2e

import (
	"testing"

	"github.com/ctxtra/ctxtra/e2e/driver"
	"github.com/ctxtra/ctxtra/e2e/mock"
)

// The bound files reach the model at session start, in config order, after
// the repository's own AGENTS.md (in Codex before it), in a worktree outside
// the project folder.
// A binding for another repository adds nothing.
func TestStartup(t *testing.T) {
	forEachAgent(t, nil, func(t *testing.T, a Agent) {
		s := newSession(t, a)
		s.Repo("dev/svc", "git@github.com:Acme/Svc.git", map[string]string{"AGENTS.md": "TEAM"})
		wt := s.Worktree("dev/svc", "elsewhere/svc-feature", "feature")
		s.Marked("ctx/work.md", "WORK")
		s.Marked("ctx/svc.md", "SVC")
		s.Marked("ctx/me.md", "PERSONAL")
		s.Marked("ctx/other.md", "OTHER")
		s.Config(`schema: ctxtra/config/v1
bindings:
  - name: acme
    location: {repos: ["github.com/acme/**"]}
    instructions: [~/ctx/work.md]
  - name: svc
    location: {dirs: [~/dev/svc]}
    instructions: [~/ctx/svc.md]
  - name: me
    instructions: [~/ctx/me.md]
  - name: other
    location: {repos: [github.com/acme/other]}
    instructions: [~/ctx/other.md]
`)
		s.Setup()
		order := []string{"TEAM", "WORK", "SVC", "PERSONAL"}
		if a.Name() == "codex" {
			// Codex 0.178.0 and later put a hook's text before AGENTS.md.
			order = []string{"WORK", "SVC", "PERSONAL", "TEAM"}
		}
		r := s.Run(wt, driver.Options{})
		r.First(mock.Main).
			Has(order...).
			Lacks("OTHER").
			Order(order...)
		s.Clean("dev/svc", "elsewhere/svc-feature")
		s.hookRan("SessionStart", "session_start", "before_agent_start", "context", "sessionStart", "pre_llm_call", "startup")
	})
}
