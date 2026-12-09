package editor

import (
	"regexp"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/text/find"
	"github.com/vivaui/viva/ui"
)

type searchMode uint8

const (
	searchText searchMode = iota
	searchEscapes
	searchRegexp
)

var searchEscapeCharacters = strings.NewReplacer(
	"\\r\\n", "\n",
	"\\\\", "\\",
	"\\n", "\n",
	"\\r", "\r",
	"\\t", "\t",
)

type searchOptions struct {
	mode                     searchMode
	CaseSensitive, WholeWord bool
}

func (o searchOptions) findOptions() find.Options {
	return find.Options{CaseSensitive: o.CaseSensitive, WholeWord: o.WholeWord, Regexp: o.mode == searchRegexp}
}

func (o searchOptions) compile(pattern string) (*find.Query, error) {
	pattern = strings.ReplaceAll(pattern, "\r\n", "\n")
	if o.mode == searchEscapes {
		pattern = searchEscapeCharacters.Replace(pattern)
	}
	options := o.findOptions()
	// Literal multiline input matches both line ending styles in mixed files.
	if !options.Regexp && strings.Contains(pattern, "\n") {
		pattern = strings.ReplaceAll(regexp.QuoteMeta(pattern), "\n", "\\r?\\n")
		options.Regexp = true
	}
	return find.Compile(pattern, options)
}

type documentSearch struct {
	open, focus           bool
	replaceFocus          bool
	centerOnOpen          bool
	replacing             bool
	query, replacement    *text.Editor
	field, replaceField   ui.Field
	compiled              *find.Query
	inputKey              func(gfx.KeyEvent) gfx.EventResult
	header                ui.Handlers
	bounds                gfx.Rect
	dragStart, dragOrigin gfx.Point
	dragging              bool
	wrap                  bool
	message               string
	target                *editorPane
	options               searchOptions
	matches               []text.Span
	current               int
	truncated             bool
	errorText             string
	ready                 bool
	source, pattern       string
	lastOptions           searchOptions
	selectionOnly         bool
	scopeMenuOpen         bool
	scope                 documentSearchScope
	largeScope            *largeEditRevision
	largeSpan             text.Span
	markdown              markdownPreviewFind
}

type documentSearchScope struct {
	editor   *text.Editor
	span     text.Span
	revision uint64
}

func (scope *documentSearchScope) capture(editor *text.Editor) {
	selection := editor.Selection()
	*scope = documentSearchScope{editor: editor,
		span:     text.Span{Start: editor.ByteOffset(selection.Start), End: editor.ByteOffset(selection.End)},
		revision: editor.TrackEdits()}
}

func (scope *documentSearchScope) adjust(editor *text.Editor) bool {
	if scope.editor != editor || scope.span.End <= scope.span.Start {
		return false
	}
	var buffer [8]text.Edit
	edits, revision, ok := editor.EditsSince(scope.revision, buffer[:0])
	if !ok {
		scope.span = text.Span{}
		return false
	}
	for _, edit := range edits {
		if edit.Start < scope.span.Start {
			scope.span.Start = max(edit.Start, scope.span.Start-edit.Removed) + edit.Inserted
		}
		if edit.Start <= scope.span.End {
			scope.span.End = max(edit.Start, scope.span.End-edit.Removed) + edit.Inserted
		}
	}
	scope.revision = revision
	return scope.span.End > scope.span.Start
}

func (s *documentSearch) searchRange(editor *text.Editor, length int) (text.Span, bool) {
	if !s.selectionOnly {
		return text.Span{End: length}, true
	}
	valid := s.scope.adjust(editor) && s.scope.span.End <= length
	return s.scope.span, valid
}

func (m *editorApp) toggleSearchSelection(tab *editorTab) bool {
	if !tab.canFind() || tab.usesMarkdownPreviewSearch() || tab.largeText != nil && !tab.hasLargeEdit() {
		return false
	}
	s := &tab.search
	if !s.open {
		tab.openSearchIn(m.splitEditingPane())
	}
	if !s.open || s.target == nil || s.composing() {
		return false
	}
	large := tab.hasLargeEdit()
	if s.selectionOnly {
		s.selectionOnly = false
	} else {
		valid := false
		if large {
			edit := tab.largeText.editing
			start, end := edit.position.rangeOffsets()
			selected := text.Span{Start: int(start), End: int(end)}
			if !s.validLargeScope(edit.revision) || start < end && (!edit.searchSelected || edit.searchMatch != selected) {
				s.captureLargeScope(edit)
			}
			valid = s.validLargeScope(edit.revision)
		} else {
			editor := s.target.text
			selection := editor.Selection()
			span := text.Span{Start: editor.ByteOffset(selection.Start), End: editor.ByteOffset(selection.End)}
			currentMatch := s.current >= 0 && s.current < len(s.matches) && s.matches[s.current] == span
			if !s.scope.adjust(editor) || span.Start < span.End && !currentMatch {
				s.scope.capture(editor)
			}
			valid = s.scope.adjust(editor)
		}
		if !valid {
			s.message = uiText("请先在编辑区选中查找范围")
			return true
		}
		s.selectionOnly = true
	}
	s.message, s.ready = "", false
	if large {
		tab.refreshLargeEditSearch()
	} else {
		s.refresh()
	}
	return true
}

