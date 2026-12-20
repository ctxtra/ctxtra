package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

// browseFake is what Browse did through the fake.
type browseFake struct {
	data  BrowseData
	err   error
	reads int
	// added are the adds, "BINDING REF"; addErr fails the next one.
	added  []string
	addErr error
	files  []string
}

// fakeBrowse is what the previews' sources offer: team-ctx with a bit of
// everything, its readme among them, and dotfiles, capped.
func fakeBrowse() BrowseData {
	item := func(kind EntryKind, src, name, title string, used ...string) BrowseItem {
		return BrowseItem{Kind: kind, Source: NewLine(src), Name: NewLine(name), Title: NewLine(title), UsedBy: lines(used...), Ref: src + ":" + name}
	}
	skill := item(Skill, "team-ctx", "deploy", "Deploy a service to staging or production with the team's checks", "go-repos")
	skill.Path = NewLine("skills/deploy")
	essentials := item(Collection, "team-ctx", "essentials", "", "go-repos")
	essentials.Preview = NewText("# What every Go service needs.\nessentials:\n  instructions: ['go/*.md']\n  skills: [deploy, review]\n  mcp-servers: [jira]\n")
	jira := item(Server, "team-ctx", "jira", "Jira of the platform team")
	jira.About, jira.Unapproved = NewLine("remote · https://mcp.acme.dev/jira"), true
	services := item(RepoSet, "team-ctx", "services", "", "go-repos")
	services.About = NewLine("github.com/acme/billing-*, !github.com/acme/billing-sandbox")
	style := item(Instruction, "team-ctx", "go/style.md", "Go style", "go-repos")
	style.Preview = NewText("# Go style\nRun gofmt and go vet before each commit.\nName errors after what failed, not where.")
	readme := item(Instruction, "team-ctx", "README.md", "team-ctx")
	readme.Hidden = true
	return BrowseData{Limit: 1000, Capped: lines("dotfiles"), Items: []BrowseItem{
		essentials, skill, item(Skill, "team-ctx", "review", "Review a change against the team's rules", "go-repos"), jira, services,
		readme, style, item(Instruction, "team-ctx", "go/testing.md", "Testing Go services"),
		item(Instruction, "team-ctx", "skills/deploy/checks.md", "Checks before a deploy"),
		item(Instruction, "dotfiles", "global/english.md", "English", "everywhere"), item(Instruction, "dotfiles", "global/style.md", "Writing style", "everywhere"),
	}}
}

func (f *fake) Browse(context.Context) (*BrowseData, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.brw.reads++
	if f.brw.err != nil {
		return nil, f.brw.err
	}
	d := f.brw.data
	d.Items = slices.Clone(d.Items)
	return &d, nil
}

func (f *fake) BrowseFile(_ context.Context, it BrowseItem) (FilePreview, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.brw.files = append(f.brw.files, it.Ref)
	return FilePreview{Text: NewText("# Go style\n\nUse gofmt."), Bytes: 22}, nil
}

func (f *fake) AddToBinding(_ context.Context, name string, it BrowseItem) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.brw.addErr; err != nil {
		f.brw.addErr = nil
		return err
	}
	f.brw.added = append(f.brw.added, name+" "+it.Ref)
	for i := range f.brw.data.Items {
		if f.brw.data.Items[i].Ref == it.Ref {
			f.brw.data.Items[i].UsedBy = append(slices.Clone(f.brw.data.Items[i].UsedBy), NewLine(name))
		}
	}
	return nil
}

// onBrowse is the shell over f at w×h with Browse open and read.
func onBrowse(f *fake, w, h int, noColor bool) *model {
	m := testModel(f, w, h, noColor)
	open(m, Browse)
	return m
}

