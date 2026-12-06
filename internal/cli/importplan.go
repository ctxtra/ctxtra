package cli

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/ctxtra/ctxtra/internal/config"
	"github.com/ctxtra/ctxtra/internal/fsutil"
	"github.com/ctxtra/ctxtra/internal/paths"
)

// importPlan is everything an import writes, decided before the user
// agrees: the terminal flow shows it and applies it in one run; --dry-run
// saves it, and --plan applies the saved one exactly.
type importPlan struct {
	// ID names a saved plan; "" before it is saved.
	ID      string    `json:"id"`
	Expires time.Time `json:"expires"`
	// Line is what plans the import again after ctxtra import --dry-run:
	// the pasted line, with --name and the skills picked at the question;
	// nil when no line selects the picked skills.
	Line []string `json:"line"`
	Form string   `json:"form"`
	// Pinned: gh's line pins the version.
	Pinned bool `json:"pinned"`

	// Repository is the address the source writes; Fetch the one the
	// cache has the commit under; Stored the one the store keys the
	// files by (a reused source's lock entry's).
	Repository string     `json:"repository"`
	Fetch      string     `json:"fetch"`
	Stored     string     `json:"stored"`
	Ref        config.Ref `json:"ref"`
	Default    string     `json:"default_branch"`
	Commit     string     `json:"commit"`
	Date       string     `json:"date"`
	// Head is the commit of the branch or tag a new source follows, as the
	// plan fetched it at Fetched; "" for a reused source or a rev.
	Head    string    `json:"head"`
	Fetched time.Time `json:"fetched"`

	Source string `json:"source"`
	Reused bool   `json:"reused"`
	// ReusedRepo is the reused source's address in the config.
	ReusedRepo string `json:"reused_repo"`

	Skills []importSkill `json:"skills"`
	// Others are the installer's other skills, which the line can select;
	// MoreNames the names of the source's other skills in ctxtra's map.
	Others    []planOther `json:"others"`
	MoreNames []string    `json:"more_names"`
	// AllNamed: the entries are SOURCE:*, every skill of the source.
	AllNamed  bool     `json:"all_named"`
	SkillsKey []string `json:"skills_key"`
	DirsKey   []string `json:"skill_dirs_key"`

	Choices []planChoice `json:"choices"`
	Diags   []planDiag   `json:"diagnostics"`

	// Catalog is a plugin's catalog, read once for this plan; nil for a
	// pasted line.
	Catalog *planCatalog `json:"catalog"`
}

type importSkill struct {
	Name      string   `json:"name"`
	Dir       string   `json:"dir"`
	Entry     string   `json:"entry"`
	ConfigKey string   `json:"config_key"`
	Files     []string `json:"files"`
	// Why says why a skill is bound by its folder.
	Why string `json:"why"`
}

type planOther struct {
	Name     string `json:"name"`
	Dir      string `json:"dir"`
	Selector string `json:"selector"`
}

// planChoice is a place the skills can apply, with the binding written
// there.
type planChoice struct {
	importPlace
	// Binding names the binding to create, extend, or keep. It is empty for none.
	Binding string `json:"binding"`
	Extend  bool   `json:"extend"`
	// Omitting false preserves the hash of plans saved before this field was added.
	AlreadyAdded bool `json:"already_added,omitempty"`
	// HeldSkills and HeldDirs are the entries of the Extend binding when
	// the plan was made, for the config the plan shows.
	HeldSkills []string `json:"held_skills"`
	HeldDirs   []string `json:"held_skill_dirs"`
}

// planDiag is a warning of the plan. Text is the message with the
// matched text of a content warning, for the terminal; Message has none.
type planDiag struct {
	Severity string `json:"severity"`
	Code     string `json:"code"`
	Message  string `json:"message"`
	Text     string `json:"text"`
}

func (d planDiag) terminal() string {
	if d.Text != "" {
		return d.Text
	}
	return d.Message
}

// planLife is how long a saved plan can be applied.
const planLife = 24 * time.Hour

