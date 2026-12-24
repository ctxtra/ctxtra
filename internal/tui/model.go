package tui

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/ctxtra/ctxtra/internal/tui/theme"
)

// The smallest terminal the TUI draws in.
const minWidth, minHeight = 90, 26

// menuWidth is the width of the menu on the left.
const menuWidth = 20

// model is the shell: the header, the menu, the current screen, the key
// bar, and the dialogs over them.
type model struct {
	app  *app
	w, h int
	// plain is NO_COLOR; light is a light terminal background.
	plain, light bool

	snap    *Snapshot
	loadErr error
	counts  map[ScreenID]int
	// loading is set while a snapshot is read; again asks for one more read
	// after it, so reloads never overlap.
	loading, again bool

	screens map[ScreenID]Screen
	cur     ScreenID
	// started is set once the first snapshot chose the first screen.
	started bool
	// onScreen is set while the screen has the keyboard, not the menu.
	onScreen     bool
	cursorHidden bool
	// start is set once a snapshot had no agent set up: Get started is then
	// in the menu until the app quits, so that it stays after its setup.
	start   bool
	dialogs []dialog
	// quitting is set once the user quit while writes ran: the app ends when
	// they end, or after quitWait.
	quitting bool
	quitWait time.Duration
	// ticking is set while the About wordmark's tick runs.
	ticking bool
}

// quitWait is how long quitting waits for writes, in case one is stuck.
const quitWait = 10 * time.Second

// quitDeadlineMsg ends the wait for writes.
type quitDeadlineMsg struct{}

func newModel(a *app, noColor bool) *model {
	m := &model{app: a, plain: noColor, screens: map[ScreenID]Screen{}, quitWait: quitWait}
	for _, d := range screens {
		m.screens[d.id] = d.make(a)
	}
	return m
}

// tickMsg redraws the ages that screens show.
type tickMsg struct{}

func tick() tea.Cmd { return tea.Tick(time.Minute, func(time.Time) tea.Msg { return tickMsg{} }) }

type cursorBlinkMsg struct{}

func cursorBlink() tea.Cmd {
	return tea.Tick(550*time.Millisecond, func(time.Time) tea.Msg { return cursorBlinkMsg{} })
}

func (m *model) Init() tea.Cmd {
	m.loading = true
	cmds := []tea.Cmd{m.app.load(), tick()}
	if !m.plain {
		cmds = append(cmds, tea.RequestBackgroundColor, cursorBlink())
	}
	return tea.Batch(cmds...)
}

func (m *model) palette() theme.Palette {
	switch {
	case m.plain:
		return theme.Plain()
	case m.light:
		return theme.Light()
	}
	return theme.Dark()
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		return m, nil
	case tea.BackgroundColorMsg:
		m.light = !msg.IsDark()
		return m, nil
	case snapshotMsg:
		cmd := m.loaded(msg)
		m.loading = false
		if m.again {
			m.again, m.loading = false, true
			return m, tea.Batch(cmd, m.app.load())
		}
		return m, cmd
	case reloadMsg:
		if m.loading {
			m.again = true
			return m, nil
		}
		m.loading = true
		return m, m.app.load()
	case updatesMsg:
		_, cmd := m.Update(reloadMsg{})
		return m, tea.Batch(cmd, m.app.checkUpdates(msg.seen))
	case tickMsg:
		return m, tick()
	case cursorBlinkMsg:
		if m.plain {
			return m, nil
		}
		m.cursorHidden = !m.cursorHidden && len(m.dialogs) == 0 && !m.quitting
		return m, cursorBlink()
	case markTickMsg:
		// The tick ends once About isn't shown.
		a := m.screens[About].(*about)
		if m.cur != About || m.plain {
			m.ticking = false
			a.stopMark()
			return m, nil
		}
		a.tick(msg)
		return m, markTickCmd()
	case writeDoneMsg:
		delete(m.app.writes, msg.id)
		_, cmd := m.Update(msg.msg)
		if m.quitting && len(m.app.writes) == 0 {
			return m, tea.Quit
		}
		return m, cmd
	case quitDeadlineMsg:
		return m, tea.Quit
	case goToMsg:
		if !m.visible(msg.screen) {
			return m, nil
		}
		m.cur, m.onScreen = msg.screen, true
		cmd, _ := m.screens[msg.screen].Update(msg)
		return m, tea.Batch(cmd, m.opened())
	case openDialogMsg:
		m.dialogs = append(m.dialogs, msg.d)
		return m, msg.then
	case closeDialogMsg:
		// Wherever it is: a dialog opened above it doesn't keep it open.
		m.dialogs = slices.DeleteFunc(m.dialogs, func(d dialog) bool { return d == msg.d })
		return m, nil
	case tea.KeyPressMsg:
		return m, m.key(msg)
	}
	// Results of commands go to every screen and dialog: each takes its
	// own, wherever the user is now.
	var cmds []tea.Cmd
	for _, d := range screens {
		cmd, _ := m.screens[d.id].Update(msg)
		cmds = append(cmds, cmd)
	}
	for _, d := range m.dialogs {
		cmd, _ := d.Update(msg)
		cmds = append(cmds, cmd)
	}
	return m, tea.Batch(cmds...)
}

