package editor

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/text/find"
	"github.com/vivaui/viva/ui"
)

type searchResultGroup struct {
	tab       *editorTab
	pane      *editorPane
	source    string
	editor    *text.Editor
	revision  uint64
	matches   []text.Span
	stream    *largeSearchResults
	lines     []searchResultLine
	collapsed bool
	truncated bool
}

func (g searchResultGroup) count() int {
	if g.stream != nil {
		return len(g.stream.hits)
	}
	return len(g.matches)
}

func (g searchResultGroup) name() string {
	if g.tab.doc.path != "" {
		return g.tab.doc.path
	}
	return g.tab.title() + "（未保存）"
}

// Offsets are in the decoded text. Large-file hits keep their original navigation
// offsets separately so multiple hits on one displayed line can still be visited.
type searchResultLine struct {
	number, column            int
	first, end                int
	sourceStart, sourceEnd    int
	offset                    int64
	excerpt                   string
	cells                     int
	clippedLeft, clippedRight bool
	marks                     []text.Span
}

const searchResultExcerptBytes = 1024

func newSearchResultLine(number, column, first int, offset int64, prefix, suffix string, continued bool) searchResultLine {
	if end := strings.IndexByte(suffix[:min(len(suffix), searchResultExcerptBytes+1)], '\n'); end >= 0 {
		suffix = suffix[:end]
	}
	left := 0
	if len(prefix)+len(suffix) > searchResultExcerptBytes {
		left = max(0, len(prefix)-120)
		for left < len(prefix) && !utf8.RuneStart(prefix[left]) {
			left++
		}
	}
	prefix = prefix[left:]
	right := min(len(suffix), searchResultExcerptBytes-len(prefix))
	for right < len(suffix) && !utf8.RuneStart(suffix[right]) {
		right--
	}
	clipped := right < len(suffix)
	value := strings.TrimSuffix(prefix+suffix[:right], "\r")
	if prefix == "" || right == 0 {
		// A single slice could otherwise keep the whole source allocation alive.
		value = strings.Clone(value)
	}
	cells := 0
	for _, ch := range value {
		if ch == '\t' {
			cells += 4
		} else {
			cells += text.CellWidth(ch)
		}
	}
	return searchResultLine{number: number, column: column, first: first, end: first, offset: offset - int64(len(prefix)), excerpt: value, cells: cells,
		clippedLeft: continued || left > 0, clippedRight: clipped}
}

func (line *searchResultLine) addHit(index int, start, end int64) {
	line.end = index + 1
	from, to := start-line.offset, end-line.offset
	length := int64(len(line.excerpt))
	if from > length {
		// A match on the LF in CRLF can be one byte after the excerpt.
		if line.clippedRight || from > length+1 {
			return
		}
		from = length
	}
	if to < 0 {
		return
	}
	mark := text.Span{Start: int(max(0, from)), End: int(min(length, to))}
	if mark.Start == mark.End {
		line.cells++
	}
	line.marks = append(line.marks, mark)
}

func (g *searchResultGroup) collectLines() {
	line, start, end := 1, 0, 0
	for i, hit := range g.matches {
		if i == 0 || hit.Start > end {
			scanned := g.source[start:hit.Start]
			line += strings.Count(scanned, "\n")
			if last := strings.LastIndexByte(scanned, '\n'); last >= 0 {
				start += last + 1
			}
			end = len(g.source)
			if next := strings.IndexByte(g.source[hit.Start:], '\n'); next >= 0 {
				end = hit.Start + next
			}
			prefix := g.source[start:hit.Start]
			row := newSearchResultLine(line, utf8.RuneCountInString(prefix)+1, i, int64(hit.Start), prefix, g.source[hit.Start:end], false)
			row.sourceStart, row.sourceEnd = start, end
			g.lines = append(g.lines, row)
		}
		g.lines[len(g.lines)-1].addHit(i, int64(hit.Start), int64(hit.End))
	}
}

type searchResultRow struct {
	run         int // 0 is the current run, positive values index the history
	group, line int // group -1 for the query, line -1 for a file heading
}

