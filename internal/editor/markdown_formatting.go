package editor

import (
	"net/url"
	"strings"
	"unicode"

	"github.com/Yuands9/editorx/internal/markdownoutput/markdownsyntax"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
)

func (tab *editorTab) setMarkdownEditingClosed(closed bool) {
	tab.markdownInput.editingClosed = closed
	tab.source.readOnly, tab.source.view.Snapshot.ReadOnly = closed, closed
	tab.source.input.CopyCutShortcut = !closed
	tab.source.focus, tab.source.focused = false, false
	clear(tab.markdownInput.toolbarMenus[:])
	tab.markdownInput.insertPicker.open = false
	tab.markdownInput.blockControls = markdownBlockControls{}
	tab.markdownInput.formatBrush = 0
	tab.markdownInput.columnDrag = markdownColumnDrag{}
	tab.markdownInput.tableDrag = markdownTableDrag{}
	tab.markdownInput.tableStyleOpen = false
	tab.markdown.Relayout()
	if closed {
		tab.markdownMode = "预览"
		tab.search.replacing, tab.search.replaceFocus = false, false
		tab.search.focus = tab.search.open
	}
	tab.markdownInput.focus = !closed
}

func (live *markdownLiveInput) formatInline(marker string) {
	live.formatInlinePair(marker, marker)
}

func (live *markdownLiveInput) inlineFormattingActive(open, close string) bool {
	editor := live.tab.source.text
	selection := editor.Selection()
	from, to := editor.ByteOffset(min(selection.Start, selection.End)), editor.ByteOffset(max(selection.Start, selection.End))
	return from != to && markdownWrappedBy(editor.CommittedString(), from, to, open, close)
}

func markdownWrappedBy(source string, from, to int, open, close string) bool {
	if from == to || !strings.HasSuffix(source[:from], open) || !strings.HasPrefix(source[to:], close) {
		return false
	}
	if open == "*" && (strings.HasSuffix(source[:from], "**") && !strings.HasSuffix(source[:from], "***") ||
		strings.HasPrefix(source[to:], "**") && !strings.HasPrefix(source[to:], "***")) {
		return false
	}
	return true
}

func (live *markdownLiveInput) headingAtCaret() bool {
	editor := live.tab.source.text
	at := editor.ByteOffset(editor.Caret())
	block := markdownLiveBlock(markdownContentDocument(live.document(), at), at)
	return block != nil && block.Kind == markdown.Heading
}

func (live *markdownLiveInput) formatInlinePair(open, close string) {
	if !live.available() || live.tab.source.text.CompositionActive() {
		return
	}
	defer func() { live.tab.markdownInput.focus = true }()
	editor := live.tab.source.text
	source := editor.CommittedString()
	selection := editor.Selection()
	start, end := editor.ByteOffset(selection.Start), editor.ByteOffset(selection.End)
	if block := markdownLiveBlock(markdownContentDocument(live.document(), start), start); block != nil && block.Kind == markdown.Code ||
		open == "**" && close == "**" && live.headingAtCaret() {
		return
	}
	value := source[start:end]
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		start, end = end, end
		trimmed = uiText("正文")
	} else {
		start += len(value) - len(strings.TrimLeftFunc(value, unicode.IsSpace))
		end = start + len(trimmed)
	}
	if strings.ContainsRune(trimmed, '\n') || strings.Contains(trimmed, open) || strings.Contains(trimmed, close) {
		live.reject()
		return
	}
	if markdownWrappedBy(source, start, end, open, close) {
		start, end = start-len(open), end+len(close)
		open, close = "", ""
	}
	if strings.HasPrefix(open, markdown.TextColorOpen) && strings.HasPrefix(source[end:], markdown.TextColorClose) {
		if previous := strings.LastIndex(source[:start], markdown.TextColorOpen); previous >= 0 {
			if _, width := markdown.ParseTextColor(source[previous:]); width > 0 && previous+width == start {
				start, end = previous, end+len(close)
			}
		}
	}
	replacement := open + trimmed + close
	if !live.canReplace(source, start, end, replacement) {
		return
	}
	live.replaceWithSelection(start, end, replacement, start+len(open), start+len(open)+len(trimmed))
}

