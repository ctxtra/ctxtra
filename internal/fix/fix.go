// Package fix names the ctxtra command that fixes a problem, as data: a
// report gives it with the problem, and the app chooses by its kind which
// fixes it runs, never by the problem's text.
package fix

// Kind is a ctxtra command that fixes a problem.
type Kind string

// The kinds of fixes. Arg is the name each command takes, if any.
const (
	// Setup is ctxtra setup --agent ARG.
	Setup Kind = "setup"
	// SetupAll is ctxtra setup.
	SetupAll Kind = "setup-all"
	// Download is ctxtra source download.
	Download Kind = "source-download"
	// SkillInstall is ctxtra skill install ARG, which enables the skill.
	SkillInstall Kind = "skill-install"
	// ProfileClear is ctxtra profile clear.
	ProfileClear Kind = "profile-clear"
	// Trust is ctxtra source trust ARG.
	Trust Kind = "source-trust"
	// Review is ctxtra source update ARG: review a commit and accept it.
	Review Kind = "source-update"
	// Approve is ctxtra mcp approve ARG.
	Approve Kind = "mcp-approve"
	// SignIn is ctxtra mcp login ARG.
	SignIn Kind = "mcp-login"
)

// Fix is a command that fixes a problem; the zero Fix is none.
type Fix struct {
	Kind Kind
	Arg  string
}

// None reports whether there is no fix.
func (f Fix) None() bool { return f.Kind == "" }

// Command is the command line, "" for none.
func (f Fix) Command() string {
	var c string
	switch f.Kind {
	case Setup:
		c = "ctxtra setup --agent"
	case SetupAll:
		c = "ctxtra setup"
	case Download:
		c = "ctxtra source download"
	case SkillInstall:
		c = "ctxtra skill install"
	case ProfileClear:
		c = "ctxtra profile clear"
	case Trust:
		c = "ctxtra source trust"
	case Review:
		c = "ctxtra source update"
	case Approve:
		c = "ctxtra mcp approve"
	case SignIn:
		c = "ctxtra mcp login"
	default:
		return ""
	}
	if f.Arg != "" {
		c += " " + f.Arg
	}
	return c
}