// refresher is a screen that reads more of its own after each snapshot.
type refresher interface {
	Refresh() tea.Cmd
}

// loaded takes a new snapshot. The first one chooses the first screen.
func (m *model) loaded(msg snapshotMsg) tea.Cmd {
	if msg.err != nil {
		m.loadErr = msg.err
		return nil
	}
	m.snap, m.loadErr = msg.snap, nil
	var cmds []tea.Cmd
	for _, d := range screens {
		m.screens[d.id].Load(m.snap)
		if r, ok := m.screens[d.id].(refresher); ok {
			cmds = append(cmds, r.Refresh())
		}
	}
	m.counts = counts(attention(m.snap))
	m.start = m.start || m.snap.NoAgentSetUp
	if !m.started {
		m.started = true
		// From what the first snapshot saw, so that no result is missed.
		cmds = append(cmds, m.app.checkUpdates(m.snap.UpdatesSeen))
		m.cur = Sources
		if m.start {
			// Get started's keys work at once.
			m.cur, m.onScreen = Start, true
		}
	}
	return tea.Batch(cmds...)
}

// key handles a key press: the dialog on top or the screen with the
// keyboard gets it first, then the shell's keys.
func (m *model) key(k tea.KeyPressMsg) tea.Cmd {
	if m.quitting {
		return nil
	}
	if key.Matches(k, keyInterrupt) {
		return m.quit()
	}
	// Nothing changes unseen while the window is too small. q quits only
	// from the menu, as a text field on the screen or in a dialog takes it.
	if m.tooSmall() {
		if key.Matches(k, keyQuit) && !m.onScreen && len(m.dialogs) == 0 {
			return m.quit()
		}
		return nil
	}
	if n := len(m.dialogs); n > 0 {
		d := m.dialogs[n-1]
		if cmd, used := d.Update(k); used {
			return cmd
		}
		_, help := d.(*helpDialog)
		switch {
		case key.Matches(k, keyReload):
			return reload
		case key.Matches(k, keyClose), help && key.Matches(k, keyHelp):
			m.dialogs = m.dialogs[:n-1]
			if c, ok := d.(closer); ok {
				return c.Close()
			}
		case key.Matches(k, keyQuit):
			return m.quit()
		}
		return nil
	}
	if m.onScreen && m.started {
		if cmd, used := m.screens[m.cur].Update(k); used {
			return cmd
		}
	}
	switch {
	case key.Matches(k, keyQuit):
		return m.quit()
	case key.Matches(k, keyHelp):
		var ks []key.Binding
		if m.started {
			ks = m.screens[m.cur].Keys()
		}
		// At once, not through a command, so that a ? right after it
		// closes it.
		m.dialogs = append(m.dialogs, &helpDialog{screen: ks})
		return nil
	case key.Matches(k, keyReload):
		return reload
	case !m.started:
	case m.onScreen && key.Matches(k, keyBack, keySwitch):
		m.onScreen = false
	case !m.onScreen && key.Matches(k, keyUp):
		m.move(-1)
		return m.opened()
	case !m.onScreen && key.Matches(k, keyDown):
		m.move(1)
		return m.opened()
	case !m.onScreen && key.Matches(k, keyOpen, keySwitch):
		m.onScreen = true
	}
	return nil
}

