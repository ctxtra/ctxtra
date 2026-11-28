package skillmap

import "strings"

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
		case jsSpace(r) || r == '_' || r == '-':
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

// jsSpace reports whether r is white space for JavaScript's \s, which the
// skills CLI uses: Unicode's space separators, U+FEFF and the ASCII and line
// breaks, without U+0085.
func jsSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	}
	return 0x2000 <= r && r <= 0x200A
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
