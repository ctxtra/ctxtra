package fix

import (
	"regexp"
	"strings"
)

// ctxtraCommand is advice to run a ctxtra command that fixes a problem:
// "run `ctxtra source download`", "ctxtra setup writes it again", "see
// ctxtra doctor". Commands are lowercase: "the ctxtra MCP proxy" is none.
var ctxtraCommand = regexp.MustCompile("(?i:\\brun )?`?\\bctxtra (setup|source|skill|mcp|profile|doctor)([ `]|$)")

// clauseSep separates the clauses of a message.
var clauseSep = regexp.MustCompile(`; |\n|\. `)

// WithoutCommand is msg without its advice to run ctxtra commands, for the
// app, where a key fixes the problem. The app can't add a source, so a
// message that advises to add a folder as one is kept whole.
func WithoutCommand(msg string) string {
	if strings.Contains(msg, "ctxtra source add --dir ") {
		return msg
	}
	return WithoutAdvice(msg)
}

// WithoutAdvice is msg without any advice to run ctxtra commands, for the
// session message, which sends the user to the app. A clause with a command
// is left out, but for the step before ", then", "and" or ", or".
func WithoutAdvice(msg string) string {
	if !ctxtraCommand.MatchString(msg) {
		return msg
	}
	var clauses, seps []string
	last := 0
	for _, l := range clauseSep.FindAllStringIndex(msg, -1) {
		clauses, seps = append(clauses, msg[last:l[0]]), append(seps, msg[l[0]:l[1]])
		last = l[1]
	}
	clauses = append(clauses, msg[last:])
	var b strings.Builder
	for i, c := range clauses {
		if at := adviceAt(c); at >= 0 {
			c = stepBefore(c[:at])
		}
		if c == "" {
			continue
		}
		if b.Len() > 0 {
			b.WriteString(seps[i-1])
		}
		b.WriteString(c)
	}
	if b.Len() == 0 {
		return msg
	}
	return b.String()
}

// adviceAt is where clause c advises a ctxtra command, -1 for nowhere: "a
// hook that doesn't run ctxtra mcp proxy" says what is wrong.
func adviceAt(c string) int {
	for _, loc := range ctxtraCommand.FindAllStringIndex(c, -1) {
		if !strings.HasSuffix(c[:loc[0]], "doesn't ") {
			return loc[0]
		}
	}
	return -1
}

// stepBefore is what lead asks to do before a command: "delete it" of
// "delete it, then "; "" when it asks nothing else.
func stepBefore(lead string) string {
	for _, link := range []string{", then ", " and ", ", or ", " with "} {
		if s, ok := strings.CutSuffix(lead, link); ok {
			return s
		}
	}
	return ""
}