// opener is a screen with a background read when it becomes visible.
type opener interface{ Open() tea.Cmd }

// opened starts what the screen just shown needs: its background read, and
// on About the wordmark's tick.
func (m *model) opened() tea.Cmd {
	var cmd tea.Cmd
	if s, ok := m.screens[m.cur].(opener); ok {
		cmd = s.Open()
	}
	if m.cur == About && !m.plain && !m.ticking {
		m.ticking = true
		cmd = tea.Batch(cmd, markTickCmd())
	}
	return cmd
}

// quit ends the app, once the writes in flight end: a write cut off can
// leave a change half made.
func (m *model) quit() tea.Cmd {
	// Keys that arrive before Bubble Tea ends start nothing.
	m.quitting = true
	if len(m.app.writes) == 0 {
		return tea.Quit
	}
	return tea.Tick(m.quitWait, func(time.Time) tea.Msg { return quitDeadlineMsg{} })
}

// move selects the screen dir items up or down the menu.
func (m *model) move(dir int) {
	order := slices.DeleteFunc(menuOrder(m.start), func(id ScreenID) bool { return id == separator })
	i := slices.Index(order, m.cur) + dir
	if i >= 0 && i < len(order) {
		m.cur = order[i]
	}
}

// visible reports whether the screen id is in the menu.
func (m *model) visible(id ScreenID) bool { return screenVisible(id) && (id != Start || m.start) }

func (m *model) tooSmall() bool { return m.w < minWidth || m.h < minHeight }

func (m *model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	return v
}

// render draws the whole terminal.
func (m *model) render() string {
	if m.tooSmall() {
		if m.quitting {
			return "quitting when the writes end…"
		}
		return fmt.Sprintf("make the window at least %d×%d", minWidth, minHeight)
	}
	p := m.palette()
	if m.quitting {
		return strings.Join(drawDialog(p, m.frame(p.Under(), true), &finishing{m.app}, m.w, m.h, true), "\n")
	}
	if len(m.dialogs) == 0 {
		return strings.Join(m.frame(p, false), "\n")
	}
	lines := m.frame(p.Under(), true)
	for i, d := range m.dialogs {
		lines = drawDialog(p, lines, d, m.w, m.h, i == len(m.dialogs)-1)
	}
	return strings.Join(lines, "\n")
}

// frame draws the shell and the screen: the menu at the left, and the
// header, the title row, the screen and the key bar at the right. Under a
// dialog it is drawn dimmed, and the dialog has its own key bar: without
// colors, the screen's key bar is left out.
func (m *model) frame(p theme.Palette, under bool) []string {
	bg := p.Bg
	cw := m.w - menuWidth - 6
	ch := m.h - 7
	title, sub, right := "", "", ""
	var body []string
	switch {
	case m.loadErr != nil && m.snap == nil:
		body = m.failed(p, cw)
	case !m.started:
		body = []string{theme.Row(cw, bg, theme.Paint("  Reading ctxtra's state…", p.Dim, bg, false))}
	default:
		s := m.screens[m.cur]
		title = def(m.cur).title
		sub, right = s.Status(p)
		screenPalette := p
		screenPalette.CursorHidden = m.onScreen && !under && m.cursorHidden
		body = s.View(screenPalette, cw, ch)
		if m.loadErr != nil {
			body = append(m.failed(p, cw), body...)
		}
	}
	tl := theme.Split(theme.Paint(title, p.Text, bg, true)+theme.Space(3, bg)+sub, right, cw, bg)
	main := []string{theme.Space(cw, bg), m.header(p, cw), theme.Space(cw, bg), tl, theme.Space(cw, bg)}
	main = append(main, theme.Block(body, cw, ch, bg)...)
	kb := m.keyBar(p, cw)
	if under && p.Plain {
		kb = theme.Space(cw, bg)
	}
	main = append(main, kb, theme.Space(cw, bg))
	return theme.HJoin(m.menu(p), theme.Block(theme.Indent(main, 3, 3, bg), m.w-menuWidth, m.h, bg))
}

