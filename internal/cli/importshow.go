package cli

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/ctxtra/ctxtra/internal/source"
	"github.com/ctxtra/ctxtra/internal/term"
	"github.com/ctxtra/ctxtra/internal/yamlx"
)

// sourceYAML is the new source's config text; "" for a reused source.
func (im *lineImport) sourceYAML(p *importPlan) string {
	if p.Reused {
		return ""
	}
	return yamlText(&yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{yamlx.Text(p.Source), p.sourceNode()}})
}

// choiceYAML is the binding each choice writes, as config text.
func (im *lineImport) choiceYAML(p *importPlan) map[string]string {
	out := map[string]string{}
	for _, c := range p.Choices {
		if c.Binding == "" || c.AlreadyAdded {
			continue
		}
		b := c.binding(p.entries())
		if c.Extend {
			b = newBinding{Skills: append(slices.Clone(c.HeldSkills), p.SkillsKey...), SkillDirs: append(slices.Clone(c.HeldDirs), p.DirsKey...)}
		}
		n := b.node()
		n.Content = append([]*yaml.Node{yamlx.Text("name"), yamlx.Text(c.Binding)}, n.Content...)
		out[c.Choice] = yamlText(&yaml.Node{Kind: yaml.SequenceNode, Content: []*yaml.Node{n}})
	}
	return out
}

func yamlText(n *yaml.Node) string {
	text, err := yamlx.Encode(n)
	if err != nil {
		return ""
	}
	return string(text)
}

// showPlan prints the plan: the repository, the version, the source, the
// skills and their files, the warnings, and the config it writes.
func (im *lineImport) showPlan(p *importPlan) {
	w := im.Out
	version := "commit " + source.Short(p.Commit)
	if p.Date != "" {
		version += " of " + p.Date
	}
	if p.Catalog != nil {
		p.Catalog.show(w)
	}
	fmt.Fprintf(w, "Repository: %s\n", source.Sanitize(p.Repository))
	fmt.Fprintf(w, "Version:    %s\n", version)
	fmt.Fprintf(w, "Follows:    %s\n", p.follows())
	if p.Catalog != nil {
		for _, n := range p.Catalog.Notes {
			fmt.Fprintf(w, "            %s\n", n)
		}
	}
	if p.Reused {
		fmt.Fprintf(w, "Source:     %s, added already; the plan uses its accepted commit, and nothing changes in it\n", p.Source)
	} else {
		fmt.Fprintf(w, "Source:     %s, new\n", p.Source)
	}
	fmt.Fprintf(w, "\nSkills (%d):\n", len(p.Skills))
	listAll := im.o.dryRun || len(p.Skills) == 1 || p.Line == nil
	for _, s := range p.Skills {
		fmt.Fprintf(w, "  %s  in %s  (%s)\n", source.Sanitize(s.Name), source.Sanitize(s.Dir), term.Plural(len(s.Files), "file"))
		if s.Why != "" {
			fmt.Fprintf(w, "    bound by its folder: %s\n", source.Sanitize(s.Why))
		}
		if listAll {
			for _, f := range s.Files {
				fmt.Fprintf(w, "    %s\n", source.Sanitize(f))
			}
		}
	}
	if !listAll {
		fmt.Fprintf(w, "To list every file: %s\n", p.again())
	}
	var warnings []string
	for _, d := range p.Diags {
		if d.Severity == "warning" {
			warnings = append(warnings, d.terminal())
		}
	}
	if len(warnings) > 0 {
		fmt.Fprintln(w, "\nWarnings:")
		for _, x := range warnings {
			fmt.Fprintf(w, "  %s\n", x)
		}
	}
	var writesBinding []string
	for _, c := range p.Choices {
		if c.AlreadyAdded {
			fmt.Fprintf(w, "\n%s: already added in binding %s\n", c.Label, c.Binding)
		} else if c.Binding != "" {
			writesBinding = append(writesBinding, c.Choice)
		}
	}
	if p.Reused && len(writesBinding) == 0 {
		return
	}
	fmt.Fprintln(w, "\nConfig it writes:")
	if !p.Reused {
		printYAML(w, "sources", p.sourceNode(), p.Source)
	}
	if len(writesBinding) > 0 {
		b := newBinding{Skills: p.SkillsKey, SkillDirs: p.DirsKey}
		fmt.Fprintf(w, "  a binding with these skills, for the place you choose (%s):\n", strings.Join(writesBinding, ", "))
		printYAML(w, "", b.node(), "")
	}
}

