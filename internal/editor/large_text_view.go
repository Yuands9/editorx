package editor

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/text/find"
	"github.com/vivaui/viva/ui"
)

type largeTextPageTurn struct {
	index  int64
	bottom bool
	read   *ui.EffectState[largeTextPage, int]
}

type largeTextSearchPage struct {
	page   largeTextPage
	offset int64
}

type largeTextView struct {
	following          bool
	index, size, start int64
	file               os.FileInfo
	page               largeTextPage
	adjacent           [2]largeTextPage
	pageDirection      int64
	prefetch           *ui.EffectState[largeTextPage, int]
	prefetchStarted    bool
	pageTurn           *largeTextPageTurn
	lines              largeLineIndex
	indexing           *ui.EffectState[largeLineIndex, int]
	indexError         string
	indexingForEdit    bool
	editAfterIndex     func(*largeUTF8Index)
	allMatches         *ui.EffectState[largeSearchResults, int]
	highlight          string
	found              int64
	selectedResult     int
	query              ui.Field
	lastQuery, problem string
	searchOpen, focus  bool
	selecting          bool
	search             *ui.EffectState[largeTextSearchPage, int]
	edit               *ui.EffectState[largeEditOpening, int]
	afterOpen          func(bool)
	loadStore          *largeEditStorage
	editing            *largeEditView
	editSession        *largeEditSession
	resumeEdit         bool
	saving             *ui.EffectState[document, int]
	savingRevision     *largeEditRevision
	afterSave          func(bool)
	savePath           string
	replacing          *ui.EffectState[largeEditReplacement, int]
}

func (t *editorTab) startLargeText(page largeTextPage) {
	t.largeText = &largeTextView{found: -1, selectedResult: -1, pageDirection: 1}
	pane := t.source
	pane.readOnly, pane.view.Snapshot.ReadOnly, pane.view.Snapshot.LineNumbers = true, true, false
	pane.view.Snapshot.Wrap, pane.view.Snapshot.MatchBrackets = false, false
	pane.view.Pointer = t.selectLargeText
	pane.view.Scroll = t.scrollLargeTextPage
	t.applyLargeTextPage(page)
}

func (t *editorTab) applyLargeTextPage(page largeTextPage) {
	state := t.largeText
	previous, adjacent := state.page, state.adjacent
	state.index, state.size, state.start, state.problem = page.index, page.size, page.start, ""
	state.selecting = false
	state.page, state.adjacent = page, [2]largeTextPage{}
	state.prefetch, state.prefetchStarted = nil, false
	state.pageTurn = nil
	versionChanged := previous.version != (largeFileVersion{}) && page.version != (largeFileVersion{}) && previous.version != page.version
	if !sameTextFile(state.file, page.file) || versionChanged || page.encoding != t.doc.encoding {
		state.lines, state.indexError = largeLineIndex{}, ""
		if !state.following || page.encoding != t.doc.encoding || !growingLargeLog(state.file, page.file) {
			state.indexing = nil
		}
	} else {
		state.cacheAdjacent(previous)
		for _, neighbor := range adjacent {
			state.cacheAdjacent(neighbor)
		}
	}
	state.file = page.file
	if page.encoding != "" {
		t.doc.encoding, t.doc.bom = page.encoding, page.bom
	}
	t.source.setResult(page.value)
	t.source.view.Snapshot.Marks = nil
	t.source.view.Snapshot.CurrentMark = text.Span{}
	t.markLargeTextMatches()
	if page.selectionEnd > page.selectionStart {
		t.source.text.SetSelection(text.Range{Start: page.selectionStart, End: page.selectionEnd})
		start, end := t.source.text.ByteOffset(page.selectionStart), t.source.text.ByteOffset(page.selectionEnd)
		t.source.view.Snapshot.CurrentMark = text.Span{Start: start, End: end}
		t.source.view.Code.Reveal(start)
	}
}

