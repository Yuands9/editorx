package editor

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/vivaui/viva/markdown"
)

func (live *markdownLiveInput) pickMarkdownFormat() {
	if !live.available() || live.tab.source.text.CompositionActive() {
		return
	}
	input := &live.tab.markdownInput
	if input.formatBrush != 0 {
		input.formatBrush = 0
		input.focus = true
		return
	}
	editor := live.tab.source.text
	active := editor.ByteOffset(editor.Caret())
	selection := editor.Selection()
	from, through := editor.ByteOffset(min(selection.Start, selection.End)), editor.ByteOffset(max(selection.Start, selection.End))
	if from != through {
		active = from
	}
	doc := markdownContentDocument(live.document(), active)
	block := markdownLiveBlock(doc, active)
	if block == nil {
		return
	}
	spans := doc.Spans(block)
	if block.Kind == markdown.Table {
		cell, _, ok := markdownLiveCell(doc, block, active)
		if ok {
			spans = doc.CellSpans(cell)
		}
	}
	for _, span := range spans {
		from := int(span.Source) - 1
		if from >= 0 && from <= active && active < from+len(span.Text) {
			input.formatBrush = span.Style
			break
		}
	}
	if input.formatBrush != 0 {
		live.app.status = uiText("请选择要应用格式的文字")
	}
	input.focus = true
}

func (live *markdownLiveInput) applyMarkdownFormat() {
	input, editor := &live.tab.markdownInput, live.tab.source.text
	selection := editor.Selection()
	if input.formatBrush == 0 || selection.Start == selection.End || editor.CompositionActive() {
		return
	}
	style := input.formatBrush
	input.formatBrush = 0
	source := editor.CommittedString()
	from, through := editor.ByteOffset(min(selection.Start, selection.End)), editor.ByteOffset(max(selection.Start, selection.End))
	value := source[from:through]
	trimmed := strings.TrimSpace(value)
	if trimmed == "" || strings.ContainsRune(trimmed, '\n') {
		return
	}
	from += len(value) - len(strings.TrimLeftFunc(value, unicode.IsSpace))
	through = from + len(trimmed)
	if block := markdownLiveBlock(markdownContentDocument(live.document(), from), from); block != nil && block.Kind == markdown.Code {
		return
	}
	open, close := "", ""
	marker := ""
	if style&markdown.Bold != 0 && !live.headingAtCaret() {
		marker += "**"
	}
	if style&markdown.Italic != 0 {
		marker += "*"
	}
	if style&markdown.Mono != 0 && !strings.ContainsRune(trimmed, '\x60') {
		open, close = "\x60", "\x60"
	}
	if marker != "" {
		open, close = marker+open, close+marker
	}
	if style&markdown.Strike != 0 {
		open, close = "~~"+open, close+"~~"
	}
	if style&markdown.Highlight != 0 {
		open, close = "=="+open, close+"=="
	}
	if style&markdown.Underline != 0 {
		open, close = "<u>"+open, close+"</u>"
	}
	if r, g, b, colored := style.TextColor(); colored {
		open = fmt.Sprintf("%s%02X%02X%02X\">%s", markdown.TextColorOpen, r, g, b, open)
		close += markdown.TextColorClose
	}
	if open == "" || markdownWrappedBy(source, from, through, open, close) {
		return
	}
	value = open + trimmed + close
	if live.canReplace(source, from, through, value) {
		live.replaceWithSelection(from, through, value, from+len(open), from+len(open)+len(trimmed))
	}
}
