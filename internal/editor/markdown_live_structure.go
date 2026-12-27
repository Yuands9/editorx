package editor

import (
	"sort"
	"strconv"
	"strings"

	"github.com/Yuands9/editorx/internal/markdownoutput/markdownsyntax"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/window"
)

func markdownLiveBlock(doc *markdown.Document, offset int) *markdown.Block {
	index := sort.Search(len(doc.Blocks), func(i int) bool { return doc.Blocks[i].End >= offset })
	if index != len(doc.Blocks) && doc.Blocks[index].Start <= offset {
		return &doc.Blocks[index]
	}
	if index == len(doc.Blocks) && index > 0 {
		last := &doc.Blocks[index-1]
		if last.Kind == markdown.Code && last.FenceClose < 0 {
			return last
		}
	}
	return nil
}

func markdownLiveCell(doc *markdown.Document, block *markdown.Block, at int) (markdown.Cell, int, bool) {
	for i, cell := range doc.Cells(block) {
		if cell.Start >= 0 && cell.RawStart <= at && at <= cell.RawEnd {
			return cell, i, true
		}
	}
	return markdown.Cell{}, 0, false
}

func markdownLiveLine(source string, at int) (start, end int) {
	start = strings.LastIndexByte(source[:at], '\n') + 1
	end = len(source)
	if newline := strings.IndexByte(source[at:], '\n'); newline >= 0 {
		end = at + newline
	}
	return
}

func markdownLiveBodyStart(source string, block *markdown.Block, at int) int {
	start, end := markdownLiveLine(source, at)
	if block.Kind == markdown.Item && start == block.Start {
		return block.ItemTextStart
	}
	if block.Kind == markdown.Heading {
		if from, _, ok := markdownTextRange(source, *block); ok {
			return from
		}
	}
	line := source[start:end]
	quote := markdown.QuotePrefixUpTo(line, block.Quote)
	return end - len(strings.TrimLeft(line[quote:], " \t"))
}

func markdownLiveCodeBody(source string, block *markdown.Block) (start, end int) {
	start, end = markdownCodeRange(source, *block)
	if block.FenceClose >= 0 {
		if end > start {
			end--
		}
	} else if start < len(source) && source[start] == '\n' {
		start++
	}
	return start, end
}

func (live *markdownLiveInput) reject() bool {
	live.app.status = uiText("此修改会改变 Markdown 块结构，请在源码区编辑")
	return false
}

func (live *markdownLiveInput) canReplace(source string, start, end int, value string) bool {
	if limit, partial := live.tab.markdown.View.Partial(); partial && end > limit {
		live.app.status = uiText("已到预览边界，请在源码中继续编辑")
		return false
	}
	return live.validSourceEdit(source, start, end, value)
}

