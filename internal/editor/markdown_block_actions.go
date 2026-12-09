package editor

import (
	"sort"
	"strings"

	"github.com/Yuands9/editorx/internal/markdownoutput/markdownsyntax"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
)

func (live *markdownLiveInput) blockAt(at int) (*markdown.Block, int) {
	doc := live.document()
	if at < 0 {
		editor := live.tab.source.text
		at = editor.ByteOffset(editor.Caret())
		return markdownLiveBlock(doc, at), at
	}
	return markdownBlockAtStart(markdownContentDocument(doc, at), at), at
}

func (live *markdownLiveInput) convertBlockAt(at int, style markdownBlockStyle) {
	if style.prefix == markdownColumnsPrefix {
		live.convertToColumns(at)
		return
	}
	block, _ := live.blockAt(at)
	if block == nil || !live.available() || live.tab.source.text.CompositionActive() {
		return
	}
	editor := live.tab.source.text
	if block.Kind == markdown.Details || block.Kind == markdown.Code && block.FenceClose >= 0 {
		body := block.Text
		if block.Kind == markdown.Details {
			body = strings.TrimSpace(editor.CommittedString()[block.BodyStart:block.BodyEnd])
		}
		value := markdownBlockValue(body, style.prefix, style.suffix)
		if markdownLiveNeighborsSafe(live.document(), editor.CommittedString(), block.Start, block.End, value) {
			live.replace(block.Start, block.End, value, block.Start+len(style.prefix))
			live.tab.markdownInput.focus = true
		}
		return
	}
	selection := editor.Selection()
	editor.MoveTo(editor.RuneIndex(block.Start), false)
	before := editor.CommittedString()
	live.formatBlock(style.prefix, style.suffix)
	if editor.CommittedString() == before {
		editor.SetSelection(selection)
	}
	live.tab.markdownInput.focus = true
}

func (live *markdownLiveInput) removeBlockAt(at int, copyFirst bool) {
	block, _ := live.blockAt(at)
	if block == nil || !live.available() || live.tab.source.text.CompositionActive() {
		return
	}
	source := live.tab.source.text.CommittedString()
	doc := live.document()
	from, to := markdownBlockRemoval(source, block, markdownBlockEditScope(doc, at, len(source)))
	if !markdownLiveNeighborsSafe(doc, source, from, to, "") {
		live.reject()
		return
	}
	if copyFirst {
		if err := app.SetClipboardText(source[block.Start:block.End]); err != nil {
			live.app.fail(err)
			return
		}
	}
	live.replace(from, to, "", from)
	live.tab.markdownInput.focus = true
}

func (live *markdownLiveInput) copyBlockAt(at int) {
	block, _ := live.blockAt(at)
	if block == nil || !live.available() {
		return
	}
	source := live.tab.source.text.CommittedString()
	if err := app.SetClipboardText(source[block.Start:block.End]); err != nil {
		live.app.fail(err)
		return
	}
	live.app.status = uiText("已复制 Markdown 块")
	live.tab.markdownInput.focus = true
}

func (live *markdownLiveInput) canIndentBlock(block *markdown.Block) (indent, outdent bool) {
	if block == nil || live.tab == nil {
		return false, false
	}
	if block.Kind != markdown.Item {
		return block.Quote > 0 && block.Kind == markdown.Paragraph, block.Quote > 0 && block.Kind == markdown.Paragraph
	}
	doc := markdownContentDocument(live.tab.markdown.ParsedDocument(), block.Start)
	index := sort.Search(len(doc.Blocks), func(i int) bool { return doc.Blocks[i].Start >= block.Start })
	for i := index - 1; i >= 0; i-- {
		previous := doc.Blocks[i]
		if previous.Kind != markdown.Item || previous.Quote != block.Quote || previous.Level < block.Level {
			break
		}
		if previous.Level == block.Level {
			return true, block.Level > 0
		}
	}
	return false, block.Level > 0
}

