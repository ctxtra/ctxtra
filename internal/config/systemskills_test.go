package config

import (
	"bytes"
	"strings"
	"testing"
)

func TestRemoveSystemSkill(t *testing.T) {
	block := NewFile + "# skills for every session\nsystem-skills:\n  # the base skill\n  - ctxtra # keep\n  - ctxtra-follow # follow\n\nmax-ctx-chars: 40000 # limit\n"
	for _, tt := range []struct {
		name, before, skill, want string
		removed                   bool
	}{
		{"the others and comments stay", block, "ctxtra",
			NewFile + "# skills for every session\nsystem-skills:\n  - ctxtra-follow # follow\n\nmax-ctx-chars: 40000 # limit\n", true},
		{"the last item of a block list", block, "ctxtra-follow",
			NewFile + "# skills for every session\nsystem-skills:\n  # the base skill\n  - ctxtra # keep\n\nmax-ctx-chars: 40000 # limit\n", true},
		{"the last name removes the key, as config unset does",
			NewFile + "system-skills:\n  - ctxtra\nmax-ctx-chars: 40000 # limit\n", "ctxtra", NewFile + "max-ctx-chars: 40000 # limit\n", true},
		{"the first of a flow list", NewFile + "system-skills: [ctxtra, ctxtra-follow] # both\n", "ctxtra",
			NewFile + "system-skills: [ctxtra-follow] # both\n", true},
		{"the last of a flow list", NewFile + "system-skills: [ ctxtra, 'ctxtra-follow' ] # both\n", "ctxtra-follow",
			NewFile + "system-skills: [ ctxtra ] # both\n", true},
		{"the only name of a flow list", NewFile + "system-skills: [ctxtra]\ncheck-releases: false\n", "ctxtra",
			NewFile + "check-releases: false\n", true},
		{"a name listed twice", NewFile + "system-skills:\n  - ctxtra\n  - ctxtra-follow\n  - ctxtra\n", "ctxtra",
			NewFile + "system-skills:\n  - ctxtra-follow\n", true},
		{"a name not in the list", block, "ctxtra-other", block, false},
		{"no list", NewFile, "ctxtra", NewFile, false},
		{"an empty list", NewFile + "system-skills: []\n", "ctxtra", NewFile + "system-skills: []\n", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ed, err := NewEditor([]byte(tt.before))
			if err != nil {
				t.Fatal(err)
			}
			removed, err := ed.RemoveSystemSkill(tt.skill)
			if err != nil {
				t.Fatal(err)
			}
			if removed != tt.removed {
				t.Errorf("removed = %v, want %v", removed, tt.removed)
			}
			if string(ed.Bytes()) != tt.want {
				t.Fatalf("got:\n%s\nwant:\n%s", ed.Bytes(), tt.want)
			}
			if ed.Changed() != tt.removed {
				t.Errorf("Changed = %v, want %v", ed.Changed(), tt.removed)
			}
			if err := ed.Check(Options{}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRemoveSystemSkillRefusesWithoutChangingText(t *testing.T) {
	for _, tt := range []struct{ name, before string }{
		{"a flow root", "{schema: ctxtra/config/v1, system-skills: [ctxtra, ctxtra-follow]}\n"},
		{"a flow list over several lines", NewFile + "system-skills: [ctxtra,\n  ctxtra-follow]\n"},
		{"not a list", NewFile + "system-skills: ctxtra\n"},
		{"the key twice", NewFile + "system-skills: [ctxtra]\nsystem-skills: [ctxtra]\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			ed, err := NewEditor([]byte(tt.before))
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ed.RemoveSystemSkill("ctxtra"); err == nil {
				t.Fatalf("removed from:\n%s\ngot:\n%s", tt.before, ed.Bytes())
			}
			if !bytes.Equal(ed.Bytes(), []byte(tt.before)) {
				t.Fatal("changed the text")
			}
		})
	}
}

// YAML also breaks lines at NEL, which the editor's lines don't: a change
// of a list after one is refused, not a panic.
func TestRemoveSystemSkillOtherLineBreaks(t *testing.T) {
	for _, before := range []string{
		NewFile + "check-releases: true\u0085system-skills: [ctxtra, ctxtra-follow]\n",
		NewFile + "check-releases: 'a\u0085b'\nsystem-skills: [ctxtra, ctxtra-follow]\n",
	} {
		ed, err := NewEditor([]byte(before))
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ed.RemoveSystemSkill("ctxtra-follow"); err == nil {
			t.Errorf("%q: removed, giving\n%s", before, ed.Bytes())
		}
		if !bytes.Equal(ed.Bytes(), []byte(before)) {
			t.Errorf("%q: a refused change changed the text", before)
		}
		one := strings.Replace(before, "ctxtra, ctxtra-follow", "ctxtra", 1)
		if ed, err = NewEditor([]byte(one)); err != nil {
			t.Fatal(err)
		}
		if _, err := ed.AddSystemSkill("ctxtra-follow"); err == nil {
			t.Errorf("%q: added, giving\n%s", one, ed.Bytes())
		}
	}
}