var rePlanID = regexp.MustCompile(`^[0-9a-f]{12}$`)

func planDir() string { return filepath.Join(paths.CacheDir(), "plans") }

// save writes the plan to the cache, named by the first 12 hex digits of
// its SHA-256, and deletes the plans that have expired.
func (p *importPlan) save() error {
	p.Expires = time.Now().Add(planLife).UTC().Truncate(time.Second)
	id, err := p.hash()
	if err != nil {
		return err
	}
	p.ID = id
	data, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(planDir(), 0o700); err != nil {
		return err
	}
	if err := fsutil.WriteFile(filepath.Join(planDir(), p.ID+".json"), data, 0o600); err != nil {
		return err
	}
	prunePlans()
	return nil
}

// hash is the plan's ID: the first 12 hex digits of the SHA-256 of the
// plan without its ID.
func (p *importPlan) hash() (string, error) {
	q := *p
	q.ID = ""
	data, err := json.Marshal(&q)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])[:12], nil
}

// valid reports whether the plan is one --dry-run saves: its ID is its
// hash, so the file is the plan that was shown, and it selects skills whose
// entries are the ones it writes.
func (p *importPlan) valid(id string) bool {
	if h, err := p.hash(); err != nil || h != id || p.ID != id {
		return false
	}
	if len(p.Skills) == 0 || len(p.Choices) == 0 || p.Source == "" || p.Commit == "" || p.Fetch == "" || p.Stored == "" {
		return false
	}
	shown := map[string]bool{}
	for _, s := range p.Skills {
		shown[s.Entry] = true
	}
	written := map[string]bool{}
	for _, e := range p.entries().all() {
		written[e] = true
	}
	return maps.Equal(shown, written)
}

// prunePlans deletes the saved plans that have expired.
func prunePlans() {
	entries, _ := os.ReadDir(planDir())
	for _, e := range entries {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > planLife {
			_ = os.Remove(filepath.Join(planDir(), e.Name()))
		}
	}
}

