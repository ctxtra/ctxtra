package ctxtra

import (
	"strings"
	"testing"
)

func TestRepoLinkDocs(t *testing.T) {
	for _, name := range []string{"docs/guide.md", "docs/spec.md"} {
		t.Run(name, func(t *testing.T) {
			doc, err := Doc(name)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(doc), "; link targets are never read.") {
				t.Fatal("kept repo-source links are read by sessions and update review")
			}
		})
	}
}
