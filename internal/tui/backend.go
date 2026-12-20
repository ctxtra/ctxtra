package tui

import (
	"context"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/ctxtra/ctxtra/internal/term"
)

// Backend gives the TUI its data and does what the user decides.
// internal/cli implements it with the CLI's own code; tests use a fake.
//
// The TUI never reads config, git or agent files itself: everything it
// shows comes through here, already turned into view types.
//
// Each screen's own methods are in its interface, in its file.
type Backend interface {
	// Snapshot reads ctxtra's state from local files. It never uses the
	// network and never waits on it.
	Snapshot(ctx context.Context) (*Snapshot, error)
	// CheckUpdates starts the update checks that are due, as a session
	// does, again each hour, and waits until the recorded results differ
	// from seen. It returns the results it saw, and false when ctx ended
	// first.
	CheckUpdates(ctx context.Context, seen UpdatesSeen) (UpdatesSeen, bool)
	DoctorBackend
	SourcesBackend
	BrowseBackend
	BindingsBackend
	ContextBackend
	AgentsBackend
	MCPBackend
	ProfilesBackend
	SettingsBackend
	AboutBackend
	StartBackend
}

// UpdatesSeen stands for the update check results that CheckUpdates saw.
type UpdatesSeen string

// Snapshot is ctxtra's state at one moment: the TUI reads it at start,
// after each action and on ctrl+r. Each screen shows its part.
type Snapshot struct {
	Header Header
	// NoAgentSetUp is set while setup set up no agent. The TUI then opens
	// Get started.
	NoAgentSetUp bool
	// Agent is the agent that screens about sessions here show by default:
	// the agent of the latest hook run in the folder, else the first set-up
	// agent; empty for none.
	Agent Line
	// Taken is when the snapshot was read.
	Taken time.Time
	// UpdatesSeen is the update check results before the snapshot read
	// anything else.
	UpdatesSeen UpdatesSeen

	// Each screen's part, as its file defines it.
	Doctor   DoctorData
	Sources  SourcesData
	Bindings BindingsData
	Context  ContextData
	Agents   AgentsData
	MCP      MCPData
	Profiles ProfilesData
	Settings SettingsData
	About    AboutData
	Start    StartData
}

// Header is the line above every screen.
type Header struct {
	// Folder is the folder ctxtra started in, with ~ for the home folder.
	Folder Line
	// Repo is the folder's repository, as its main remote; empty outside
	// git or without a remote.
	Repo Line
	// Profiles are the active profiles.
	Profiles []Line
	Version  Line
	// Release is a newer ctxtra release that the last check found; empty
	// for none.
	Release Line
}

// Line is one line of text from outside the TUI, cleaned: control and
// format characters, line breaks and tabs are escapes, so it can't move the
// cursor, change colors or add rows. Names, paths, table cells and labels
// are Lines.
type Line struct{ s string }

// NewLine cleans s for one line.
func NewLine(s string) Line {
	s = term.Sanitize(s)
	if strings.ContainsAny(s, "\n\t") {
		s = strings.NewReplacer("\n", `\u000a`, "\t", `\u0009`).Replace(s)
	}
	return Line{s}
}

// String is the cleaned text.
func (l Line) String() string { return l.s }

// Empty reports whether there is no text.
func (l Line) Empty() bool { return l.s == "" }

// Text is text of several lines from outside the TUI, cleaned like Line
// but kept in lines: diff lines, notes, release notes, issue details. Tabs
// are spaces to the next column that is a multiple of 8, so that each line's
// width is known.
type Text struct{ lines []string }

// NewText cleans s and splits it into lines.
func NewText(s string) Text {
	s = term.Sanitize(strings.TrimSuffix(s, "\n"))
	if s == "" {
		return Text{}
	}
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = expandTabs(l)
	}
	return Text{lines}
}

// Lines are the cleaned lines.
func (t Text) Lines() []string { return t.lines }

func expandTabs(s string) string {
	if !strings.Contains(s, "\t") {
		return s
	}
	var b strings.Builder
	col := 0
	for i, part := range strings.Split(s, "\t") {
		if i > 0 {
			n := 8 - col%8
			b.WriteString(strings.Repeat(" ", n))
			col += n
		}
		b.WriteString(part)
		col += ansi.StringWidth(part)
	}
	return b.String()
}