// failed says that the snapshot couldn't be read.
func (m *model) failed(p theme.Palette, w int) []string {
	msg := NewLine(m.loadErr.Error()).String()
	return []string{
		theme.Row(w, p.Bg, theme.Paint("  ✕ ", p.Err, p.Bg, true), theme.Paint("Can't read ctxtra's state: "+msg, p.Err, p.Bg, false)),
		theme.Row(w, p.Bg, theme.Paint("    ctrl+r", p.Detail, p.Bg, true), theme.Paint(" tries again", p.Sub, p.Bg, false)),
		theme.Space(w, p.Bg),
	}
}

// header is the folder, its repository and the active profiles at the
// left; the version and a newer release at the right.
func (m *model) header(p theme.Palette, w int) string {
	bg := p.Bg
	if m.snap == nil {
		return theme.Space(w, bg)
	}
	h := m.snap.Header
	right := theme.Paint(h.Version.String(), p.Dim, bg, false)
	if !h.Release.Empty() {
		right += theme.Space(2, bg) + theme.Paint("↑ "+h.Release.String(), p.Detail, bg, true)
	}
	names := make([]string, len(h.Profiles))
	for i, n := range h.Profiles {
		names[i] = n.String()
	}
	folder, repo, profiles := h.Folder.String(), h.Repo.String(), strings.Join(names, ", ")
	gaps := 0
	if repo != "" {
		gaps += 2
	}
	if profiles != "" {
		gaps += 5
	}
	// The right side always shows. The left fields share the rest: the
	// longest loses a cell at a time, so that each stays recognizable. The
	// folder and the repository keep their end, the profiles their start.
	ws := []int{theme.Width(folder), theme.Width(repo), theme.Width(profiles)}
	for avail := w - theme.Width(right) - 2 - gaps; ws[0]+ws[1]+ws[2] > avail; {
		i := 0
		for j := range ws {
			if ws[j] > ws[i] {
				i = j
			}
		}
		if ws[i] <= 8 {
			break
		}
		ws[i]--
	}
	left := theme.Paint(cutStart(folder, ws[0]), p.Text, bg, true)
	if repo != "" {
		left += theme.Paint("  "+cutStart(repo, ws[1]), p.Dim, bg, false)
	}
	if profiles != "" {
		left += theme.Paint("   ◆ ", p.Detail, bg, true) + theme.Paint(ansi.Truncate(profiles, ws[2], "…"), p.Text, bg, false)
	}
	return theme.Split(left, right, w, bg)
}

// cutStart cuts s to w cells from its start, with … for what is left out.
func cutStart(s string, w int) string {
	if n := theme.Width(s); n > w {
		return "…" + ansi.TruncateLeft(s, n-w+1, "")
	}
	return s
}

// ago is a short age: 4m, 3h, 2d.
func ago(d time.Duration) string {
	switch {
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d.Hours()))
	}
	return fmt.Sprintf("%dd", int(d.Hours()/24))
}