func (live *markdownLiveInput) formatBlock(prefix, suffix string) {
	if prefix == markdownColumnsPrefix {
		live.convertToColumns(-1)
		return
	}
	if !live.available() || live.tab.source.text.CompositionActive() {
		return
	}
	defer func() { live.tab.markdownInput.focus = true }()
	editor := live.tab.source.text
	source := editor.CommittedString()
	selection := editor.Selection()
	low, high := editor.ByteOffset(selection.Start), editor.ByteOffset(selection.End)
	at := editor.ByteOffset(editor.Caret())
	doc := live.document()
	if selected := markdownSelectedBlocks(doc, low, high); len(selected) == 1 {
		at = min(max(at, selected[0].Start), selected[0].End)
	}
	start, end := markdownLiveLine(source, at)
	bodyStart, bodyEnd := start, end
	if metadata, ok := markdownsyntax.Metadata(source); ok && start < metadata.End {
		live.reject()
		return
	}
	block := markdownLiveBlock(markdownContentDocument(doc, at), at)
	headingTarget := strings.HasPrefix(prefix, "#")
	unquote := prefix == "" && block != nil && block.Kind == markdown.Paragraph && block.Quote != 0
	quotePrefix := ""
	if block != nil {
		switch {
		case block.Kind == markdown.Details:
			live.convertBlockAt(block.Start, markdownBlockStyle{prefix: prefix, suffix: suffix})
			return
		case block.Kind == markdown.Heading && (block.Quote == 0 || headingTarget || prefix == ""):
			start, end = block.Start, block.End
			if block.Quote != 0 {
				quotePrefix = source[start : start+markdown.QuotePrefixUpTo(source[start:end], block.Quote)]
			}
			var ok bool
			bodyStart, bodyEnd, ok = markdownTextRange(source, *block)
			if !ok {
				return
			}
		case unquote:
			start, end, bodyStart, bodyEnd = block.Start, block.End, block.Start, block.End
		case block.Kind == markdown.Paragraph && block.Quote <= 1 && block.Level == 0:
			if _, _, ok := markdownTextRange(source, *block); !ok {
				live.reject()
				return
			}
			bodyStart = markdownLiveBodyStart(source, block, at)
			if block.Quote == 0 && (headingTarget || prefix == "> ") {
				start, end, bodyStart, bodyEnd = block.Start, block.End, block.Start, block.End
			}
			if block.Quote != 0 && prefix != "> " && (block.Start != start || block.End != end) {
				live.reject()
				return
			}
		case block.Kind == markdown.Item && prefix == "":
			start, end, bodyStart, bodyEnd = block.Start, block.End, block.ItemTextStart, block.End
			lead := source[start:bodyStart]
			quote := markdown.QuotePrefixUpTo(lead, block.Quote)
			indent := len(lead[quote:]) - len(strings.TrimLeft(lead[quote:], " \t"))
			quotePrefix = lead[:quote+indent]
		case block.Kind == markdown.Item && block.Quote == 0 && block.Level == 0 && block.Start == start && block.End == end:
			bodyStart = block.ItemTextStart
			if block.Task == markdown.TaskChecked && prefix == "- [ ] " {
				prefix = "- [x] "
			}
		default:
			live.reject()
			return
		}
	}
	if low < start && strings.TrimSpace(source[low:start]) != "" {
		live.reject()
		return
	}
	if high > end && strings.TrimSpace(source[end:high]) == "" {
		high = end
	}
	if high > end {
		live.reject()
		return
	}
	body := source[bodyStart:bodyEnd]
	from, through := min(max(low-bodyStart, 0), len(body)), min(max(high-bodyStart, 0), len(body))
	if unquote {
		body, from, through = markdownUnquotedBody(body, block.Quote, from, through)
	}
	if headingTarget {
		body = strings.ReplaceAll(body, "\n", " ")
	}
	placeholder := strings.TrimSpace(body) == "" && prefix != ""
	if placeholder {
		body = uiText("正文")
	}
	value := quotePrefix + markdownBlockValue(body, prefix, suffix)
	leading := len(quotePrefix) + len(prefix)
	if block != nil && block.Kind == markdown.Heading {
		if marker := markdown.AlignmentMarker(block.Align); marker != "" && (headingTarget || prefix == "") {
			value += " " + marker
		}
	}
	if block != nil && prefix == "" && (block.Kind == markdown.Heading || block.Kind == markdown.Item || unquote) {
		scope := markdownBlockEditScope(doc, start, len(source))
		before, _ := markdownBlockPadding(source, start, scope)
		_, after := markdownBlockPadding(source, end, scope)
		value = before + value + after
		leading += len(before)
	}
	if block := markdownLiveBlock(doc, at); block != nil && block.Kind == markdown.Columns {
		part, ok := block.ColumnGroup.ContentAt(at)
		if !ok || !markdownColumnEditAllowed(source, part, start, end, value) {
			live.reject()
			return
		}
	}
	if source[start:end] == value {
		return
	}
	if !markdownLiveNeighborsSafe(doc, source, start, end, value) {
		live.reject()
		return
	}
	if placeholder {
		from, through = 0, len(body)
	}
	if strings.HasPrefix(prefix, "> ") {
		from += 2 * strings.Count(body[:from], "\n")
		through += 2 * strings.Count(body[:through], "\n")
	}
	live.replaceWithSelection(start, end, value, start+leading+from, start+leading+through)
}