type searchResultRun struct {
	query     string
	options   searchOptions
	groups    []searchResultGroup
	total     int
	files     int
	truncated bool
	collapsed bool
}

const (
	searchHistoryRunLimit    = 11
	searchHistoryMatchLimit  = 60_000
	searchHistorySourceLimit = 48 << 20
)

type searchResults struct {
	searchResultRun
	history                  []searchResultRun
	open, allOpen            bool
	fixed                    bool
	origin                   *editorTab
	pane                     *editorPane
	scope                    *documentSearchScope
	rows                     []searchResultRow
	dirty                    bool
	panelCollapsed           bool
	refreshAt, refreshBy     time.Duration
	panelBounds              gfx.Rect
	lineDigits, previewCells int
	cellWidth                float32
	resetHorizontal          bool
	scroll, scrollX          float32
	list                     ui.ListState
	selection                searchResultSelection
	jump                     searchResultJump
	split                    ui.SplitterState
}

func (r *searchResults) run(index int) *searchResultRun {
	if index == 0 {
		return &r.searchResultRun
	}
	return &r.history[index-1]
}

func (r *searchResults) hasRuns() bool { return r.query != "" || len(r.history) != 0 }

func (r *searchResults) archiveCurrent() {
	if r.query == "" {
		return
	}
	// Excerpts and matches are immutable once published. Retain their slices
	// without rescanning text or copying a large file for each new search.
	old := r.searchResultRun
	old.groups = nil
	for _, group := range r.groups {
		if group.count() > 0 {
			group.editor = nil
			old.groups = append(old.groups, group)
		}
	}
	old.collapsed = true
	r.history = append(r.history, old)
	matches, sourceBytes := 0, 0
	keep := len(r.history)
	for keep > 0 && len(r.history)-keep < searchHistoryRunLimit {
		run := r.history[keep-1]
		matches += run.total
		for _, group := range run.groups {
			sourceBytes += len(group.source)
		}
		if matches > searchHistoryMatchLimit || sourceBytes > searchHistorySourceLimit {
			break
		}
		keep--
	}
	r.history = slices.Delete(r.history, 0, keep)
}

func (r *searchResults) begin() {
	r.clearJump()
	r.open, r.collapsed, r.resetHorizontal = true, false, true
	r.panelCollapsed = false
	r.refreshAt, r.refreshBy = 0, 0
	r.scroll, r.scrollX = 0, 0
	if r.split.Ratio == 0 {
		r.split.Ratio = 0.60
	}
	r.list = ui.ListState{Name: r.rowLabel, NoTypeahead: true}
	r.list.ScrollTo(0, ui.ListStart)
}

func (m *editorApp) findAll(t *editorTab, allOpen bool) {
	if t.protection != nil || allOpen && t.search.selectionOnly {
		return
	}
	if m.startLargeDocumentSearch(t, allOpen, false) {
		return
	}
	s := &t.search
	if _, composing := s.query.Composition(); composing {
		return
	}
	s.refresh()
	if s.query.String() == "" || s.errorText != "" {
		return
	}
	r := &m.results
	r.archiveCurrent()
	r.allOpen, r.origin, r.pane, r.query, r.options = allOpen, t, s.target, s.query.String(), s.options
	r.scope = nil
	if s.selectionOnly {
		scope := s.scope
		r.scope = &scope
	}
	if m.searchBatch != nil && !m.searchBatch.replacing {
		m.searchBatch.origin.search.message = ""
		m.searchBatch = nil
	}
	r.groups = nil
	r.fixed, r.dirty = false, true
	r.begin()
	m.showDocumentSearchResults()
	r.refresh(m)
	s.close()
}

