package importline

import (
	"crypto/rand"
	"regexp"
	"strings"

	"github.com/ctxtra/ctxtra/internal/config"
)

var reNameChars = regexp.MustCompile(`[^a-z0-9._-]`)

// SourceName is the name of a new source for the repository repoID
// (host/path, as config.RepoID writes it) that follows or is pinned to
// ref: OWNER-REPO on github.com, with the host in front elsewhere, and the
// version after it unless ref is the default branch. It isn't checked
// against the name rule.
func SourceName(repoID string, ref config.Ref, defaultBranch string) string {
	host, repoPath, _ := strings.Cut(repoID, "/")
	name := strings.ReplaceAll(repoPath, "/", "-")
	if host != "github.com" {
		name = host + "-" + name
	}
	switch {
	case ref.Kind == config.Rev:
		name += "-" + ref.Name[:min(7, len(ref.Name))]
	case ref.Kind == config.Tag, ref.Name != defaultBranch:
		name += "-" + ref.Name
	}
	return reNameChars.ReplaceAllString(strings.ToLower(name), "-")
}

// bindingSuffix is the length of a binding name's random part.
const bindingSuffix = 6

// BindingName is a new binding's name for source: the source's name, cut to
// fit, a -, and 6 random lowercase letters and digits, drawn again while
// taken says the name is in use.
func BindingName(source string, taken func(string) bool) string {
	source = source[:min(len(source), config.MaxName-bindingSuffix-1)]
	for {
		if name := source + "-" + randomPart(); !taken(name) {
			return name
		}
	}
}

func randomPart() string {
	const chars = "abcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, bindingSuffix)
	_, _ = rand.Read(b)
	for i, c := range b {
		b[i] = chars[int(c)%len(chars)]
	}
	return string(b)
}