// loadPlan reads the saved plan id.
func loadPlan(id string) (*importPlan, error) {
	if !rePlanID.MatchString(id) {
		return nil, fmt.Errorf("%q is not a plan ID; ctxtra import --dry-run gives one", id)
	}
	data, err := os.ReadFile(filepath.Join(planDir(), id+".json"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("there is no plan %s: plans last a day; plan again with ctxtra import --dry-run", id)
	}
	if err != nil {
		return nil, err
	}
	var p importPlan
	bad := fmt.Errorf("plan %s isn't one that ctxtra import --dry-run saved; nothing changed. Plan again", id)
	if err := json.Unmarshal(data, &p); err != nil {
		return nil, bad
	}
	if time.Now().After(p.Expires) {
		return nil, fmt.Errorf("plan %s expired at %s: plans last a day; nothing changed. Plan again: %s",
			id, p.Expires.Local().Format("2006-01-02 15:04"), p.again())
	}
	if !p.valid(id) {
		return nil, bad
	}
	return &p, nil
}

// choice is the plan's choice for --bind bind, nil when it offers none.
func (p *importPlan) choice(bind string) *planChoice {
	for i := range p.Choices {
		if p.Choices[i].Choice == bind {
			return &p.Choices[i]
		}
	}
	return nil
}

// entries are what a binding gets.
func (p *importPlan) entries() importEntries {
	return importEntries{skills: p.SkillsKey, skillDirs: p.DirsKey}
}

func (p *importPlan) skillFolders() []string {
	dirs := make([]string, 0, len(p.Skills))
	for _, s := range p.Skills {
		dirs = append(dirs, s.Dir)
	}
	return dirs
}

// again is the command that plans the line once more.
func (p *importPlan) again() string {
	return "ctxtra import --dry-run " + shellLine(p.Line)
}

// planData is a plan in --dry-run --json: what an agent shows the user, and
// no text of the skills.
type planData struct {
	Plan         *string      `json:"plan"`
	Expires      *time.Time   `json:"expires"`
	Form         string       `json:"form"`
	Repository   string       `json:"repository"`
	Version      planVersion  `json:"version"`
	Catalog      any          `json:"catalog"`
	Source       planSource   `json:"source"`
	Skills       []skillData  `json:"skills"`
	OtherSkills  []planOther  `json:"other_skills"`
	Choices      []choiceData `json:"choices"`
	SourceConfig string       `json:"source_config"`
}

type planVersion struct {
	Follows string `json:"follows"`
	Ref     string `json:"ref"`
	Commit  string `json:"commit"`
	Date    string `json:"date"`
}

type planSource struct {
	Name   string `json:"name"`
	Reused bool   `json:"reused"`
}

type skillData struct {
	Name      string   `json:"name"`
	Dir       string   `json:"dir"`
	Entry     string   `json:"entry"`
	ConfigKey string   `json:"config_key"`
	Files     []string `json:"files"`
	FilesCnt  int      `json:"files_cnt"`
}

type choiceData struct {
	Bind         string `json:"bind"`
	Place        string `json:"place"`
	Binding      string `json:"binding"`
	Config       string `json:"config"`
	AlreadyAdded bool   `json:"already_added"`
}

// data is the plan as --dry-run --json gives it. A plan without skills
// has no ID and no choices.
func (p *importPlan) data(sourceConfig string, configs map[string]string) planData {
	d := planData{
		Form: p.Form, Repository: p.Repository,
		Version:      planVersion{Follows: string(p.Ref.Kind), Ref: p.Ref.Name, Commit: p.Commit, Date: p.Date},
		Source:       planSource{Name: p.Source, Reused: p.Reused},
		Skills:       []skillData{},
		OtherSkills:  p.Others,
		Choices:      []choiceData{},
		SourceConfig: sourceConfig,
	}
	if d.OtherSkills == nil {
		d.OtherSkills = []planOther{}
	}
	if p.ID != "" {
		d.Plan, d.Expires = &p.ID, &p.Expires
	}
	if c := p.Catalog; c != nil {
		d.Catalog = catalogData{Repository: c.Repository, Ref: c.Ref, Commit: c.Commit, File: c.File,
			Plugin: c.Plugin, RenamedFrom: c.RenamedFrom, Folder: c.Folder}
	}
	for _, s := range p.Skills {
		d.Skills = append(d.Skills, skillData{Name: s.Name, Dir: s.Dir, Entry: s.Entry, ConfigKey: s.ConfigKey, Files: s.Files, FilesCnt: len(s.Files)})
	}
	if len(p.Skills) > 0 {
		for _, c := range p.Choices {
			d.Choices = append(d.Choices, choiceData{Bind: c.Choice, Place: c.place(), Binding: c.Binding,
				Config: configs[c.Choice], AlreadyAdded: c.AlreadyAdded})
		}
	}
	return d
}

// diagnostics are the plan's warnings for JSON: codes, without matched
// text.
func (p *importPlan) diagnostics() []diagnostic {
	out := []diagnostic{}
	for _, d := range p.Diags {
		out = append(out, diagnostic{Severity: d.Severity, Message: d.Message, Code: d.Code})
	}
	return out
}

// place is where the choice applies, as the JSON plan gives it.
func (c *planChoice) place() string {
	return strings.Join([]string{c.Repo, c.Dir, c.Profile}, "")
}

// applyData is the result of an import with --json.
type applyData struct {
	Plan      string       `json:"plan"`
	Source    appliedSrc   `json:"source"`
	Binding   *appliedBind `json:"binding"`
	Unchanged bool         `json:"unchanged"`
	// appended: the entries joined the binding for everywhere.
	appended bool
}

type appliedSrc struct {
	Name   string `json:"name"`
	Added  bool   `json:"added"`
	Commit string `json:"commit"`
}

type appliedBind struct {
	Name  string `json:"name"`
	Added bool   `json:"added"`
}
