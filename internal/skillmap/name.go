package skillmap

import (
	"strings"
	"unicode"
)

// MaxName is the longest name a found skill can take.
const MaxName = 64

// Name is s written as the skills CLI and skills.sh write a skill's name:
// lower case, runs of white space and _ turned into -, other characters
// than a-z, 0-9 and - dropped, runs of - joined, and no - at the start or
// end. It can be empty, or longer than MaxName.
func Name(s string) string {
	var b strings.Builder
	dash := false
	for _, r := range strings.ToLower(s) {
		switch {
		// JavaScript's \s, which the skills CLI uses, also has U+FEFF.
		case unicode.IsSpace(r) || r == 0xFEFF || r == '_' || r == '-':
			dash = true
		case 'a' <= r && r <= 'z' || '0' <= r && r <= '9':
			if dash && b.Len() > 0 {
				b.WriteByte('-')
			}
			dash = false
			b.WriteRune(r)
		}
	}
	return b.String()
}

// nameProblem says why name, as Name writes it, can't be a skill's name;
// "" when it can.
func nameProblem(name string) string {
	switch {
	case name == "":
		return "the name is empty once written as a skill name"
	case len(name) > MaxName:
		return "the name is longer than 64 characters"
	}
	return ""
}