func (t *editorTab) updateLargeTextIndex(c ui.C, visible bool, cacheDirectory string) {
	state := t.largeText
	if !visible && state.editAfterIndex == nil {
		state.indexing, state.indexingForEdit = nil, false
		return
	}
	if state.indexing == nil && (!state.following || t.doc.encoding == utf8Encoding && state.size >= largeTextThresholdFor(t.doc.path)) &&
		state.editing == nil && !state.openingEdit() && state.file != nil && state.lines.file == nil && state.indexError == "" {
		path, enc, following := t.doc.path, t.doc.encoding, state.following
		state.indexingForEdit = prepareUTF8WhileIndexing(path, enc, following)
		state.indexing = ui.NewEffect[largeLineIndex, int](func(ctx context.Context) (largeLineIndex, error) {
			return indexLargeTextWithCache(ctx, path, enc, following, cacheDirectory)
		})
	}
	job := state.indexing
	if job == nil {
		return
	}
	ui.Effect(c, job, 0)
	index, err, ready := job.Take()
	if !ready {
		return
	}
	state.indexing, state.indexingForEdit = nil, false
	switch {
	case err != nil:
		state.indexError = err.Error()
	case sameTextFile(index.file, state.file):
		state.lines = index
	case state.following && index.tail != nil && growingLargeLog(index.file, state.file) && t.diskChange != nil:
		state.lines = index
		t.diskChange.pending = true
	default:
		state.indexError = "文件已变化，请重新读取"
	}
	if start := state.editAfterIndex; start != nil {
		state.editAfterIndex = nil
		start(state.lines.utf8)
	}
}

func (state *largeTextView) cacheAdjacent(page largeTextPage) {
	direction := page.index - state.index
	if (direction == -1 || direction == 1) && page.selectionStart == page.selectionEnd &&
		page.encoding == state.page.encoding && sameTextFile(page.file, state.page.file) {
		state.adjacent[(direction+1)/2] = page
	}
}

func (t *editorTab) moveLargeText(index int64, bottom bool) {
	state := t.largeText
	if state.busyEditing() {
		return
	}
	state.following = false
	state.found, state.search, state.selectedResult = -1, nil, -1
	state.problem = ""
	target := index
	if target < 0 {
		target = largeTextPageCount(state.size) - 1
	}
	known := state.page
	direction := target - state.index
	if direction == -1 || direction == 1 {
		cached := state.adjacent[(direction+1)/2]
		if cached.file != nil {
			known = cached
		}
	}
	path, encoding := t.doc.path, t.doc.encoding
	state.pageTurn = &largeTextPageTurn{index: index, bottom: bottom,
		read: ui.NewEffect[largeTextPage, int](func(ctx context.Context) (largeTextPage, error) {
			if err := ctx.Err(); err != nil {
				return largeTextPage{}, err
			}
			return readLargeTextPageWithCache(path, index, -1, "", encoding, known)
		}),
	}
}

func (state *largeTextView) requestedPage() int64 {
	if turn := state.pageTurn; turn != nil {
		if turn.index < 0 {
			return largeTextPageCount(state.size) - 1
		}
		return turn.index
	}
	return state.index
}

func (t *editorTab) showLargeTextPage(page largeTextPage, bottom bool) {
	state := t.largeText
	if page.index != state.index {
		state.pageDirection = 1
		if page.index < state.index {
			state.pageDirection = -1
		}
	}
	t.applyLargeTextPage(page)
	if bottom {
		t.source.text.MoveTo(t.source.text.RuneCount(), false)
		t.source.view.Code.Reveal(len(page.value))
	}
}