func markdownUnquotedBody(body string, depth, from, through int) (string, int, int) {
	var result strings.Builder
	oldOffset, removedBefore, removedThrough := 0, 0, 0
	for line := range strings.SplitSeq(body, "\n") {
		if oldOffset > 0 {
			result.WriteByte('\n')
		}
		width := markdown.QuotePrefixUpTo(line, depth)
		removedBefore += min(width, max(0, from-oldOffset))
		removedThrough += min(width, max(0, through-oldOffset))
		result.WriteString(line[width:])
		oldOffset += len(line) + 1
	}
	return result.String(), from - removedBefore, through - removedThrough
}

func (live *markdownLiveInput) insertTable() {
	live.insertTableAfter(-1)
}

func (live *markdownLiveInput) insertTableAfter(at int) {
	if !live.available() || live.tab.source.text.CompositionActive() {
		return
	}
	input := &live.tab.markdownInput
	clear(input.toolbarMenus[:])
	input.insertPicker.open = false
	input.tablePicker = markdownTablePicker{open: true, focus: true, after: at, rows: 2, columns: 2}
}

type markdownLinkForm struct {
	tab        *editorTab
	source     string
	start, end int
	label, url ui.Field
	focusURL   bool
}

func (live *markdownLiveInput) openLinkForm() {
	if !live.available() || live.tab.source.text.CompositionActive() {
		return
	}
	editor := live.tab.source.text
	source := editor.CommittedString()
	selection := editor.Selection()
	start := editor.ByteOffset(min(selection.Start, selection.End))
	end := editor.ByteOffset(max(selection.Start, selection.End))
	doc := markdownContentDocument(live.document(), start)
	if block := markdownLiveBlock(doc, start); block != nil && block.Kind == markdown.Code ||
		strings.ContainsRune(source[start:end], '\n') || !live.canReplace(source, start, end, source[start:end]) {
		return
	}
	for _, offset := range []int{start, end} {
		if object := doc.InlineObjectAt(offset); object.End > offset {
			live.reject()
			return
		}
	}
	form := &markdownLinkForm{tab: live.tab, source: source, start: start, end: end, focusURL: true}
	form.label.SetText(strings.TrimSpace(source[start:end]))
	live.app.markdownLinkEdit = form
}

