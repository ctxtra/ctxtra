package tui

import (
	"fmt"
	"math"

	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
)

// The keys that scroll text, the same in every view.
var (
	keyHalfDown = key.NewBinding(key.WithKeys("ctrl+d"))
	keyHalfUp   = key.NewBinding(key.WithKeys("ctrl+u"))
	keyTop      = key.NewBinding(key.WithKeys("g"))
	keyEnd      = key.NewBinding(key.WithKeys("G"))
)

// The same keys as the key bar shows them.
var (
	keyScrollLines = key.NewBinding(key.WithKeys("up", "down", "k", "j"), key.WithHelp("↑↓", "scroll"))
	keyScrollHalf  = key.NewBinding(key.WithKeys("ctrl+d", "ctrl+u"), key.WithHelp("^d/^u", "half page"))
	keyScrollEnds  = key.NewBinding(key.WithKeys("g", "G"), key.WithHelp("g/G", "top/end"))
)

// scroll is where a view is in text longer than it.
type scroll struct {
	// off is the first line shown; page the lines that fit and total the
	// lines of the text, both at the last draw.
	off, page, total int
}

// move scrolls for k, and reports whether k is a key that scrolls.
func (s *scroll) move(k tea.KeyPressMsg) bool {
	switch {
	case key.Matches(k, keyUp):
		s.to(s.off - 1)
	case key.Matches(k, keyDown):
		s.to(s.off + 1)
	case key.Matches(k, keyHalfUp):
		s.to(s.off - s.half())
	case key.Matches(k, keyHalfDown):
		s.to(s.off + s.half())
	case key.Matches(k, keyTop):
		s.to(0)
	case key.Matches(k, keyEnd):
		s.to(math.MaxInt / 2)
	default:
		return false
	}
	return true
}

func (s *scroll) half() int { return max(s.page/2, 1) }

// last is the first line shown at the end of the text, 0 when all of it
// fits.
func (s *scroll) last() int { return max(s.total-s.page, 0) }

// to scrolls to line off. fit keeps it within the text: the text may have
// changed since the last draw.
func (s *scroll) to(off int) { s.off = max(off, 0) }

// fit takes the text's lines and those that fit at this draw, and returns
// the range to show.
func (s *scroll) fit(total, page int) (start, end int) {
	s.total, s.page = total, max(page, 0)
	s.to(min(s.off, s.last()))
	return s.off, min(s.off+s.page, total)
}

// where says which lines show, such as "rows 1–9 of 20", or is empty when
// all of them do.
func (s *scroll) where(unit string) string {
	if s.last() == 0 {
		return ""
	}
	return fmt.Sprintf("%s %d–%d of %d", unit, s.off+1, min(s.off+s.page, s.total), s.total)
}

// fullScroll is the scroll of a dialog that acts only once all of its text
// was shown. Lines that a jump skips don't count as shown.
type fullScroll struct {
	scroll
	// read is how many lines from the top were shown, without a gap, at
	// width w.
	read, w int
	// seen is set once every line was shown.
	seen bool
}

// fit is scroll.fit for text wrapped at width w: at another width the lines
// are others, so those shown before don't count.
func (s *fullScroll) fit(w, total, page int) (start, end int) {
	if w != s.w {
		s.w, s.read = w, 0
	}
	start, end = s.scroll.fit(total, page)
	if start <= s.read {
		s.read = max(s.read, end)
	}
	s.seen = s.seen || s.read >= total
	return start, end
}

// rest scrolls to the first lines not shown yet, after the last one that
// was.
func (s *fullScroll) rest() { s.to(s.read - min(s.page-1, 1)) }