// Full-document search already mapped the match to source. Only direct
// keyboard and pointer input must also be inside the painted region.
func (live *markdownLiveInput) validSourceEdit(source string, start, end int, value string) bool {
	if strings.ContainsAny(value, "\x00\r") || start < 0 || start > end || end > len(source) {
		return false
	}
	if metadata, ok := markdownsyntax.Metadata(source); ok && start < metadata.End {
		return live.reject()
	}
	doc := live.document()
	block := markdownLiveBlock(doc, start)
	for i := sort.Search(len(doc.Blocks), func(i int) bool { return doc.Blocks[i].End >= start }); i < len(doc.Blocks); i++ {
		other := &doc.Blocks[i]
		if other.Start >= end {
			break
		}
		if other == block {
			continue
		}
		if other.Kind == markdown.Table || other.Kind == markdown.Code || other.Kind == markdown.Columns {
			return live.reject()
		}
	}
	if block != nil && block.Kind == markdown.Columns {
		part, ok := block.ColumnGroup.ContentAt(start)
		if !ok || !markdownColumnEditAllowed(source, part, start, end, value) {
			return live.reject()
		}
		block = markdownLiveBlock(&part.Document, start)
	}
	if block == nil {
		if strings.ContainsAny(value+source[start:end], "\n`~>|") && !markdownLiveNeighborsSafe(doc, source, start, end, value) {
			return live.reject()
		}
		return true
	}
	switch block.Kind {
	case markdown.Table:
		cell, _, ok := markdownLiveCell(doc, block, start)
		if !ok || end > cell.RawEnd || strings.ContainsRune(value, '\n') {
			return live.reject()
		}
		if strings.ContainsAny(value+source[start:end], "|\\") {
			from, to := markdownLiveLine(source, start)
			from += markdown.QuotePrefixUpTo(source[from:to], block.Quote)
			before, after := source[from:to], source[from:start]+value+source[end:to]
			if len(markdownTableColumns(after)) != len(markdownTableColumns(before)) {
				return live.reject()
			}
		}
		return true
	case markdown.Code:
		from, to := markdownLiveCodeBody(source, block)
		if start < from || end > to {
			return live.reject()
		}
		line, through := markdownLiveLine(source, start)
		_, last := markdownLiveLine(source, end)
		if strings.ContainsAny(source[line:max(through, last)]+value, "`~") {
			left := block.FenceClose
			limit := block.End
			if left < 0 {
				limit = len(source)
			}
			candidate := source[block.Start:start] + value + source[end:limit]
			var parsed markdown.Document
			parsed.Parse(candidate)
			if left >= 0 {
				left = left - block.Start + len(value) - (end - start)
			}
			if len(parsed.Blocks) != 1 || parsed.Blocks[0].Kind != markdown.Code || parsed.Blocks[0].FenceClose != left {
				return live.reject()
			}
		}
		return true
	case markdown.Details:
		if start >= block.SummaryStart && end <= block.SummaryEnd {
			return !strings.ContainsAny(value, "\n<>")
		}
		if start < block.BodyStart || end > block.BodyEnd {
			return live.reject()
		}
		return !strings.Contains(value, "</details>") && !strings.Contains(value, "<details")
	case markdown.Rule:
		return live.reject()
	case markdown.Heading:
		from, to, ok := markdownTextRange(source, *block)
		if !ok || start < from || start > to || end > to {
			return live.reject()
		}
	case markdown.Item, markdown.Paragraph:
		if start < markdownLiveBodyStart(source, block, start) {
			return live.reject()
		}
		if block.Kind == markdown.Paragraph && block.Quote == 0 && block.Level == 0 {
			if _, _, ok := markdownTextRange(source, *block); !ok &&
				!markdownLiveImageEdit(source, *block, markdownContentDocument(doc, start).InlineObjectAt(start), start, end, value) {
				return live.reject()
			}
		}
	}
	if strings.ContainsAny(value+source[start:end], "\n`~>|") && !markdownLiveNeighborsSafe(doc, source, start, end, value) {
		return live.reject()
	}
	return true
}

func markdownLiveNeighborsSafe(doc *markdown.Document, source string, start, end int, value string) bool {
	first := sort.Search(len(doc.Blocks), func(i int) bool { return doc.Blocks[i].End >= start })
	// Expanding an existing blank gap cannot join adjacent blocks. For a
	// standalone paragraph only its two halves can acquire new syntax.
	if start == end && (value == "\n" || value == "\n\n") {
		if (first == len(doc.Blocks) || start < doc.Blocks[first].Start) &&
			(start == 0 || source[start-1] == '\n') && (start == len(source) || source[start] == '\n') {
			return true
		}
		if first < len(doc.Blocks) {
			b := &doc.Blocks[first]
			if b.Kind == markdown.Paragraph && b.Level == 0 && b.Quote == 0 && start >= b.Start &&
				(b.Start == 0 || strings.HasSuffix(source[:b.Start], "\n\n")) &&
				(b.End == len(source) || strings.HasPrefix(source[b.End:], "\n\n")) {
				if start == b.Start || start == b.End {
					return true
				}
				var local markdown.Document
				local.Parse(source[b.Start:start] + value + source[start:b.End])
				plain := true
				for _, part := range local.Blocks {
					if part.Kind != markdown.Paragraph || part.Quote != 0 || part.Level != 0 {
						plain = false
						break
					}
				}
				if plain {
					return true
				}
			}
		}
	}
	last := sort.Search(len(doc.Blocks), func(i int) bool { return doc.Blocks[i].Start > end })
	parsed := markdown.Document{EditBlankQuotes: doc.EditBlankQuotes}
	parsed.Parse(source[:start] + value + source[end:])
	unchanged := func(before, after markdown.Block, delta int) bool {
		return before.Start+delta == after.Start && before.End+delta == after.End &&
			before.Kind == after.Kind && before.Level == after.Level && before.Quote == after.Quote &&
			before.Number == after.Number && before.Columns == after.Columns && before.Align == after.Align && before.Alert == after.Alert
	}
	size := len(parsed.Blocks)
	if size < first+len(doc.Blocks)-last {
		return false
	}
	for i := 0; i < first; i++ {
		if !unchanged(doc.Blocks[i], parsed.Blocks[i], 0) {
			return false
		}
	}
	delta := len(value) - (end - start)
	for i := len(doc.Blocks) - 1; i >= last; i-- {
		size--
		if !unchanged(doc.Blocks[i], parsed.Blocks[size], delta) {
			return false
		}
	}
	return true
}