func (r *searchResults) refreshVisible(m *editorApp, canvas *gfx.Canvas) {
	if r.fixed || r.panelCollapsed {
		return
	}
	if r.dirty || !canvas.HasClock() {
		r.refresh(m)
		return
	}
	if r.allOpen {
		count := 0
		for _, tab := range m.tabs {
			if !tab.canSearchText() {
				continue
			}
			if count == len(r.groups) || r.groups[count].tab != tab {
				r.refresh(m)
				return
			}
			count++
		}
		if count != len(r.groups) {
			r.refresh(m)
			return
		}
	}
	large, changed := false, false
	for i := range r.groups {
		g := &r.groups[i]
		if !r.allOpen && (!slices.Contains(m.tabs, g.tab) || !g.tab.searchPaneVisible(g.pane)) {
			r.refresh(m)
			return
		}
		large = large || len(g.source) >= 256<<10 || g.count() >= 2000
		editor := g.pane.text
		revision := editor.TrackEdits()
		if editor != g.editor || revision != g.revision {
			changed = true
			g.editor, g.revision = editor, revision
		}
	}
	if !large {
		if changed {
			r.refresh(m)
		}
		return
	}
	now := canvas.Now()
	if changed {
		if r.refreshBy == 0 {
			r.refreshBy = now + 360*time.Millisecond
		}
		r.refreshAt = min(now+160*time.Millisecond, r.refreshBy)
	}
	if r.refreshAt != 0 {
		if wait := r.refreshAt - now; wait > 0 {
			canvas.RequestFrameIn(wait)
			return
		}
		r.refresh(m)
	}
}

func (r *searchResults) refresh(m *editorApp) {
	if r.fixed {
		return
	}
	tabs := m.tabs
	if slices.ContainsFunc(tabs, func(tab *editorTab) bool { return !tab.canSearchText() }) {
		tabs = nil
		for _, tab := range m.tabs {
			if tab.canSearchText() {
				tabs = append(tabs, tab)
			}
		}
	}
	if !r.allOpen {
		tabs = nil
		if slices.Contains(m.tabs, r.origin) && r.origin.searchPaneVisible(r.pane) {
			tabs = []*editorTab{r.origin}
		}
	}
	changed := r.dirty || len(tabs) != len(r.groups)
	for i, t := range tabs {
		p := t.source
		if !r.allOpen {
			p = r.pane
		}
		if _, composing := p.text.Composition(); composing {
			return
		}
		if i >= len(r.groups) || r.groups[i].tab != t || r.groups[i].pane != p || r.groups[i].source != p.text.String() {
			changed = true
		}
	}
	if !changed {
		r.refreshAt, r.refreshBy = 0, 0
		return
	}
	query, err := r.options.compile(r.query)
	if err != nil {
		return
	}
	groups := make([]searchResultGroup, len(tabs))
	previous := make(map[*editorTab]*searchResultGroup, len(r.groups))
	for i := range r.groups {
		previous[r.groups[i].tab] = &r.groups[i]
	}
	// Reserve one row per *matching* file. Probe only changed files and stop
	// at the first hit. A file with no hits should not consume a slot.
	remaining := 0
	for i, t := range tabs {
		p := t.source
		if !r.allOpen {
			p = r.pane
		}
		g := &groups[i]
		g.tab, g.pane, g.source = t, p, p.text.String()
		old := previous[t]
		if old != nil {
			g.collapsed = old.collapsed
		}
		if !r.dirty && r.scope == nil && old != nil && old.pane == p && old.source == g.source {
			*g = *old
		} else if len(tabs) > 1 {
			for range query.All(g.source) {
				g.truncated = true
				break
			}
		} else {
			g.truncated = true
		}
		g.editor, g.revision = p.text, p.text.TrackEdits()
		if g.truncated || len(g.matches) > 0 {
			remaining++
		}
	}
	r.total, r.truncated = 0, false
	for i := range groups {
		g := &groups[i]
		if !g.truncated && len(g.matches) == 0 {
			continue
		}
		remaining--
		limit := max(1, find.DefaultLimit-r.total-remaining)
		if len(g.matches) > limit || g.truncated && len(g.matches) < limit {
			bounds, valid := text.Span{End: len(g.source)}, true
			if r.scope != nil {
				valid = r.scope.adjust(g.pane.text) && r.scope.span.End <= len(g.source)
				bounds = r.scope.span
			}
			g.matches, g.lines, g.truncated = nil, nil, false
			if valid {
				g.matches, g.truncated = searchMatchesIn(query, nil, g.source, bounds, limit)
				g.collectLines()
			}
		}
		r.total += len(g.matches)
		r.truncated = r.truncated || g.truncated
	}
	r.groups, r.dirty = groups, false
	r.refreshAt, r.refreshBy = 0, 0
	r.buildRows()
}