func typeText(m *model, s string) {
	for _, r := range s {
		press(m, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

func TestBrowseGoldenFrames(t *testing.T) {
	for _, tc := range []struct {
		name  string
		w, h  int
		plain bool
		keys  func(m *model)
	}{
		{name: "browse_dark_120x34", w: 120, h: 34, keys: func(m *model) { press(m, kDown) }},
		{name: "browse_dark_90x26", w: 90, h: 26, keys: func(m *model) { press(m, kDown) }},
		{name: "browse_nocolor_120x34", w: 120, h: 34, plain: true, keys: func(m *model) { press(m, kDown) }},
		{name: "browse_search_dark_120x34", w: 120, h: 34, keys: func(m *model) { press(m, srcKey("/")); typeText(m, "go st") }},
		{name: "browse_add_dark_120x34", w: 120, h: 34, keys: func(m *model) { press(m, kDown, kDown, kA) }},
		{name: "browse_approve_dark_120x34", w: 120, h: 34, keys: func(m *model) { press(m, kDown, kDown, kDown, kA) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := onBrowse(newFake(), tc.w, tc.h, tc.plain)
			tc.keys(m)
			frame := m.render()
			checkFrame(t, frame, tc.w, tc.h)
			golden(t, tc.name, frame)
		})
	}
}

// The sources are read once Browse shows, and again after each snapshot.
func TestBrowseReadsWhenShown(t *testing.T) {
	f := newFake()
	m := testModel(f, 120, 34, false)
	if f.brw.reads != 0 {
		t.Fatalf("read %d times before Browse showed", f.brw.reads)
	}
	open(m, Browse)
	if f.brw.reads != 1 {
		t.Fatalf("read %d times on Browse", f.brw.reads)
	}
	press(m, kCtrlR)
	if f.brw.reads != 2 {
		t.Errorf("read %d times after a reload", f.brw.reads)
	}
	f.brw.err = errors.New("store busy")
	press(m, kCtrlR)
	if s := plainFrame(m); !strings.Contains(s, "Can't read the sources: store busy") {
		t.Errorf("a failed read:\n%s", s)
	}
}

// The search keeps the items that match every word in any case; q is text
// while typing, esc clears the search. Repositories' own files show on h,
// and t shows one kind.
func TestBrowseFilter(t *testing.T) {
	f := newFake()
	m := onBrowse(f, 120, 34, false)
	s := plainFrame(m)
	if !strings.Contains(s, "10 items") || strings.Contains(s, "README.md") || !strings.Contains(s, "dotfiles: first 1,000 files only") {
		t.Fatalf("Browse:\n%s", s)
	}
	press(m, srcKey("/"))
	typeText(m, "GO q")
	if s := plainFrame(m); !strings.Contains(s, "/ GO q") || !strings.Contains(s, "Nothing matches.") || m.quitting ||
		!strings.Contains(s, "dotfiles: first 1,000 files only") {
		t.Fatalf("q while typing:\n%s", s)
	}
	press(m, tea.KeyPressMsg{Code: tea.KeyBackspace}, tea.KeyPressMsg{Code: tea.KeyBackspace}, kEnter)
	s = plainFrame(m)
	if !strings.Contains(s, "2 of 10 items") || !strings.Contains(s, "go/style.md") || strings.Contains(s, "global/english.md") {
		t.Fatalf("search go:\n%s", s)
	}
	press(m, kEsc)
	if s := plainFrame(m); !strings.Contains(s, "10 items") || !m.onScreen {
		t.Fatalf("esc clears the search and stays on the screen:\n%s", s)
	}
	press(m, srcKey("h"))
	if s := plainFrame(m); !strings.Contains(s, "11 items") || !strings.Contains(s, "README.md") {
		t.Errorf("h:\n%s", s)
	}
	press(m, srcKey("t"), srcKey("t"))
	if s := plainFrame(m); !strings.Contains(s, "2 of 11 items") || !strings.Contains(s, "kind  skills") {
		t.Errorf("t t:\n%s", s)
	}
	press(m, srcKey("/"))
	typeText(m, "staging")
	press(m, kEnter)
	if s := plainFrame(m); !strings.Contains(s, "1 of 11 items") || !strings.Contains(s, "deploy") {
		t.Errorf("a skill's description matches:\n%s", s)
	}

	// An item whose name matches comes before one whose title does.
	press(m, kEsc, srcKey("t"), srcKey("t"), srcKey("t"), srcKey("t"), srcKey("/"))
	typeText(m, "checks")
	s = plainFrame(m)
	if i, j := strings.Index(s, "skills/deploy/checks.md"), strings.Index(s, "✦  deploy"); !strings.Contains(s, "2 of 11 items") || i < 0 || j < i {
		t.Errorf("name matches first:\n%s", s)
	}
}

// enter previews a file; a over a binding that already adds the item
// adds nothing, and on another binding adds it.
func TestBrowseAdd(t *testing.T) {
	f := newFake()
	m := onBrowse(f, 120, 34, false)
	press(m, srcKey("/"))
	typeText(m, "testing")
	press(m, kEnter, kEnter)
	if s := dialogText(m); !slices.Equal(f.brw.files, []string{"team-ctx:go/testing.md"}) || !strings.Contains(s, "Use gofmt.") || !strings.Contains(s, "from team-ctx · 22 bytes") {
		t.Fatalf("preview %v:\n%s", f.brw.files, s)
	}
	press(m, kEsc, kA)
	s := dialogText(m)
	if !strings.Contains(s, "Add team-ctx:go/testing.md to the end of a binding's instructions.") || !strings.Contains(s, "▌ everywhere") {
		t.Fatalf("add dialog:\n%s", s)
	}
	f.brw.addErr = errors.New("the binding everywhere isn't written as a block map")
	press(m, kEnter)
	if s := dialogText(m); !strings.Contains(s, "✕ the binding everywhere isn't written as a block map") || len(f.brw.added) > 0 {
		t.Fatalf("a failed add:\n%s", s)
	}
	press(m, kDown, kEnter)
	if !slices.Equal(f.brw.added, []string{"go-repos team-ctx:go/testing.md"}) || len(m.dialogs) > 0 {
		t.Fatalf("added %v, dialogs %d", f.brw.added, len(m.dialogs))
	}
	if s := plainFrame(m); !strings.Contains(s, "added team-ctx:go/testing.md to go-repos") || !strings.Contains(s, "used by   go-repos") {
		t.Errorf("after the add:\n%s", s)
	}

	// go/style.md: go-repos already adds it, and enter there adds nothing.
	press(m, kEsc, kDown, kDown, kDown, kDown, kDown, kA, kDown, kEnter)
	if len(f.brw.added) != 1 {
		t.Errorf("added to a binding that already adds it: %v", f.brw.added)
	}
}

// A reload keeps the selected item, also when another kind has its name.
func TestBrowseReloadKeepsSelection(t *testing.T) {
	f := newFake()
	review := BrowseItem{Kind: Collection, Source: NewLine("team-ctx"), Name: NewLine("review"), Ref: "team-ctx:review"}
	f.brw.data.Items = append([]BrowseItem{review}, f.brw.data.Items...)
	m := onBrowse(f, 120, 34, false)
	press(m, kDown, kDown, kDown, kCtrlR)
	if s := plainFrame(m); !strings.Contains(s, "type      skill") || !strings.Contains(s, "Review a change against the team's rules") {
		t.Errorf("after a reload:\n%s", s)
	}
}

// The card shows the start of a collection's text; enter shows all of it.
func TestBrowseCollection(t *testing.T) {
	f := newFake()
	m := onBrowse(f, 120, 34, false)
	s := plainFrame(m)
	for _, want := range []string{"# What every Go service needs.", "  skills: [deploy, review]", "type      collection", "used by   go-repos"} {
		if !strings.Contains(s, want) {
			t.Errorf("collection card without %q:\n%s", want, s)
		}
	}
	press(m, kEnter)
	if s := dialogText(m); !strings.Contains(s, "mcp-servers: [jira]") || len(f.brw.files) > 0 {
		t.Errorf("collection preview, files read %v:\n%s", f.brw.files, s)
	}
}

// Text from a source is escaped in the add dialog.
func TestBrowseAddEscapes(t *testing.T) {
	f := newFake()
	evil := "x\x1b]52;c;aGk=\x07.md"
	f.brw.data.Items = []BrowseItem{{Kind: Instruction, Source: NewLine("team"), Name: NewLine(evil), Ref: "team:" + evil}}
	m := onBrowse(f, 120, 34, false)
	press(m, kA)
	if frame := m.render(); strings.Contains(frame, "\x1b]52") || !strings.Contains(dialogText(m), `team:x\u001b]52;c;aGk=\u0007.md`) {
		t.Errorf("not escaped:\n%s", dialogText(m))
	}
}

// An unapproved server goes to its approval on MCP servers; a repo set
// can't be added.
func TestBrowseApproveServer(t *testing.T) {
	f := newFake()
	m := onBrowse(f, 120, 34, false)
	press(m, kDown, kDown, kDown, kDown, kA)
	if len(m.dialogs) > 0 {
		t.Fatalf("a dialog on a repo set: %s", dialogText(m))
	}
	press(m, kUp, kA)
	if s := dialogText(m); !strings.Contains(s, "team-ctx:jira isn't approved on this machine") {
		t.Fatalf("approve dialog:\n%s", s)
	}
	press(m, kEnter)
	if m.cur != MCP || len(f.brw.added) > 0 {
		t.Fatalf("on %s, added %v", def(m.cur).title, f.brw.added)
	}
}