func markdownLiveTableText(value string) string {
	value = strings.ReplaceAll(value, "\n", " ")
	if !strings.ContainsRune(value, '|') {
		return value
	}
	var result strings.Builder
	for i := 0; i < len(value); i++ {
		if value[i] == '\\' && i+1 < len(value) {
			result.WriteByte(value[i])
			i++
		} else if value[i] == '|' {
			result.WriteByte('\\')
		}
		result.WriteByte(value[i])
	}
	return result.String()
}

func (live *markdownLiveInput) insert(event window.TextEvent, source string, start, end int) {
	editor := live.tab.source.text
	value := strings.ReplaceAll(event.Text, "\r\n", "\n")
	doc := markdownContentDocument(live.document(), start)
	block := markdownLiveBlock(doc, start)
	if block != nil {
		switch {
		case block.Kind == markdown.Table:
			if event.Kind == window.TextPaste && strings.ContainsRune(value, '\t') {
				if target, index, ok := markdownLiveCell(doc, block, start); ok && end <= target.RawEnd {
					cell := components.MarkdownTableCell{SourceStart: block.Start, Row: index / block.Columns, Column: index % block.Columns}
					if live.pasteMarkdownTableCells(source, cell, value) {
						return
					}
				}
			}
			value = markdownLiveTableText(value)
		case block.Kind == markdown.Code:
			value = strings.ReplaceAll(value, "\n", "\n"+markdownLiveCodePrefix(source, block))
		case block.Kind == markdown.Item:
			value = strings.ReplaceAll(value, "\n", "\n"+markdownLiveListPrefix(source, block, true))
		case block.Quote > 0:
			from, _ := markdownLiveLine(source, start)
			value = strings.ReplaceAll(value, "\n", "\n"+source[from:markdownLiveBodyStart(source, block, start)])
		}
	}
	if block != nil && block.Kind == markdown.Code && start == end {
		if start == block.FenceClose && markdownLiveCodeEmpty(source, block) {
			// Empty fences have no body line yet. Supply its separator only.
			prefix := markdownLiveCodePrefix(source, block)
			candidate := prefix + value + "\n"
			var parsed markdown.Document
			parsed.Parse(source[block.Start:start] + candidate + source[start:block.End])
			if len(parsed.Blocks) != 1 || parsed.Blocks[0].FenceClose != start-block.Start+len(candidate) {
				live.reject()
				return
			}
			live.replace(start, end, candidate, start+len(prefix)+len(value))
			return
		}
		if block.FenceClose < 0 && start == len(source) && !strings.ContainsRune(source[block.Start:], '\n') {
			value = "\n" + markdownLiveCodePrefix(source, block) + value
		}
	}
	if live.canReplace(source, start, end, value) {
		event.Text = value
		event.Apply(editor)
		next := editor.CommittedString()
		if next != source && len(next) == len(source)-(end-start)+len(value) && next[start:start+len(value)] == value {
			live.patchPlain(source, next, start, end, len(value))
		}
	}
}