func (r *searchResults) buildRows() {
	r.selection = searchResultSelection{}
	r.rows = r.rows[:0]
	r.lineDigits, r.previewCells = 1, 0
	if r.query != "" || r.total != 0 {
		r.appendRunRows(0)
	}
	for index := len(r.history); index > 0; index-- {
		r.appendRunRows(index)
	}
}

func (r *searchResults) appendRunRows(index int) {
	run := r.run(index)
	run.files = 0
	r.rows = append(r.rows, searchResultRow{run: index, group: -1, line: -1})
	for i, g := range run.groups {
		if len(g.lines) == 0 {
			continue
		}
		run.files++
		if run.collapsed {
			continue
		}
		r.rows = append(r.rows, searchResultRow{run: index, group: i, line: -1})
		if g.collapsed {
			continue
		}
		r.lineDigits = max(r.lineDigits, len(strconv.Itoa(g.lines[len(g.lines)-1].number)))
		for j, line := range g.lines {
			r.rows = append(r.rows, searchResultRow{run: index, group: i, line: j})
			cells := line.cells
			if line.clippedLeft {
				cells++
			}
			if line.clippedRight {
				cells++
			}
			if count := line.end - line.first; count > len(line.marks) {
				cells += 12
			}
			r.previewCells = max(r.previewCells, cells)
		}
	}
}

func (r *searchResults) rowLabel(index int) string {
	row := r.rows[index]
	run := r.run(row.run)
	if row.group < 0 {
		return "结果搜索词 " + run.query
	}
	group := run.groups[row.group]
	if row.line < 0 {
		return "结果分组 " + group.tab.title()
	}
	line := group.lines[row.line]
	return fmt.Sprintf(uiText("结果 %s 行 %d 列 %d"), group.tab.title(), line.number, line.column)
}

func (m *editorApp) chooseSearchResult(index int) {
	r := &m.results
	if index < 0 || index >= len(r.rows) {
		return
	}
	row := r.rows[index]
	run := r.run(row.run)
	if row.group < 0 {
		if run.total > 0 {
			run.collapsed = !run.collapsed
			r.buildRows()
		}
		return
	}
	group := &run.groups[row.group]
	if row.line < 0 {
		group.collapsed = !group.collapsed
		r.buildRows()
		return
	}
	line := group.lines[row.line]
	if group.stream != nil {
		m.chooseLargeSearchResult(run, group, line.first)
		if row.run != 0 && r.jump.tab == group.tab {
			group.tab.largeText.selectedResult = -1
		}
		return
	}
	if !slices.Contains(m.tabs, group.tab) || group.source != group.pane.text.String() {
		if row.run != 0 || r.fixed {
			m.status = uiText("内容已变化，请重新查找")
		} else {
			r.refresh(m)
			m.status = uiText("搜索内容已更新，请重新选择结果")
		}
		return
	}
	r.clearJump()
	tab := group.tab
	m.activate(tab)
	if group.pane == tab.comparison {
		tab.jsonCompare = true
	} else if group.pane == tab.result {
		tab.jsonCompare = false
	}
	if tab.format() == "Markdown" && tab.markdownMode == "预览" {
		tab.markdownMode = "分屏"
	}
	s := &tab.search
	s.query.SetSelection(text.Range{Start: 0, End: s.query.RuneCount()})
	s.query.Insert(run.query)
	// Search refreshes reuse the page buffer. Never let a new query overwrite panel offsets.
	s.target, s.options, s.ready = group.pane, run.options, false
	s.searchPage = searchPage{matches: slices.Clone(group.matches), current: line.first, truncated: group.truncated}
	s.replacing = s.replacing && group.pane == tab.source
	s.reveal()
	r.recordJump(tab, group.pane)
	group.pane.view.Snapshot.Marks = group.matches
	group.pane.focus = true
	tab.source.focus = group.pane == tab.source
	m.status = fmt.Sprintf(uiText("已定位 %s · 行 %d，列 %d"), tab.title(), line.number, line.column)
}