// menu is the menu, m.h lines: the wordmark, then the screens with their
// counts, in groups.
func (m *model) menu(p theme.Palette) []string {
	bg, sb := p.Panel, p.Sel
	w := menuWidth
	out := []string{theme.Space(w, bg), theme.Row(w, bg, theme.Space(3, bg), p.Mark(bg)), theme.Space(w, bg)}
	if m.started {
		for _, id := range menuOrder(m.start) {
			if id == separator {
				out = append(out, theme.Space(w, bg))
				continue
			}
			name, badge := def(id).title, badge(id, m.counts[id])
			if badge != "" {
				badge += " "
			}
			if id != m.cur {
				out = append(out, theme.Space(1, bg)+theme.Split(theme.Paint("  "+name, p.Sub, bg, false), theme.Paint(badge, p.Detail, bg, true), w-2, bg)+theme.Space(1, bg))
				continue
			}
			bar := p.Accent
			if m.onScreen || len(m.dialogs) > 0 {
				bar = p.Dim
			}
			cursor := "▎"
			if !m.plain && !m.onScreen && len(m.dialogs) == 0 && !m.quitting && m.cursorHidden {
				cursor = " "
			}
			item := theme.Split(theme.Paint(cursor, bar, sb, true)+theme.Paint(" "+name, p.Text, sb, true), theme.Paint(badge, p.Detail, sb, true), w-2, sb)
			if p.Plain {
				item = theme.Reverse(item)
				if m.onScreen {
					item = theme.Split("> "+name, badge, w-2, nil)
				}
			}
			out = append(out, theme.Space(1, bg)+item+theme.Space(1, bg))
		}
	}
	return theme.Block(out, w, m.h, bg)
}

// barKeyer is a screen whose key bar has fewer keys than its key help:
// it shows the others beside what they are for.
type barKeyer interface{ BarKeys() []key.Binding }

// keyBar is the keys of what has the keyboard: the menu or the screen.
// When they don't fit in w cells, the gaps between them get narrower; when
// they still don't fit, keys give way, the least needed first: ↑↓ move,
// esc menu, then the screen's other keys from the last, and its enter key
// last. ? keys and q quit stay, and ? lists them all.
func (m *model) keyBar(p theme.Palette, w int) string {
	if !m.onScreen || !m.started {
		return keyBar(p, w, []key.Binding{keyMove, keyOpen, keyHelp, keyQuit}, 4)
	}
	s := m.screens[m.cur]
	ks := s.Keys()
	if b, ok := s.(barKeyer); ok {
		ks = b.BarKeys()
	}
	ks = append(slices.Clone(ks), key.NewBinding(key.WithKeys("esc"), key.WithHelp("esc", "menu")), keyHelp, keyQuit)
	for {
		for gap := 4; gap >= 3; gap-- {
			if keyBarWidth(ks, gap) <= w {
				return keyBar(p, w, ks, gap)
			}
		}
		i := leastNeeded(ks)
		if i < 0 {
			return keyBar(p, w, ks, 3)
		}
		ks = slices.Delete(ks, i, i+1)
	}
}

// leastNeeded is the index of the key of ks that gives way first in a key
// bar that doesn't fit, -1 when only ? and q are left.
func leastNeeded(ks []key.Binding) int {
	for _, name := range []string{"↑↓", "esc"} {
		if i := slices.IndexFunc(ks, func(k key.Binding) bool { return k.Help().Key == name }); i >= 0 {
			return i
		}
	}
	primary := -1
	for i := len(ks) - 1; i >= 0; i-- {
		switch h := ks[i].Help().Key; {
		case h == "?" || h == "q":
		case slices.Contains(ks[i].Keys(), "enter"):
			primary = i
		default:
			return i
		}
	}
	return primary
}

// keyBarWidth is the width of ks in a key bar with gap spaces between them.
func keyBarWidth(ks []key.Binding, gap int) int {
	n := gap * max(len(ks)-1, 0)
	for _, k := range ks {
		h := k.Help()
		n += theme.Width(h.Key) + 1 + theme.Width(h.Desc)
	}
	return n
}

func keyBar(p theme.Palette, w int, ks []key.Binding, gap int) string {
	bg := p.Bg
	var parts []string
	for i, k := range ks {
		h := k.Help()
		after := gap
		if i == len(ks)-1 {
			// The last key's gap only pads: it never pushes the key out.
			after = min(gap, max(w-keyBarWidth(ks, gap), 0))
		}
		parts = append(parts, theme.Paint(h.Key, p.Detail, bg, true)+theme.Paint(" "+h.Desc+strings.Repeat(" ", after), p.Sub, bg, false))
	}
	return theme.Row(w, bg, parts...)
}