func (live *markdownLiveInput) patchPlain(source, next string, start, end, inserted int) {
	t := live.tab
	if !t.markdown.ReplacePlain(source, next, start, end, inserted) {
		live.nextPaint = 0
		return
	}
	if len(next) >= markdownPreviewThrottleBytes && start == end && end < len(source) && live.frameTime > 0 {
		live.continueAt = t.source.text.Caret()
		live.nextPaint = live.frameTime + markdownTypingFrame
	}
	p := &t.search.markdown
	if t.search.open && len(t.markdownInput.collapsedDetails) == 0 {
		p.patchedSource = ""
		if p.full == nil || p.full.ReplaceSearchPlain(source, next, start, end, inserted) {
			p.patchedSource = next
		}
	}
}

func markdownLiveCodeEmpty(source string, block *markdown.Block) bool {
	start, end := markdownCodeRange(source, *block)
	return start == end
}

func markdownLiveCodePrefix(source string, block *markdown.Block) string {
	line, _, _ := strings.Cut(source[block.Start:], "\n")
	quote := markdown.QuotePrefixUpTo(line, block.Quote)
	return line[:len(line)-len(strings.TrimLeft(line[quote:], " \t"))]
}

func (live *markdownLiveInput) command(event window.TextEvent, source string, start, end int) {
	editor := live.tab.source.text
	doc := live.document()
	if live.moveAcrossColumnBoundary(event.Command, doc, len(source), start, end) {
		return
	}
	doc = markdownContentDocument(doc, start)
	block := markdownLiveBlock(doc, start)
	switch event.Command {
	case window.TextInsertNewline, window.TextInsertLineBreak:
		if block != nil && block.Kind == markdown.Table {
			if live.moveTable(0, 1) {
				return
			}
		}
		live.insertNewline(source, start, end, block, event.Command == window.TextInsertLineBreak)
	case window.TextInsertTab:
		if !live.tabStep(false) && live.canReplace(source, start, end, "\t") {
			event.Apply(editor)
		}
	case window.TextDeleteBackward, window.TextDeleteForward,
		window.TextDeleteWordBackward, window.TextDeleteWordForward,
		window.TextDeleteToLineStart, window.TextDeleteToLineEnd:
		from, to := start, end
		if from == to && event.Command == window.TextDeleteBackward && block != nil {
			switch {
			case block.Kind == markdown.Item && start == block.ItemTextStart:
				marker := markdownLiveListMarkerStart(source, block)
				live.replace(marker, start, "", marker)
				return
			case block.Kind == markdown.Paragraph && block.Quote > 0 && start == markdownLiveBodyStart(source, block, start):
				live.exitQuote(source, start, block)
				return
			case block.Kind == markdown.Paragraph && block.Quote == 0 && block.Level == 0 && start == block.Start:
				previousEnd := len(strings.TrimRight(source[:start], "\n"))
				if previous := markdownLiveBlock(doc, previousEnd); start-previousEnd == 2 &&
					previous != nil && previous.Kind == markdown.Paragraph && previous.Quote == 0 && previous.Level == 0 &&
					live.canReplace(source, previousEnd, start, "") {
					live.replace(previousEnd, start, "", previousEnd)
					return
				}
			}
		}
		if from == to {
			switch event.Command {
			case window.TextDeleteBackward:
				from = text.PreviousGraphemeBoundary(source, start)
			case window.TextDeleteForward:
				to = text.NextGraphemeBoundary(source, end)
			case window.TextDeleteWordBackward:
				word := text.WordRange(source, max(0, editor.RuneIndex(start)-1))
				from = editor.ByteOffset(word.Start)
			case window.TextDeleteWordForward:
				word := text.WordRange(source, editor.RuneIndex(end))
				to = editor.ByteOffset(word.End)
			case window.TextDeleteToLineStart:
				from, _ = markdownLiveLine(source, start)
			case window.TextDeleteToLineEnd:
				_, to = markdownLiveLine(source, end)
			}
		}
		if from != to && live.canReplace(source, from, to, "") {
			switch event.Command {
			case window.TextDeleteBackward, window.TextDeleteForward:
				event.Apply(editor)
			default:
				// Use precisely the range that passed the boundary check.
				editor.ReplaceRange(text.Range{Start: editor.RuneIndex(from), End: editor.RuneIndex(to)}, "")
			}
		}
	case window.TextMoveLineStart, window.TextMoveLineStartAndModifySelection,
		window.TextMoveLineEnd, window.TextMoveLineEndAndModifySelection:
		at := editor.ByteOffset(editor.Caret())
		first, last := markdownLiveLine(source, at)
		if block != nil {
			switch block.Kind {
			case markdown.Table:
				if cell, _, ok := markdownLiveCell(doc, block, at); ok {
					first, last = cell.Start, cell.End
				}
			case markdown.Code:
				from, to := markdownLiveCodeBody(source, block)
				first, last = max(first, from), min(last, to)
			default:
				first = markdownLiveBodyStart(source, block, at)
				if block.Kind == markdown.Heading {
					if _, end, ok := markdownTextRange(source, *block); ok {
						last = end
					}
				}
			}
		}
		to := first
		if event.Command == window.TextMoveLineEnd || event.Command == window.TextMoveLineEndAndModifySelection {
			to = last
		}
		editor.MoveTo(editor.RuneIndex(to), event.Command == window.TextMoveLineStartAndModifySelection ||
			event.Command == window.TextMoveLineEndAndModifySelection)
	default:
		event.Apply(editor)
	}
}