func (t *editorTab) scrollLargeTextPage(event gfx.ScrollEvent) gfx.EventResult {
	if event.DeltaY == 0 || event.DeltaX != 0 || event.Modifiers != 0 {
		return gfx.EventResult{}
	}
	state := t.largeText
	if state.busyEditing() || state.following && event.DeltaY > 0 {
		return gfx.EventResult{Handled: true}
	}
	paused := state.following
	state.following = false
	if moved := t.source.view.Code.Scroll(event); moved.Handled {
		state.pageTurn = nil
		return moved
	}
	direction := int64(1)
	if event.DeltaY < 0 {
		direction = -1
	}
	target := state.index + direction
	if target < 0 || target >= largeTextPageCount(state.size) {
		return gfx.EventResult{Handled: paused, Repaint: paused}
	}
	if state.pageTurn == nil || state.pageTurn.index != target || state.pageTurn.bottom != (direction < 0) {
		t.moveLargeText(target, direction < 0)
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (t *editorTab) prefetchLargeTextPage(c ui.C) {
	state := t.largeText
	if state.following || state.editing != nil || state.openingEdit() || state.file == nil {
		return
	}
	if state.prefetch == nil && !state.prefetchStarted {
		state.prefetchStarted = true
		direction := state.pageDirection
		next := state.index + direction
		if direction == 0 || next < 0 || next >= largeTextPageCount(state.size) || state.adjacent[(direction+1)/2].file != nil {
			return
		}
		path, encoding, known := t.doc.path, t.doc.encoding, state.page
		state.prefetch = ui.NewEffect[largeTextPage, int](func(ctx context.Context) (largeTextPage, error) {
			if err := ctx.Err(); err != nil {
				return largeTextPage{}, err
			}
			return readLargeTextPageWithCache(path, next, -1, "", encoding, known)
		})
	}
	if state.prefetch != nil {
		ui.Effect(c, state.prefetch, 0)
		if page, err, done := state.prefetch.Take(); done {
			state.prefetch = nil
			if err == nil {
				state.cacheAdjacent(page)
			}
		}
	}
}

func (t *editorTab) stepLargeText(direction int64, fromEdge bool) bool {
	state := t.largeText
	state.following = false
	index := state.requestedPage() + direction
	if state.busyEditing() || index < 0 || index >= largeTextPageCount(state.size) {
		return false
	}
	t.moveLargeText(index, fromEdge && direction < 0)
	return true
}

func (t *editorTab) selectLargeText(event gfx.PointerEvent) gfx.EventResult {
	pane, state := t.source, t.largeText
	switch event.Kind {
	case gfx.PointerDown:
		if event.Button != gfx.PointerButtonPrimary {
			return gfx.EventResult{}
		}
	case gfx.PointerMove:
		if !state.selecting || !event.Captured {
			return gfx.EventResult{}
		}
	case gfx.PointerUp, gfx.PointerExit:
		state.selecting = false
		return gfx.EventResult{}
	default:
		return gfx.EventResult{}
	}
	offset, ok := pane.view.Code.OffsetAt(gfx.Point{X: event.X, Y: event.Y})
	if !ok {
		return gfx.EventResult{}
	}
	caret := pane.text.RuneIndex(offset)
	if event.Kind == gfx.PointerDown {
		state.selecting = true
		state.selectedResult = -1
		switch {
		case event.Modifiers&ui.Shift != 0:
			pane.text.MoveTo(caret, true)
		case event.ClickCount >= 3:
			pane.text.SetSelection(text.LineRange(pane.text.String(), caret))
		case event.ClickCount == 2:
			pane.text.SetSelection(text.WordRange(pane.text.String(), caret))
		default:
			pane.text.MoveTo(caret, false)
		}
	} else {
		pane.text.MoveTo(caret, true)
	}
	return gfx.EventResult{Focus: event.Target, Handled: true, Repaint: true}
}

func (t *editorTab) largeTextKey(event gfx.KeyEvent) gfx.EventResult {
	if t.largeText.editing != nil {
		return t.largeEditKey(event)
	}
	if t.largeText.openingEdit() {
		return gfx.EventResult{}
	}
	wordModifier := gfx.ModifierControl
	onMac := keymap.Primary == gfx.ModifierMeta
	if onMac {
		wordModifier = gfx.ModifierAlt
	}
	handled := true
	switch {
	case event.Modifiers == keymap.Primary && (event.Key == gfx.KeyHome || onMac && event.Key == gfx.KeyUp):
		t.moveLargeText(0, false)
	case event.Modifiers == keymap.Primary && (event.Key == gfx.KeyEnd || onMac && event.Key == gfx.KeyDown):
		t.moveLargeText(-1, true)
	case event.Modifiers == 0 && event.Key == gfx.KeyPageUp && t.source.view.Code.ScrollY() == 0:
		handled = t.stepLargeText(-1, true)
	case event.Modifiers == 0 && event.Key == gfx.KeyPageDown && t.source.view.Code.ScrollY() >= t.source.view.Code.MaxScrollY():
		handled = t.stepLargeText(1, true)
	case (event.Key == gfx.KeyLeft || event.Key == gfx.KeyRight) && event.Modifiers&^(wordModifier|ui.Shift) == 0:
		editor := t.source.text
		extend := event.Modifiers&ui.Shift != 0
		if event.Modifiers&wordModifier != 0 {
			editor.MoveWord(event.Key == gfx.KeyRight, extend)
		} else if event.Key == gfx.KeyRight {
			editor.MoveRight(extend)
		} else {
			editor.MoveLeft(extend)
		}
	default:
		handled = false
	}
	return gfx.EventResult{Handled: handled, Repaint: handled}
}

func (t *editorTab) findInLargeText(direction int) {
	state := t.largeText
	state.following = false
	if state.busyEditing() {
		return
	}
	editor := state.query.GetEditor()
	if _, composing := editor.Composition(); composing {
		return
	}
	query := editor.CommittedString()
	if query == "" {
		t.openSearch()
		return
	}
	if len(query) > largeTextQueryLimit {
		state.problem = uiText("查找内容过长")
		return
	}
	needle, err := encodeText(query, t.doc.encoding)
	if err != nil {
		state.problem = err.Error()
		return
	}
	from := state.start
	if query == state.lastQuery && state.found >= 0 {
		from = state.found
		if direction > 0 {
			from += int64(len(needle))
		}
	} else if direction < 0 && from == 0 {
		from = state.size
	}
	path, enc, known := t.doc.path, t.doc.encoding, state.page
	if query != state.lastQuery {
		state.found = -1
	}
	state.lastQuery, state.problem = query, ""
	state.pageTurn = nil
	state.allMatches, state.highlight = nil, query
	t.markLargeTextMatches()
	state.search = ui.NewEffect[largeTextSearchPage, int](func(ctx context.Context) (largeTextSearchPage, error) {
		offset, err := findLargeText(ctx, path, query, from, direction, enc)
		if err != nil || offset < 0 {
			return largeTextSearchPage{offset: offset}, err
		}
		if err := ctx.Err(); err != nil {
			return largeTextSearchPage{}, err
		}
		page, err := readLargeTextPageWithCache(path, known.index, offset, query, enc, known)
		return largeTextSearchPage{page, offset}, err
	})
}

func (t *editorTab) markLargeTextMatches() {
	snapshot := &t.source.view.Snapshot
	snapshot.Marks = snapshot.Marks[:0]
	if t.hasLargeEdit() {
		s := &t.search
		// A viewport alone cannot establish document-wide regexp boundaries.
		if s.compiled != nil && s.options.mode != searchRegexp {
			value := t.source.text.String()
			bounds := text.Span{End: len(value)}
			if s.selectionOnly {
				edit := t.largeText.editing
				if !s.validLargeScope(edit.revision) {
					return
				}
				w := edit.viewport
				start := max(w.start, int64(s.largeSpan.Start))
				end := min(w.end, int64(s.largeSpan.End))
				if start >= end {
					return
				}
				bounds = text.Span{Start: w.local(start), End: w.local(end)}
			}
			snapshot.Marks, _ = searchMatchesIn(s.compiled, snapshot.Marks, value, bounds, find.DefaultLimit)
		}
		return
	}
	query := t.largeText.highlight
	if query == "" {
		return
	}
	value := t.source.text.String()
	for position := 0; len(snapshot.Marks) < find.DefaultLimit; {
		next := strings.Index(value[position:], query)
		if next < 0 {
			return
		}
		start := position + next
		position = start + len(query)
		snapshot.Marks = append(snapshot.Marks, text.Span{Start: start, End: position})
	}
}

func (t *editorTab) findAllLargeText() {
	state := t.largeText
	state.following = false
	if state.busyEditing() {
		return
	}
	editor := state.query.GetEditor()
	if _, composing := editor.Composition(); composing {
		return
	}
	query := editor.CommittedString()
	if len(query) == 0 || len(query) > largeTextQueryLimit {
		return
	}
	state.search, state.found, state.problem, state.highlight, state.selectedResult = nil, -1, "", query, -1
	state.pageTurn = nil
	t.markLargeTextMatches()
	path, enc := t.doc.path, t.doc.encoding
	state.allMatches = ui.NewEffect[largeSearchResults, int](func(ctx context.Context) (largeSearchResults, error) {
		return collectLargeSearchResults(ctx, path, query, enc)
	})
}

func (m *editorApp) updateLargeFindAll(c ui.C, tab *editorTab) {
	state := tab.largeText
	if state == nil || state.allMatches == nil {
		return
	}
	ui.Effect(c, state.allMatches, 0)
	result, err, ready := state.allMatches.Take()
	if !ready {
		return
	}
	state.allMatches = nil
	if err != nil {
		state.problem = err.Error()
		return
	}
	m.showLargeSearchResults(tab, state.highlight, result)
}

func (m *editorApp) largeTextView(c ui.C, tab *editorTab, blocked bool) {
	state := tab.largeText
	if turn := state.pageTurn; turn != nil && !state.busyEditing() && !state.following {
		ui.Effect(c.Part("scroll-page"), turn.read, 0)
		if page, err, ready := turn.read.Take(); ready {
			state.pageTurn = nil
			if err != nil {
				state.problem = err.Error()
			} else {
				state.found, state.search, state.selectedResult = -1, nil, -1
				tab.showLargeTextPage(page, turn.bottom)
			}
		}
	}
	tab.prefetchLargeTextPage(c.Part("prefetch-page"))
	snapshot := &tab.source.view.Snapshot
	path := tab.doc.path
	if state.editing != nil && path == "" {
		path = state.editing.basePath
	}
	snapshot.Language = documentFormat(path)
	if state.editing == nil {
		snapshot.LineNumbers, snapshot.LineNumberOffset = state.index == 0, 0
		if int(state.index) < len(state.lines.breaks) && sameTextFile(state.lines.file, state.file) {
			snapshot.LineNumbers = true
			snapshot.LineNumberOffset = state.lines.breaks[state.index]
		}
	}

	if state.search != nil {
		ui.Effect(c.Part("find-file"), state.search, 0)
		if result, err, ready := state.search.Take(); ready {
			state.search = nil
			switch {
			case err != nil:
				state.problem = err.Error()
			case result.offset < 0:
				state.problem = uiText("此方向没有更多匹配")
			default:
				tab.applyLargeTextPage(result.page)
				state.found = result.offset
			}
		}
	}
	total := max(state.index+1, largeTextPageCount(state.size))
	disabled := blocked || state.busyEditing()
	if !disabled && state.searchOpen && ui.Shortcut(c.Part("close-find"), 0, "escape") {
		c.After(func() { tab.closeLargeTextSearch() })
	}
	if state.editing != nil {
		m.largeEditToolbar(c.Part("navigation"), tab, disabled)
	} else {
		ui.Row(c.Part("navigation")).FillWidth().Height(40).PadX(12).Gap(5).Items(ui.Center).Children(func() {
			heading := "大文件浏览"
			if state.following {
				heading = "日志跟随"
			}
			ui.Text(c, uiText(heading)).Bold().FontSize(13)
			ui.Text(c, fmt.Sprintf(uiText("%d / %d 页"), state.index+1, total)).Muted().FontSize(12).MarginX(5)
			if ui.Button(c, uiText("上一页")).Ghost().FontSize(12).Height(28).Disabled(disabled || state.index == 0).Clicked() {
				c.After(func() { tab.stepLargeText(-1, false) })
			}
			if ui.Button(c, uiText("下一页")).Ghost().FontSize(12).Height(28).Disabled(disabled || state.index+1 >= total).Clicked() {
				c.After(func() { tab.stepLargeText(1, false) })
			}
			if ui.Button(c, uiText("到末尾")).Ghost().FontSize(12).Height(28).Disabled(disabled).Clicked() {
				c.After(func() { tab.moveLargeText(-1, true) })
			}
			ui.Slot(c).Grow(1)
			if ui.Button(c, uiText("查找")).Icon(searchIcon).Ghost().FontSize(12).Height(28).Disabled(disabled).Clicked() {
				c.After(tab.openSearch)
			}
			followLabel := "跟随日志"
			if state.following {
				followLabel = "暂停跟随"
			}
			if ui.Button(c, uiText(followLabel)).Ghost().FontSize(12).Height(28).Disabled(disabled).Clicked() {
				c.After(func() { m.toggleLogFollow(tab) })
			}
			label := "打开完整编辑"
			if state.openingEdit() {
				label = "正在打开…"
			}
			if ui.Button(c, uiText(label)).Ghost().FontSize(12).Height(28).Disabled(disabled || state.pageTurn != nil).Clicked() {
				c.After(func() { state.following = false; m.startLargeTextEdit(tab, tab.doc.encoding) })
			}
		})
	}
	if state.searchOpen {
		ui.Row(c.Part("search")).FillWidth().PadX(12).Gap(5).Items(ui.Center).Children(func() {
			field := ui.TextField(c.Part("query"), &state.query, uiText("在大文件中查找"), uiText("区分大小写 · 查找全文")).
				Grow(1).MinWidth(0).Height(30).Disabled(disabled)
			if state.focus {
				field.AutoFocus()
				state.focus = false
			}
			if field.Submitted() && !disabled {
				c.After(func() { tab.findInLargeText(1) })
			}
			for _, direction := range []struct {
				label string
				value int
			}{{"上一个", -1}, {"下一个", 1}} {
				if ui.Button(c, uiText(direction.label)).Ghost().Height(28).FontSize(12).Disabled(disabled).Clicked() {
					c.After(func() { m.stepLargeSearch(tab, direction.value) })
				}
			}
			if ui.Button(c, uiText("查找全部")).Secondary().Height(28).FontSize(12).Disabled(disabled || state.allMatches != nil || state.query.Text() == "").Clicked() {
				c.After(tab.findAllLargeText)
			}
			if ui.Button(c, uiText("关闭查找")).Icon(closeIcon).IconOnly().Ghost().Size(26, 28).Disabled(disabled).Clicked() {
				c.After(tab.closeLargeTextSearch)
			}
		})
	}
	if state.saving != nil {
		ui.Text(c, uiText("正在保存…")).Muted().FontSize(12).PadX(12)
	} else if state.replacing != nil {
		ui.Text(c, uiText("正在替换…")).Muted().FontSize(12).PadX(12)
	} else if state.search != nil || state.allMatches != nil {
		ui.Text(c, uiText("正在查找…")).Muted().FontSize(12).PadX(12)
	} else if state.pageTurn != nil {
		ui.Text(c, uiText("正在打开…")).Muted().FontSize(12).PadX(12)
	} else if state.problem != "" {
		ui.Wrap(c, state.problem).FillWidth().PadX(12).FontSize(12).Color(m.theme.Danger)
	}
	m.updateBookmarkMarkers(tab)
	if state.editing != nil {
		m.largeEditPane(c.Part("content"), tab, blocked)
		return
	}
	box := tab.source.declare(c.Part("page"), "大文件内容", !blocked).FillWidth().Grow(1).MinHeight(0).Clip()
	if blocked {
		return
	}
	if box.Shortcut(keymap.Primary, "c") {
		c.After(func() { m.copyEditorSelection(tab, tab.source) })
	}
	if box.Shortcut(keymap.Primary, "a") {
		c.After(func() { tab.source.text.SetSelection(text.Range{End: tab.source.text.RuneCount()}) })
	}
	if !state.busyEditing() {
		m.editorContextMenu(c.Part("page-menu"), box, tab, tab.source)
	}
}

func (t *editorTab) closeLargeTextSearch() {
	state := t.largeText
	state.searchOpen, state.search, state.allMatches, state.problem = false, nil, nil, ""
	t.source.focus = true
}