func (m *editorApp) copySearchResults() {
	r := &m.results
	r.refresh(m)
	var out strings.Builder
	if r.query != "" {
		r.writeReport(&out)
	}
	for i := len(r.history) - 1; i >= 0; i-- {
		if out.Len() > 0 {
			out.WriteByte('\n')
		}
		r.history[i].writeReport(&out)
	}
	m.setSearchResultsClipboard(out.String())
}

func (m *editorApp) clearSearchResults() {
	r := &m.results
	r.clearJump()
	*r = searchResults{split: r.split}
	if m.searchBatch != nil && !m.searchBatch.replacing {
		m.searchBatch.origin.search.message = ""
		m.searchBatch = nil
	}
	for _, tab := range m.tabs {
		if tab.largeText != nil {
			tab.largeText.allMatches = nil
		}
	}
	m.focusActiveSource()
}

func (r *searchResultRun) writeReport(out *strings.Builder) {
	fmt.Fprintf(out, "搜索 %q · %d 个匹配\n", r.query, r.total)
	for _, g := range r.groups {
		if g.count() == 0 {
			continue
		}
		fmt.Fprintf(out, "%s (%d 个匹配)\n", g.name(), g.count())
		for _, line := range g.lines {
			fmt.Fprintf(out, "  行 %d: ", line.number)
			if g.stream == nil {
				out.WriteString(strings.TrimSuffix(g.source[line.sourceStart:line.sourceEnd], "\r"))
			} else {
				if line.clippedLeft {
					out.WriteString("…")
				}
				out.WriteString(line.excerpt)
				if line.clippedRight {
					out.WriteString("…")
				}
			}
			out.WriteByte('\n')
		}
	}
	if r.truncated {
		out.WriteString("仅包含部分匹配，可在对应文件中继续查找。\n")
	}
}

func (m *editorApp) setSearchResultsClipboard(value string) {
	if err := app.SetClipboardText(value); err != nil {
		m.fail(err)
		return
	}
	m.status = uiText("已复制搜索结果")
}

// 结果面板即使隐藏，也不能继续引用已关闭文档和其大段原文。
func (r *searchResults) removeTab(tab *editorTab) {
	if r.jump.tab == tab {
		r.jump = searchResultJump{}
	}
	changed := false
	for i := range r.history {
		if r.history[i].removeDocument(tab) {
			changed = true
			if len(r.history[i].groups) == 0 {
				r.history[i].query = ""
			}
		}
	}
	r.history = slices.DeleteFunc(r.history, func(run searchResultRun) bool {
		return run.query == ""
	})
	if r.origin == tab && len(r.groups) == 1 && r.groups[0].stream != nil {
		if len(r.history) == 0 {
			*r = searchResults{split: r.split}
			return
		}
		r.searchResultRun = searchResultRun{}
		r.origin, r.pane, r.scope, r.fixed = nil, nil, nil, true
		r.buildRows()
		return
	}
	if r.origin == tab {
		r.origin, r.pane, r.scope = nil, nil, nil
	}
	if r.searchResultRun.removeDocument(tab) {
		r.dirty = true
		changed = true
	}
	if changed {
		r.buildRows()
	}
}

func (r *searchResultRun) removeDocument(tab *editorTab) bool {
	previous := len(r.groups)
	r.groups = slices.DeleteFunc(r.groups, func(group searchResultGroup) bool { return group.tab == tab })
	if len(r.groups) == previous {
		return false
	}
	r.total, r.truncated = 0, false
	for _, group := range r.groups {
		r.total += group.count()
		r.truncated = r.truncated || group.truncated
	}
	return true
}
