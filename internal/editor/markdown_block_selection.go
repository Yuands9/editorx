package editor

import (
	"sort"
	"strings"

	"github.com/Yuands9/editorx/internal/markdownoutput/markdownsyntax"
	"github.com/vivaui/viva/markdown"
)

func markdownSelectedBlocks(doc *markdown.Document, from, through int) []markdown.Block {
	if from >= through {
		return nil
	}
	content := markdownContentDocument(doc, from)
	if markdownContentDocument(doc, through-1) != content {
		return nil
	}
	blocks := content.Blocks
	first := sort.Search(len(blocks), func(i int) bool { return blocks[i].End > from })
	last := sort.Search(len(blocks), func(i int) bool { return blocks[i].Start >= through })
	if first >= last {
		return nil
	}
	return blocks[first:last]
}

func markdownSelectionStyle(blocks []markdown.Block, fallback int) int {
	if len(blocks) == 0 {
		return fallback
	}
	style := markdownStyleAt(&blocks[0])
	for i := 1; i < len(blocks); i++ {
		if markdownStyleAt(&blocks[i]) != style {
			return -1
		}
	}
	return style
}

func (live *markdownLiveInput) formatMarkdownSelection(target int) {
	if !live.available() || live.tab.source.text.CompositionActive() {
		return
	}
	editor := live.tab.source.text
	doc := live.document()
	selection := editor.Selection()
	from, through := editor.ByteOffset(selection.Start), editor.ByteOffset(selection.End)
	if from < through && markdownContentDocument(doc, from) != markdownContentDocument(doc, through-1) {
		live.app.status = uiText("请在同一栏内选择要排版的内容")
		return
	}
	at := editor.ByteOffset(editor.Caret())
	blocks := markdownSelectedBlocks(doc, from, through)
	current := markdownSelectionStyle(blocks, markdownStyleAt(markdownLiveBlock(markdownContentDocument(doc, at), at)))
	target = markdownToggledStyle(current, target)
	style := markdownBlockStyles[target]
	if len(blocks) < 2 {
		live.formatBlock(style.prefix, style.suffix)
		return
	}
	live.tab.markdownInput.focus = true
	if target > markdownQuoteStyle {
		live.app.status = uiText("请逐个转换代码块、分栏等特殊块")
		return
	}
	source := editor.CommittedString()
	start, end := blocks[0].Start, blocks[len(blocks)-1].End
	if metadata, ok := markdownsyntax.Metadata(source); ok && from < metadata.End {
		live.reject()
		return
	}
	scope := markdownBlockEditScope(doc, start, len(source))
	var result strings.Builder
	previous, selectedStart, selectedEnd := start, start, start
	changed := false
	for i, block := range blocks {
		part, first, last, ok := markdownBatchBlockText(source, block, target, from, through)
		if !ok {
			live.app.status = uiText("选区包含无法一起转换的 Markdown 块")
			return
		}
		if part != source[block.Start:block.End] {
			changed = true
		}
		gap := source[previous:block.Start]
		if target == markdownParagraphStyle {
			if i == 0 {
				before, _ := markdownBlockPadding(source, start, scope)
				gap = before
			} else if strings.TrimSpace(gap) == "" && strings.Count(gap, "\n") < 2 {
				gap += "\n"
			}
		}
		result.WriteString(gap)
		if i == 0 {
			selectedStart = start + result.Len() + first
		}
		if i == len(blocks)-1 {
			selectedEnd = start + result.Len() + last
		}
		result.WriteString(part)
		previous = block.End
	}
	if !changed {
		return
	}
	if target == markdownParagraphStyle {
		_, after := markdownBlockPadding(source, end, scope)
		result.WriteString(after)
	}
	value := result.String()
	if outer := markdownLiveBlock(doc, start); outer != nil && outer.Kind == markdown.Columns {
		part, ok := outer.ColumnGroup.ContentAt(start)
		if !ok || !markdownColumnEditAllowed(source, part, start, end, value) {
			live.reject()
			return
		}
	}
	if !markdownLiveNeighborsSafe(doc, source, start, end, value) {
		live.reject()
		return
	}
	live.replaceWithSelection(start, end, value, selectedStart, selectedEnd)
}

func markdownBatchBlockText(source string, block markdown.Block, target, from, through int) (string, int, int, bool) {
	from, through = min(max(from, block.Start), block.End), min(max(through, block.Start), block.End)
	bodyStart, bodyEnd := block.Start, block.End
	switch {
	case block.Kind == markdown.Heading && block.Quote == 0,
		block.Kind == markdown.Paragraph && block.Level == 0 && block.Alert == "":
		var ok bool
		bodyStart, bodyEnd, ok = markdownTextRange(source, block)
		if !ok {
			return "", 0, 0, false
		}
	case block.Kind == markdown.Item && block.Level == 0 && block.Quote == 0:
		bodyStart = block.ItemTextStart
	default:
		return "", 0, 0, false
	}
	if markdownStyleAt(&block) == target {
		return source[block.Start:block.End], from - block.Start, through - block.Start, true
	}
	body := source[bodyStart:bodyEnd]
	if block.Kind == markdown.Paragraph && block.Align != markdown.AlignLeft {
		_, end, ok := markdown.BlockAlignment(body)
		if ok {
			body = strings.TrimRight(body[:end], " \t")
		}
	}
	from, through = min(max(from-bodyStart, 0), len(body)), min(max(through-bodyStart, 0), len(body))
	if block.Quote > 0 {
		body, from, through = markdownUnquotedBody(body, block.Quote, from, through)
	}
	style := markdownBlockStyles[target]
	if target > markdownParagraphStyle && target < markdownBulletStyle {
		body = strings.ReplaceAll(body, "\n", " ")
	}
	part := markdownBlockValue(body, style.prefix, style.suffix)
	if target < markdownBulletStyle && block.Align != markdown.AlignLeft {
		part += " " + markdown.AlignmentMarker(block.Align)
	}
	if target == markdownQuoteStyle {
		from += 2 * strings.Count(body[:from], "\n")
		through += 2 * strings.Count(body[:through], "\n")
	}
	return part, len(style.prefix) + from, len(style.prefix) + through, true
}
