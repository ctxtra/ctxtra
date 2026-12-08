package tui

// AgentsBackend is what Agents asks the backend for and does through it.
type AgentsBackend interface{}

// AgentsData is Agents' part of the snapshot.
type AgentsData struct{}

// newAgents is Agents: the agents on this machine and their setup.
func newAgents(*app) Screen { return placeholder{"Agents"} }

// agentsAttention is what needs the user on Agents.
func agentsAttention(*Snapshot) []Item { return nil }
