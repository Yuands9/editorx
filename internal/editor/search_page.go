package editor

import (
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/text/find"
)

// Keep a bounded set of highlights. Only crossing a page boundary needs
// another scan. Always search the original scope so anchors stay meaningful.
type searchPage struct {
	matches       []text.Span
	base, current int
	truncated     bool
}

func (page *searchPage) reset() {
	*page = searchPage{matches: page.matches[:0], current: -1}
}

// Load the page containing the first hit at or after the byte offset.
// For navigation, a negative offset selects by ordinal (-1 means last).
func (page *searchPage) load(query *find.Query, source string, bounds text.Span, offset, ordinal int) {
	page.reset()
	if offset >= 0 && offset <= bounds.Start || offset < 0 && ordinal == 0 {
		page.matches, page.truncated = searchMatchesIn(query, page.matches, source, bounds, find.DefaultLimit)
		if len(page.matches) > 0 {
			page.current = 0
		}
		return
	}
	for match := range query.All(source[bounds.Start:bounds.End]) {
		if len(page.matches) == find.DefaultLimit {
			if page.current >= 0 {
				page.truncated = true
				return
			}
			page.base += len(page.matches)
			page.matches = page.matches[:0]
		}
		match.Start += bounds.Start
		match.End += bounds.Start
		if page.current < 0 && (offset >= 0 && match.Start >= offset || offset < 0 && page.base+len(page.matches) == ordinal) {
			page.current = len(page.matches)
		}
		page.matches = append(page.matches, match)
	}
	if page.current < 0 && len(page.matches) > 0 {
		if offset < 0 && ordinal < 0 {
			page.current = len(page.matches) - 1
		} else if page.base == 0 {
			page.current = 0
		} else {
			page.load(query, source, bounds, 0, 0)
		}
	}
}

func (page *searchPage) move(query *find.Query, source string, bounds text.Span, direction int, wrap bool) bool {
	if query == nil || len(page.matches) == 0 {
		return false
	}
	// A non-wrapping replacement can leave the cursor beyond the last hit.
	if page.current < 0 {
		if direction < 0 {
			page.load(query, source, bounds, -1, -1)
			return page.current >= 0
		}
		if !wrap {
			return false
		}
		page.load(query, source, bounds, 0, 0)
		return page.current >= 0
	}
	next := page.current + direction
	if next >= 0 && next < len(page.matches) {
		page.current = next
		return true
	}
	ordinal := page.base + next
	if ordinal < 0 || next >= len(page.matches) && !page.truncated {
		if !wrap {
			return false
		}
		if page.base == 0 && !page.truncated {
			page.current = (next + len(page.matches)) % len(page.matches)
			return true
		}
		if ordinal >= 0 {
			ordinal = 0
		} else {
			ordinal = -1
		}
	}
	page.load(query, source, bounds, -1, ordinal)
	return page.current >= 0
}