// printYAML prints n indented, under key and name when they are given.
func printYAML(w io.Writer, key string, n *yaml.Node, name string) {
	if name != "" {
		n = &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{yamlx.Text(name), n}}
	}
	if key != "" {
		n = &yaml.Node{Kind: yaml.MappingNode, Content: []*yaml.Node{yamlx.Text(key), n}}
	}
	for l := range strings.Lines(yamlText(n)) {
		fmt.Fprint(w, "    "+l)
	}
}

// sourceNode is the new source's entry in the config.
func (p *importPlan) sourceNode() *yaml.Node {
	return node([2]string{"repo", p.Repository}, [2]string{string(p.Ref.Kind), p.Ref.Name})
}

// reShellPlain are the words a shell reads as they are.
var reShellPlain = regexp.MustCompile(`^[A-Za-z0-9@%+=:,./_-]+$`)

// shellLine is words as a line to paste into a shell.
func shellLine(words []string) string {
	q := make([]string, len(words))
	for i, w := range words {
		if reShellPlain.MatchString(w) {
			q[i] = w
		} else {
			q[i] = "'" + strings.ReplaceAll(w, "'", `'\''`) + "'"
		}
	}
	return source.Sanitize(strings.Join(q, " "))
}

// choose asks where the skills apply, or takes --bind and asks for a yes.
// It returns nil when nothing is to be written.
func (im *lineImport) choose(p *importPlan) (*planChoice, error) {
	if im.o.bind != "" {
		c := p.choice(im.o.bind)
		if c == nil {
			return nil, exitCode(im.failBind(p))
		}
		ok, err := im.ask(fmt.Sprintf("Import for %s? [y/N] ", lowerFirst(c.Label)))
		if err != nil || !ok {
			if err == nil {
				fmt.Fprintln(im.Out, "nothing changed")
			}
			return nil, err
		}
		return c, nil
	}
	term.Fprintf(im.Err, term.Bold, "Where should these skills apply?\n")
	for i, c := range p.Choices {
		fmt.Fprintf(im.Err, "  %d) %s\n", i+1, c.Label)
	}
	term.Fprintf(im.Err, term.Bold, "Choose 1-%d, or Enter to cancel: ", len(p.Choices))
	answer, err := im.in.ReadString('\n')
	if err != nil {
		fmt.Fprintln(im.Err)
		return nil, errors.New("no answer; nothing changed")
	}
	answer = strings.TrimSpace(answer)
	if answer == "" {
		fmt.Fprintln(im.Out, "nothing changed")
		return nil, nil
	}
	n, err := strconv.Atoi(answer)
	if err != nil || n < 1 || n > len(p.Choices) {
		return nil, fmt.Errorf("%q is not a number from 1 to %d; nothing changed", answer, len(p.Choices))
	}
	return &p.Choices[n-1], nil
}

func lowerFirst(s string) string { return strings.ToLower(s[:1]) + s[1:] }

// whyNotOffered says why a folder doesn't offer the place --bind names.
var whyNotOffered = map[string]string{
	"repo":    "this folder is in no git repository with a remote",
	"dir":     "this folder is your home folder",
	"profile": "it needs exactly one active profile",
}

// failBind says that --bind names a place this folder doesn't offer.
func (im *lineImport) failBind(p *importPlan) int {
	fmt.Fprintf(im.Err, "ctxtra import: --bind %s isn't offered here: %s; the choices here are %s; nothing changed\n",
		im.o.bind, whyNotOffered[im.o.bind], strings.Join(choiceNames(p), ", "))
	return 2
}