func (live *markdownLiveInput) insertNewline(source string, start, end int, block *markdown.Block, soft bool) {
	editor := live.tab.source.text
	value := "\n"
	if block != nil {
		switch block.Kind {
		case markdown.Code:
			if start == block.FenceClose && markdownLiveCodeEmpty(source, block) {
				prefix := markdownLiveCodePrefix(source, block)
				live.replace(start, end, prefix+"\n", start+len(prefix))
				return
			}
			value += markdownLiveCodePrefix(source, block)
		case markdown.Item:
			if !soft && start == end && start == block.ItemTextStart && start == block.End {
				marker := markdownLiveListMarkerStart(source, block)
				live.replace(marker, start, "", marker)
				return
			}
			value += markdownLiveListPrefix(source, block, soft)
		case markdown.Paragraph:
			if block.Quote > 0 || block.Level > 0 {
				line, endOfLine := markdownLiveLine(source, start)
				body := markdownLiveBodyStart(source, block, start)
				if !soft && block.Quote > 0 && start == end && start == body && start == endOfLine {
					live.exitQuote(source, start, block)
					return
				}
				value += source[line:body]
			} else if !soft && start != block.Start {
				value = "\n\n"
			}
		case markdown.Heading:
			if block.Quote > 0 {
				line, limit := markdownLiveLine(source, start)
				value += source[line : line+markdown.QuotePrefixUpTo(source[line:limit], block.Quote)]
			}
			// Keep trailing alignment syntax and closing hashes on the heading.
			if from, to, ok := markdownTextRange(source, *block); ok && start >= from && end <= to {
				suffix := source[to:block.End]
				live.replace(start, block.End, suffix+value+source[end:to], start+len(suffix)+len(value))
				return
			}
		}
	}
	if !live.canReplace(source, start, end, value) {
		return
	}
	editor.BreakUndoGroup()
	editor.ReplaceRange(text.Range{Start: editor.RuneIndex(start), End: editor.RuneIndex(end)}, value)
	editor.BreakUndoGroup()
	if start == end && value == "\n" && (block == nil || start == block.Start) {
		live.tab.markdown.ExpandGap(source, editor.CommittedString(), start)
	} else if start == end && value == "\n\n" && len(source) >= markdownPreviewThrottleBytes {
		live.tab.markdown.SplitParagraph(source, editor.CommittedString(), start)
	}
}

func (live *markdownLiveInput) exitQuote(source string, start int, block *markdown.Block) {
	line, _ := markdownLiveLine(source, start)
	marker := line + markdown.QuotePrefixUpTo(source[line:start], block.Quote-1)
	live.replace(marker, start, "", marker)
}

func markdownLiveListMarkerStart(source string, block *markdown.Block) int {
	line := source[block.Start:block.ItemTextStart]
	quote := markdown.QuotePrefixUpTo(line, block.Quote)
	return block.ItemTextStart - len(strings.TrimLeft(line[quote:], " \t"))
}