func (m *editorApp) markdownLinkDialog(c ui.C) {
	form := m.markdownLinkEdit
	if form == nil {
		return
	}
	closeDialog := func() {
		m.markdownLinkEdit = nil
		form.tab.markdownInput.focus = true
	}
	open := true
	label, destination := strings.TrimSpace(form.label.Text()), strings.TrimSpace(form.url.Text())
	address, err := url.Parse(destination)
	_, headingLink := markdownsyntax.HeadingFragment(destination)
	valid := err == nil && destination != "" && !strings.ContainsAny(destination, "<>\r\n\t") &&
		(headingLink || markdownRelativeLink(destination) != nil ||
			(strings.EqualFold(address.Scheme, "http") || strings.EqualFold(address.Scheme, "https")) && address.Hostname() != "" ||
			strings.EqualFold(address.Scheme, "mailto") && address.Opaque != "")
	submitted := false
	ui.ModalWith(c, &open, uiText("插入链接"), ui.ModalSpec{Width: 450, Description: uiText("输入链接地址和要显示的文字。")}, func() {
		ui.TextField(c.Part("text"), &form.label, uiText("链接文字"), "").FillWidth()
		field := ui.TextField(c.Part("address"), &form.url, uiText("链接地址"), "https://").FillWidth()
		if form.focusURL {
			field.AutoFocus()
			form.focusURL = false
		}
		submitted = field.Submitted()
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Clicked() {
			c.After(closeDialog)
		}
		insert := ui.Button(c.Part("insert"), uiText("插入链接")).Secondary().Disabled(!valid)
		if valid && (insert.Clicked() || submitted) {
			c.After(func() {
				closeDialog()
				tab := form.tab
				if m.active != tab || tab.source.readOnly || tab.source.text.CompositionActive() ||
					tab.source.text.CommittedString() != form.source {
					return
				}
				if label == "" {
					label = destination
				}
				escaped := strings.NewReplacer("\\", "\\\\", "[", "\\[", "]", "\\]").Replace(label)
				replace := "[" + escaped + "](<" + strings.ReplaceAll(destination, " ", "%20") + ">)"
				live := &tab.markdownInput.live
				if live.canReplace(form.source, form.start, form.end, replace) {
					live.replaceWithSelection(form.start, form.end, replace, form.start+1, form.start+1+len(escaped))
					live.revealAtCaret = false
				}
			})
		}
	})
	if !open {
		closeDialog()
	}
}

func (live *markdownLiveInput) colorSelection(hex string) {
	if !live.available() || live.tab.source.text.CompositionActive() {
		return
	}
	defer func() { live.tab.markdownInput.focus = true }()
	if hex != "" {
		open := markdown.TextColorOpen + hex + "\">"
		if !live.inlineFormattingActive(open, markdown.TextColorClose) {
			live.formatInlinePair(open, markdown.TextColorClose)
		}
		if live.inlineFormattingActive(open, markdown.TextColorClose) {
			live.app.rememberMarkdownColor(hex)
		}
		return
	}
	live.clearInlineStyles(true)
}

func (live *markdownLiveInput) alignCurrentBlock(align markdown.Align) {
	if !live.available() || live.tab.source.text.CompositionActive() {
		return
	}
	editor := live.tab.source.text
	at := editor.ByteOffset(editor.Caret())
	doc := live.document()
	block := markdownLiveBlock(markdownContentDocument(doc, at), at)
	if block == nil || block.Quote != 0 || block.Kind != markdown.Paragraph && block.Kind != markdown.Heading {
		return
	}
	source := live.tab.source.text.CommittedString()
	body := source[block.Start:block.End]
	_, tail, _ := markdown.BlockAlignment(body)
	contents := strings.TrimRight(body[:tail], " \t")
	value := contents
	if marker := markdown.AlignmentMarker(align); marker != "" {
		value += " " + marker
	}
	if value != body && markdownLiveNeighborsSafe(doc, source, block.Start, block.End, value) {
		selection := editor.Selection()
		end := block.Start + len(contents)
		live.replaceWithSelection(block.Start, block.End, value,
			min(editor.ByteOffset(selection.Start), end), min(editor.ByteOffset(selection.End), end))
	}
	live.tab.markdownInput.focus = true
}
