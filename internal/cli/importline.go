package cli

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/importline"
	"github.com/ctxtra/ctxtra/internal/lock"
	"github.com/ctxtra/ctxtra/internal/resolve"
	"github.com/ctxtra/ctxtra/internal/skillmap"
	"github.com/ctxtra/ctxtra/internal/source"
)

// importOpts are import's own options for a pasted line or a saved plan.
type importOpts struct {
	dryRun, json     bool
	bind, name, plan string
}

// importOwnFlags are import's options, which go before the line.
var importOwnFlags = []string{"dry-run", "bind", "name", "json", "plan"}

// bindChoices are the places --bind names, in the order the question
// offers them.
var bindChoices = []string{"repo", "dir", "everywhere", "profile", "none"}

// lineNote says what ctxtra does with a pasted line, on every run.
const lineNote = "ctxtra reads this line as a shortcut for a skill install. It runs nothing in it: it fetches the repository with git."

// lineImport is one run of ctxtra import with a pasted line.
type lineImport struct {
	*sources
	o       importOpts
	prompts bool
	words   []string
	line    *importline.Line

	repo    *source.Repo
	address string // the repository as the source writes it
	ref     config.Ref
	def     string // the default branch
	commit  string
	date    string
	// head is the commit of the branch or tag that a new source follows,
	// as fetched for the plan at started.
	head    string
	started time.Time

	srcName string
	reused  *config.Source // the source the import reuses; nil for a new one
	// accepted is the reused source's lock entry.
	accepted *lock.Entry
	env      *resolve.Env
	snap     *source.Snapshot
	skills   *skillmap.Map

	found, selected []importline.Skill
	// picked: the user picked the selected skills at the question.
	picked  bool
	entries importEntries
	// named are the selected skills' entries, by folder.
	named     map[string]string
	diags     []planDiag
	inventory map[string]source.Inventory

	// plugin is a plugin import's catalog lookup; nil for a pasted line.
	plugin *pluginImport
}

// importEntries are what a binding gets for the selected skills.
type importEntries struct {
	skills, skillDirs []string
	// why says, by folder, why a skill is bound by its folder.
	why map[string]string
}

func (e importEntries) all() []string { return slices.Concat(e.skills, e.skillDirs) }

// runImportLine is ctxtra import npx or gh: words is the line from npx or
// gh on.
func runImportLine(stdio IO, prompts bool, o importOpts, words []string) int {
	fmt.Fprintln(stdio.Err, lineNote)
	parse := importline.ParseNpx
	if words[0] == string(importline.Gh) {
		parse = importline.ParseGh
	}
	l, err := parse(words[1:], importOwnFlags)
	if err != nil {
		fmt.Fprintf(stdio.Err, "ctxtra import: %v\n", err)
		return 2
	}
	if o.json && !o.dryRun {
		fmt.Fprintln(stdio.Err, "ctxtra import: --json goes with --dry-run, or with --plan")
		return 2
	}
	if !prompts && !o.dryRun {
		fmt.Fprintf(stdio.Err, "ctxtra import: without a terminal, an import writes only a saved plan; nothing changed. "+
			"Plan with ctxtra import --dry-run %s …, then apply it with ctxtra import --plan ID --bind CHOICE\n", l.Installer)
		return 1
	}
	im := &lineImport{sources: newSources(stdio), o: o, prompts: prompts, words: words, line: l}
	return im.exit(im.run())
}

// exit reports err and returns the exit code: 2 for a line ctxtra doesn't
// read, 1 for another error.
func (im *lineImport) exit(err error) int {
	var r *importline.Refusal
	var x exitCode
	switch {
	case err == nil:
		return 0
	case errors.As(err, &r):
		fmt.Fprintf(im.Err, "ctxtra import: %v\n", err)
		return 2
	case errors.As(err, &x):
		return int(x)
	case im.o.json:
		writeJSON(im.Out, nil, []diagnostic{{Severity: "error", Message: err.Error()}})
		return 1
	}
	return im.fail("import", err)
}

func (im *lineImport) run() error {
	im.started = time.Now()
	var err error
	if im.env, err = im.load(); err != nil {
		return err
	}
	resolve := im.resolveVersion
	if im.plugin != nil {
		resolve = im.lookupPlugin
	}
	if err := resolve(); err != nil {
		return err
	}
	if err := im.chooseSource(); err != nil {
		return err
	}
	if err := im.fetch(); err != nil {
		return err
	}
	if err := im.selectSkills(); err != nil {
		return err
	}
	if im.selected == nil {
		if im.o.dryRun {
			im.showListing()
		}
		return nil
	}
	im.nameSkills()
	if err := im.collectInventory(); err != nil {
		return err
	}
	im.collectWarnings()
	p := im.makePlan()
	if im.o.dryRun {
		if err := p.save(); err != nil {
			return fmt.Errorf("can't save the plan: %w", err)
		}
		if im.o.json {
			writeJSON(im.Out, p.data(im.sourceYAML(p), im.choiceYAML(p)), p.diagnostics())
			return nil
		}
		im.showPlan(p)
		fmt.Fprintf(im.Out, "\nSaved as plan %s, until %s. To apply it where you are now: ctxtra import --plan %s --bind %s\n",
			p.ID, p.Expires.Local().Format("2006-01-02 15:04"), p.ID, strings.Join(choiceNames(p), "|"))
		fmt.Fprintln(im.Out, "nothing changed (--dry-run)")
		return nil
	}
	im.showPlan(p)
	c, err := im.choose(p)
	if err != nil || c == nil {
		return err
	}
	_, err = im.apply(p, c, false)
	return err
}