func markdownLiveListPrefix(source string, block *markdown.Block, soft bool) string {
	line := source[block.Start:block.ItemTextStart]
	quote := markdown.QuotePrefixUpTo(line, block.Quote)
	start := len(line) - len(strings.TrimLeft(line[quote:], " \t"))
	marker := strings.IndexAny(line[start:], ". )+*-")
	if marker < 0 {
		return line
	}
	marker += start
	after := line[marker+1:]
	space := len(after) - len(strings.TrimLeft(after, " \t"))
	if soft {
		return line[:start] + strings.Repeat(" ", marker+1-start+max(1, space))
	}
	prefix := line[:marker+1]
	if marker > start && (line[marker] == '.' || line[marker] == ')') {
		prefix = line[:start] + strconv.Itoa(block.Number+1) + line[marker:marker+1]
	}
	if block.Task != markdown.NotTask {
		return prefix + " [ ] "
	}
	return prefix + strings.Repeat(" ", max(1, space))
}

func (live *markdownLiveInput) replace(start, end int, value string, caret int) {
	editor := live.tab.source.text
	editor.BreakUndoGroup()
	editor.ReplaceRange(text.Range{Start: editor.RuneIndex(start), End: editor.RuneIndex(end)}, value)
	editor.MoveTo(editor.RuneIndex(caret), false)
	editor.BreakUndoGroup()
	live.changed()
}

func (live *markdownLiveInput) replaceWithSelection(start, end int, value string, from, through int) {
	editor := live.tab.source.text
	selection := editor.Selection()
	backward := selection.Start != selection.End && editor.Caret() == selection.Start
	live.replace(start, end, value, from)
	next := text.Range{Start: editor.RuneIndex(from), End: editor.RuneIndex(through)}
	if backward {
		next.Start, next.End = next.End, next.Start
	}
	editor.SetSelection(next)
	live.tab.markdownInput.focus = true
}

func (live *markdownLiveInput) tabStep(backward bool) bool {
	step := 1
	if backward {
		step = -1
	}
	if live.moveTable(step, 0) {
		return true
	}
	editor := live.tab.source.text
	at := editor.ByteOffset(editor.Caret())
	if block := markdownLiveBlock(live.document(), at); block != nil && block.Kind == markdown.Columns {
		lanes := &block.ColumnGroup.Contents
		if step > 0 && lanes[0].Start <= at && at <= lanes[0].End || step < 0 && lanes[1].Start <= at && at <= lanes[1].End {
			to := lanes[1].Start
			if step < 0 {
				to = lanes[0].End
			}
			editor.BreakUndoGroup()
			editor.MoveTo(editor.RuneIndex(to), false)
			live.changed()
			return true
		}
	}
	offset := at
	block := markdownLiveBlock(live.document(), offset)
	if block != nil && block.Kind == markdown.Code && !backward {
		live.onText(window.TextEvent{Kind: window.TextInsert, Text: "\t"})
		return true
	}
	return false
}

func (live *markdownLiveInput) moveTable(step, down int) bool {
	editor := live.tab.source.text
	at := editor.ByteOffset(editor.Caret())
	doc := live.document()
	block := markdownLiveBlock(doc, at)
	if block == nil || block.Kind != markdown.Table {
		return false
	}
	_, index, ok := markdownLiveCell(doc, block, at)
	if !ok {
		return false
	}
	cells := doc.Cells(block)
	next := index + step + down*block.Columns
	if next < 0 {
		return true
	}
	if next >= len(cells) {
		source := editor.CommittedString()
		cell := components.MarkdownTableCell{SourceStart: block.Start, Row: index / block.Columns, Column: index % block.Columns}
		updated, focus, ok := changeMarkdownTable(source, cell, markdownTableRowBelow, 1)
		if ok {
			if start, _, _, found := markdownTableCellRange(updated, focus); found {
				begin, end, value := trimHistoryReplacement(source, 0, len(source), updated)
				live.replace(begin, end, value, start)
			}
		}
		return true
	}
	if cell := cells[next]; cell.Start >= 0 {
		editor.BreakUndoGroup()
		editor.SetSelection(text.Range{Start: editor.RuneIndex(cell.Start), End: editor.RuneIndex(cell.End)})
		live.changed()
	}
	return true
}