func (live *markdownLiveInput) indentBlockAt(at, direction int) {
	block, caret := live.blockAt(at)
	doc := live.document()
	if at < 0 {
		block = markdownLiveBlock(markdownContentDocument(doc, caret), caret)
	}
	if block == nil || !live.available() || live.tab.source.text.CompositionActive() {
		return
	}
	indent, outdent := live.canIndentBlock(block)
	if direction > 0 && !indent || direction < 0 && !outdent {
		return
	}
	source := live.tab.source.text.CommittedString()
	from, to := block.Start, block.End
	blocks := markdownContentDocument(doc, from).Blocks
	if block.Kind == markdown.Item {
		index := sort.Search(len(blocks), func(i int) bool { return blocks[i].Start > from })
		for ; index < len(blocks); index++ {
			next := blocks[index]
			if next.Quote != block.Quote || next.Level <= block.Level || strings.TrimSpace(source[to:next.Start]) != "" {
				break
			}
			to = next.End
		}
	}
	lines := strings.Split(source[from:to], "\n")
	for i, line := range lines {
		if block.Kind == markdown.Item {
			quote := markdown.QuotePrefixUpTo(line, block.Quote)
			indentation := len(line[quote:]) - len(strings.TrimLeft(line[quote:], " \t"))
			if direction > 0 {
				lines[i] = line[:quote] + "  " + line[quote:]
			} else if indentation > 0 {
				remove := min(2, indentation)
				if line[quote] == '\t' {
					remove = 1
				}
				lines[i] = line[:quote] + line[quote+remove:]
			}
		} else if direction > 0 {
			lines[i] = "> " + line
		} else {
			lines[i] = line[markdown.QuotePrefixUpTo(line, 1):]
		}
	}
	value := strings.Join(lines, "\n")
	if value == source[from:to] || !markdownLiveNeighborsSafe(doc, source, from, to, value) {
		return
	}
	live.replace(from, to, value, from)
	live.tab.markdownInput.focus = true
}

func (live *markdownLiveInput) insertMarkdownBlock(after int, content string) {
	live.insertBlockBelow(after, content, 0, 0)
}

func (live *markdownLiveInput) insertBlockBelow(after int, content string, selectionStart, selectionEnd int) {
	if !live.available() || live.tab.source.text.CompositionActive() {
		return
	}
	editor := live.tab.source.text
	source := editor.CommittedString()
	block, at := live.blockAt(after)
	doc := live.document()
	if metadata, ok := markdownsyntax.Metadata(source); ok && at < metadata.End {
		live.reject()
		return
	}
	from, through := 0, len(source)
	if group := markdownLiveBlock(doc, at); group != nil && group.Kind == markdown.Columns && !strings.HasPrefix(content, markdownColumnsPrefix) {
		if part, ok := group.ColumnGroup.ContentAt(at); ok {
			from, through = part.Start, part.End
			block = markdownLiveBlock(&part.Document, at)
		}
	}
	if block != nil {
		if block.Kind == markdown.Code && block.FenceClose < 0 {
			live.reject()
			return
		}
		at = block.End
	} else if after >= 0 {
		return
	}
	// Fill an existing blank line without inserting another paragraph gap.
	before, tail := markdownBlockPadding(source, at, markdownBlockScope{start: from, end: through})
	value := before + content + tail
	if !markdownLiveNeighborsSafe(doc, source, at, at, value) {
		live.reject()
		return
	}
	start := at + len(before)
	if selectionStart == 0 && selectionEnd == 0 {
		for _, prefix := range []string{"## ", "- [ ] ", "- ", "1. ", "> [!NOTE]\n> ", "> "} {
			if strings.HasPrefix(content, prefix) {
				selectionStart = len(prefix)
				break
			}
		}
		selectionEnd = len(content)
		if strings.HasPrefix(content, markdownDetailsPrefix) {
			selectionStart, selectionEnd = len(markdownDetailsPrefix), len(content)-len(markdownDetailsSuffix)
		} else if content == "~~~\n\n~~~" {
			selectionStart, selectionEnd = 4, 4
		} else if content == "---" {
			selectionStart, selectionEnd = 3, 3
		}
	}
	live.replace(at, at, value, start+selectionStart)
	editor.SetSelection(text.Range{
		Start: editor.RuneIndex(start + selectionStart),
		End:   editor.RuneIndex(start + selectionEnd),
	})
	live.tab.markdownInput.focus = true
}