func searchMatchesIn(query *find.Query, matches []text.Span, source string, bounds text.Span, limit int) ([]text.Span, bool) {
	matches, truncated := query.Matches(matches, source[bounds.Start:bounds.End], limit)
	for i := range matches {
		matches[i].Start += bounds.Start
		matches[i].End += bounds.Start
	}
	return matches, truncated
}

func (t *editorTab) initSearch(m *editorApp) {
	t.search = documentSearch{}
	s := &t.search
	s.query, s.replacement = text.NewEditor(""), text.NewEditor("")
	s.field.Bind(s.query)
	s.replaceField.Bind(s.replacement)
	s.target = t.source
	s.current = -1
	s.wrap = true
	s.header.Pointer = func(event gfx.PointerEvent) gfx.EventResult {
		switch event.Kind {
		case gfx.PointerDown:
			if event.Button != gfx.PointerButtonPrimary {
				return gfx.EventResult{}
			}
			s.dragging = true
			s.dragStart = gfx.Point{X: event.X, Y: event.Y}
			s.dragOrigin = gfx.Point{X: s.bounds.X, Y: s.bounds.Y}
		case gfx.PointerMove, gfx.PointerUp:
			if !s.dragging || (event.Kind == gfx.PointerUp && event.Button != gfx.PointerButtonPrimary) {
				return gfx.EventResult{}
			}
			x := max(12, min(s.dragOrigin.X+event.X-s.dragStart.X, event.Viewport.Width-s.bounds.Width-12))
			y := max(12, min(s.dragOrigin.Y+event.Y-s.dragStart.Y, event.Viewport.Height-s.bounds.Height-12))
			moved := x != s.bounds.X || y != s.bounds.Y
			s.bounds.X, s.bounds.Y = x, y
			if event.Kind == gfx.PointerUp {
				s.dragging = false
			}
			return gfx.EventResult{Handled: true, Repaint: moved, PreferLatestFrame: moved}
		case gfx.PointerExit:
			s.dragging = false
		default:
			return gfx.EventResult{}
		}
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	t.bindSearchWindow(m)
}

func (t *editorTab) bindSearchWindow(m *editorApp) {
	s := &t.search
	s.inputKey = func(event gfx.KeyEvent) gfx.EventResult {
		if state := t.protection; state != nil && state.pane != nil {
			state.touch()
		}
		if result := m.searchFieldShortcut(event); result.Handled {
			return result
		}
		if result := m.searchNavigation(t, event, nil); result.Handled {
			return result
		}
		return m.functionShortcut(event)
	}
	var privatePane *editorPane
	if t.protection != nil {
		privatePane = t.protection.pane
	}
	for _, pane := range []*editorPane{t.source, t.result, t.comparison, privatePane} {
		if pane == nil {
			continue
		}
		pane.searchKey = func(event gfx.KeyEvent) gfx.EventResult {
			if result := m.searchNavigation(t, event, pane); result.Handled {
				return result
			}
			return m.functionShortcut(event)
		}
	}
}

// Shared search results must never reference the decrypted pane.
func (t *editorTab) canSearchText() bool {
	return t.protection == nil && t.office == nil && t.largeText == nil && !t.readOnlyPreview()
}

func (t *editorTab) localSearchPane() *editorPane {
	if t.protection != nil {
		return t.protection.pane
	}
	if t.canSearchText() {
		if t.format() == "JSON" && !t.jsonCompare && t.jsonPane == jsonResultOnly {
			return t.result
		}
		return t.source
	}
	return nil
}

func (t *editorTab) canFind() bool { return t.largeText != nil || t.localSearchPane() != nil }

func (t *editorTab) openSearch() { t.openSearchIn(nil) }

func (t *editorTab) openSearchIn(pane *editorPane) {
	if state := t.largeText; state != nil && state.editing == nil {
		if !state.searchOpen {
			selection := t.source.text.Selection()
			value := t.source.text.String()[t.source.text.ByteOffset(selection.Start):t.source.text.ByteOffset(selection.End)]
			if value != "" && len(value) <= largeTextQueryLimit && !strings.Contains(value, "\n") {
				state.query.SetText(value)
			}
		}
		if query := state.query.GetEditor(); query != nil {
			state.query.Select(0, query.RuneCount())
		}
		state.searchOpen, state.focus = true, true
		return
	}
	t.showSearch(false, pane)
}

func (t *editorTab) openReplace() {
	if t.canReplace() {
		t.showSearch(true, nil)
	}
}

func (t *editorTab) showSearch(replacing bool, pane *editorPane) {
	if t.table != nil && t.table.editing {
		return
	}
	large := t.hasLargeEdit()
	preview := t.usesMarkdownPreviewSearch()
	if preview && t.source.readOnly {
		replacing = false
	}
	if replacing && t.format() == "JSON" && !t.jsonCompare && t.jsonPane == jsonResultOnly {
		t.setJSONPaneView(jsonBothPanes)
	}
	target := t.localSearchPane()
	if large {
		target = t.source
	}
	if target == nil {
		return
	}
	s := &t.search
	if pane != nil && t.searchPaneVisible(pane) {
		target = pane
	} else if !replacing && !large {
		if s.open && t.searchPaneVisible(s.target) {
			target = s.target
		}
		for _, pane := range []*editorPane{t.source, t.result, t.comparison} {
			if pane.focused && t.searchPaneVisible(pane) {
				target = pane
				break
			}
		}
	}
	target.text.CancelComposition()
	s.query.CancelComposition()
	s.replacement.CancelComposition()
	if !s.open || !s.selectionOnly && (target.focused || target == pane) {
		var selected string
		if large {
			s.captureLargeScope(t.largeText.editing)
			selected = largeEditSearchSelection(t)
		} else {
			s.scope.capture(target.text)
			selected = target.text.String()[s.scope.span.Start:s.scope.span.End]
			if preview {
				if target.readOnly {
					selected = t.markdown.SelectedText()
				} else if selected != "" && t.markdown.View.TextLen() != 0 {
					selected = t.markdown.View.TextForSourceSelection(s.scope.span.Start, s.scope.span.End)
				}
			}
		}
		if selected != "" {
			if s.options.mode == searchEscapes {
				selected = strings.ReplaceAll(selected, "\\", "\\\\")
			}
			s.field.SetText(selected)
		}
	}
	s.query.SetSelection(text.Range{Start: 0, End: s.query.RuneCount()})
	s.centerOnOpen = !s.open
	s.replaceFocus = preview && replacing && s.query.String() != ""
	s.target, s.open, s.focus, s.ready, s.replacing = target, true, !s.replaceFocus, false, replacing
	s.message = ""
	target.focus = false
	if t.protection != nil {
		t.protection.touch()
		return
	}
	if !large && t.format() == "HTML" && t.htmlMode == "预览" {
		t.htmlMode = "分屏"
	}
	for _, pane := range []*editorPane{t.source, t.result, t.comparison} {
		pane.focus = false
	}
}

func (t *editorTab) searchPaneVisible(p *editorPane) bool {
	if t.protection != nil {
		return p != nil && p == t.protection.pane
	}
	if !t.canSearchText() {
		return false
	}
	if t.format() != "JSON" {
		return p == t.source
	}
	if t.jsonCompare {
		return p == t.source || p == t.comparison
	}
	return p == t.source && t.jsonPane != jsonResultOnly || p == t.result && t.jsonPane != jsonSourceOnly
}

func (m *editorApp) searchNavigation(t *editorTab, event gfx.KeyEvent, pane *editorPane) gfx.EventResult {
	if t.largeText != nil && pane == t.source && !event.Release && !m.interactionBlocked() {
		if result := t.largeTextKey(event); result.Handled {
			return result
		}
	}
	s := &t.search
	if event.Release || m.interactionBlocked() || !s.open && s.query.String() == "" || s.composing() {
		return gfx.EventResult{}
	}
	if event.Key == gfx.KeyEscape && event.Modifiers == 0 && s.open {
		t.closeDocumentSearch()
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	chord, ok := keymap.FromEvent(event)
	if !ok {
		return gfx.EventResult{}
	}
	direction := 0
	switch chord {
	case m.keyBindings.chord(shortcutFindNext):
		direction = 1
	case m.keyBindings.chord(shortcutFindPrevious):
		direction = -1
	}
	if direction == 0 {
		return gfx.EventResult{}
	}
	if pane != nil && !s.replacing && s.target != pane {
		s.target, s.ready = pane, false
	}
	m.stepSearch(t, direction)
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (m *editorApp) stepSearch(t *editorTab, direction int) {
	if t.largeText != nil {
		m.stepLargeSearch(t, direction)
		return
	}
	if t.protection != nil {
		if t.protection.pane == nil || t.search.query.String() == "" {
			return
		}
		t.protection.touch()
	}
	if t.usesMarkdownPreviewSearch() {
		t.stepMarkdownPreviewSearch(direction)
		return
	}
	t.search.step(direction)
}

func (s *documentSearch) close() {
	s.query.CancelComposition()
	s.replacement.CancelComposition()
	s.open, s.focus, s.dragging, s.scopeMenuOpen = false, false, false, false
	s.replaceFocus = false
	s.source, s.matches, s.ready = "", nil, false
	s.markdown = markdownPreviewFind{}
	s.target.view.Snapshot.Marks = nil
	s.target.view.Snapshot.CurrentMark = text.Span{}
	s.target.focus = true
}

func (s *documentSearch) refresh() {
	if _, composing := s.query.Composition(); composing {
		return
	}
	if _, composing := s.target.text.Composition(); composing {
		return
	}
	source, pattern := s.target.text.String(), s.query.String()
	if s.ready && s.source == source && s.pattern == pattern && s.lastOptions == s.options {
		return
	}
	queryChanged := !s.ready || s.pattern != pattern || s.lastOptions != s.options
	if queryChanged {
		s.message = ""
	}
	s.source, s.pattern, s.lastOptions, s.ready = source, pattern, s.options, true
	s.matches, s.errorText, s.truncated, s.current = s.matches[:0], "", false, -1
	query, err := s.options.compile(pattern)
	s.compiled = query
	if err != nil {
		s.errorText = uiText("正则表达式无效：") + err.Error()
	} else {
		bounds, valid := s.searchRange(s.target.text, len(source))
		if !valid {
			s.errorText = uiText("选区范围已失效，请重新选择")
		} else {
			s.matches, s.truncated = searchMatchesIn(query, s.matches, source, bounds, find.DefaultLimit)
			selection := s.target.text.Selection()
			s.current = find.Next(s.matches, s.target.text.ByteOffset(selection.Start))
		}
	}
	s.target.view.Snapshot.Marks = s.matches
	s.target.view.Snapshot.CurrentMark = text.Span{}
	if s.current >= 0 {
		// 查询变化时选中当前项；正文继续编辑时保留原选区。
		s.target.view.Snapshot.CurrentMark = s.matches[s.current]
		if queryChanged {
			s.reveal()
		}
	}
}

func (s *documentSearch) step(direction int) {
	s.refresh()
	if len(s.matches) == 0 {
		return
	}
	next := s.current + direction
	if !s.wrap && (next < 0 || next >= len(s.matches)) {
		s.message = uiText("已到达文档边界")
		return
	}
	s.message = ""
	s.current = (next + len(s.matches)) % len(s.matches)
	s.reveal()
}

func (s *documentSearch) reveal() {
	match := s.matches[s.current]
	p := s.target
	p.updateFolds()
	line := strings.Count(p.text.String()[:match.Start], "\n")
	for _, fold := range p.folds {
		if line >= fold.Header && line <= fold.LastLine {
			delete(p.collapsed, fold.Header)
		}
	}
	p.view.Snapshot.CurrentMark = match
	p.text.SetSelection(text.Range{Start: p.text.RuneIndex(match.Start), End: p.text.RuneIndex(match.End)})
	p.view.Code.Reveal(match.Start)
}

func (m *editorApp) searchView(c ui.C, t *editorTab, blocked bool) {
	if t.largeText != nil {
		return
	}
	s := &t.search
	if t.protection != nil {
		if s.open && t.protection.pane != nil {
			if s.pattern != s.query.String() {
				t.protection.touch()
			}
			s.refresh()
		}
		return
	}
	for _, p := range []*editorPane{t.source, t.result, t.comparison} {
		if !s.open || p != s.target {
			p.view.Snapshot.Marks = nil
			p.view.Snapshot.CurrentMark = text.Span{}
		}
	}
	if !s.open {
		if m.results.open && (m.ide == nil || m.ideToolVisible(ideFind) && !m.ide.dock.findUsages && m.ide.dock.findInDocuments) {
			for _, group := range m.results.groups {
				if group.tab == t && group.pane != nil && group.source == group.pane.text.String() {
					group.pane.view.Snapshot.Marks = group.matches
				}
			}
		}
		return
	}
	if t.usesMarkdownPreviewSearch() {
		return
	}
	if !t.searchPaneVisible(s.target) || s.replacing && s.target != t.source {
		s.target, s.ready = t.localSearchPane(), false
		if s.target == nil {
			s.open = false
			return
		}
	}
	s.refresh()
}
