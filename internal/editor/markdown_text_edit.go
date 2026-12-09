package editor

import (
	"errors"
	"slices"
	"sort"
	"strings"

	"github.com/Yuands9/editorx/internal/markdownoutput/markdownsyntax"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"github.com/yuin/goldmark/ast"
	goldmarktext "github.com/yuin/goldmark/text"
)

type markdownTextEdit struct {
	source, initial   string
	index, start, end int
	heading           bool
	label             string
	structure         *markdownTextStructure
	code              *markdownCodeEdit
	field             ui.Field
	focus             bool
	problem           string
}

func (input *markdownPreviewInput) textBlockAt(point gfx.Point) int {
	if input.editTextBlock == nil || input.preview == nil || input.source != input.preview.Source ||
		point.X < input.bounds.X || point.X >= input.bounds.Right() ||
		point.Y < input.bounds.Y || point.Y >= input.bounds.Bottom() {
		return -1
	}
	y := point.Y - input.bounds.Y + input.preview.Offset
	anchors := input.preview.View.Anchors()
	index := sort.Search(len(anchors), func(i int) bool { return anchors[i].Bottom > y })
	if index == len(anchors) || y < anchors[index].Top {
		return -1
	}
	blocks := input.preview.ParsedDocument().Blocks
	if index >= len(blocks) || blocks[index].Start != anchors[index].Start {
		return -1
	}
	if !editableMarkdownTextBlock(blocks[index]) {
		return -1
	}
	return index
}

func editableMarkdownTextBlock(block markdown.Block) bool {
	return block.Kind == markdown.Heading || block.Kind == markdown.Item || block.Kind == markdown.Paragraph || block.Kind == markdown.Code
}

func hasMarkdownTextPrefixes(block markdown.Block) bool {
	return block.Kind == markdown.Item || block.Kind == markdown.Paragraph && (block.Quote > 0 || block.Level > 0)
}

func markdownTextLabels(block markdown.Block) (menu, field string) {
	switch {
	case block.Kind == markdown.Heading:
		return "编辑标题", "编辑 Markdown 标题"
	case block.Kind == markdown.Code:
		return "编辑代码块", "编辑 Markdown 代码块"
	case block.Task != markdown.NotTask:
		return "编辑任务项", "编辑 Markdown 任务项"
	case block.Kind == markdown.Item:
		return "编辑列表项", "编辑 Markdown 列表项"
	case block.Quote > 0:
		return "编辑引用", "编辑 Markdown 引用"
	default:
		return "编辑段落", "编辑 Markdown 段落"
	}
}

type markdownTextLine struct {
	prefix, suffix string
}

type markdownTextStructure struct {
	lines        []markdownTextLine
	continuation string
	item         bool
}

// structuredMarkdownText separates the editable text from the exact source
// prefix, trailing whitespace and hard breaks of each original line.
func structuredMarkdownText(source string, block markdown.Block) (string, *markdownTextStructure) {
	lines := strings.Split(source[block.Start:block.End], "\n")
	structure := &markdownTextStructure{lines: make([]markdownTextLine, len(lines)), item: block.Kind == markdown.Item}
	for i, line := range lines {
		quoteEnd := markdown.QuotePrefix(line)
		start := len(line) - len(strings.TrimLeft(line[quoteEnd:], " \t"))
		structure.continuation = line[:start]
		if i == 0 && structure.item {
			markerEnd := start + strings.IndexAny(line[start:], ".)+*-") + 1
			padding := line[markerEnd:]
			padding = padding[:len(padding)-len(strings.TrimLeft(padding, " \t"))]
			structure.continuation += strings.Repeat(" ", markerEnd-start+max(1, len(padding)))
			start = block.ItemTextStart - block.Start
		}
		end := start + len(strings.TrimRight(line[start:], " \t"))
		structure.lines[i] = markdownTextLine{prefix: line[:start], suffix: line[end:]}
		lines[i] = line[start:end]
	}
	return strings.Join(lines, "\n"), structure
}

func (structure *markdownTextStructure) sourceText(value string) string {
	lines := strings.Split(strings.TrimRight(value, "\n"), "\n")
	for i, line := range lines {
		if i >= len(structure.lines) {
			lines[i] = structure.continuation + line
			continue
		}
		original := structure.lines[i]
		if i == 0 && structure.item && line != "" && !strings.HasSuffix(original.prefix, " ") &&
			!strings.HasSuffix(original.prefix, "\t") {
			line = " " + line
		}
		lines[i] = original.prefix + line + original.suffix
	}
	return strings.Join(lines, "\n")
}

func markdownBlockShape(source string) []ast.NodeKind {
	doc := markdownGFMParser.Parse(goldmarktext.NewReader([]byte(source)))
	var shape []ast.NodeKind
	_ = ast.Walk(doc, func(node ast.Node, entering bool) (ast.WalkStatus, error) {
		if node.Type() == ast.TypeInline || node.Kind() == ast.KindTextBlock {
			return ast.WalkSkipChildren, nil
		}
		if entering {
			shape = append(shape, node.Kind())
		} else {
			shape = append(shape, ast.KindDocument)
		}
		return ast.WalkContinue, nil
	})
	return shape
}

// markdownTextRange identifies the original source range being edited. For a
// heading, the ATX marks, alignment comment and surrounding space stay outside.
func markdownTextRange(source string, block markdown.Block) (start, end int, ok bool) {
	if !editableMarkdownTextBlock(block) {
		return 0, 0, false
	}
	if metadata, ok := markdownsyntax.Metadata(source); ok && block.Start < metadata.End {
		return 0, 0, false
	}
	if block.Kind == markdown.Code {
		start, end := markdownCodeRange(source, block)
		return start, end, true
	}
	if block.HeadingTextEnd > 0 {
		line := source[block.Start:block.HeadingTextEnd]
		quote := markdown.QuotePrefixUpTo(line, block.Quote)
		title := line[quote:]
		leading := len(title) - len(strings.TrimLeft(title, " \t"))
		_, end, _ := markdown.BlockAlignment(title)
		return block.Start + quote + leading, block.Start + quote + len(strings.TrimRight(title[:end], " \t")), true
	}
	body := source[block.Start:block.End]
	if hasMarkdownTextPrefixes(block) {
		return block.Start, block.End, true
	}
	if block.Kind == markdown.Paragraph {
		parsed := markdownGFMParser.Parse(goldmarktext.NewReader([]byte(body)))
		first := parsed.FirstChild()
		if first == nil || first.Kind() != ast.KindParagraph || first.NextSibling() != nil {
			return 0, 0, false
		}
		return block.Start, block.End, true
	}
	quoteEnd := markdown.QuotePrefix(body)
	body = body[quoteEnd:]
	bodyStart := block.Start + quoteEnd
	indent := len(body) - len(strings.TrimLeft(body, " \t"))
	prefix := indent + block.Level
	_, alignmentEnd, _ := markdown.BlockAlignment(body)
	textEnd := len(strings.TrimRight(body[:alignmentEnd], " \t"))
	closing := len(strings.TrimRight(body[:textEnd], "#"))
	if closing >= prefix && closing < textEnd && (closing == prefix || body[closing-1] == ' ') {
		textEnd = closing
	}
	content := body[prefix:max(prefix, textEnd)]
	trimmed := strings.TrimSpace(content)
	if trimmed == "" {
		return bodyStart + prefix, bodyStart + prefix, true
	}
	start = bodyStart + prefix + strings.Index(content, trimmed)
	return start, start + len(trimmed), true
}

// An HTML block and a following Markdown paragraph can share a layout block.
func markdownLiveImageEdit(source string, block markdown.Block, image markdown.InlineObject, start, end int, value string) bool {
	if !image.Image || image.Start < block.Start || image.End > block.End ||
		start < image.Start || end > image.End || strings.ContainsRune(value, '\n') {
		return false
	}
	replacement := source[image.Start:start] + value + source[end:image.End]
	var parsed markdown.Document
	parsed.Parse(replacement)
	next := parsed.InlineObjectAt(0)
	if !next.Image || next.End != len(replacement) {
		return false
	}

	document := markdownGFMParser.Parse(goldmarktext.NewReader([]byte(source[block.Start:block.End])))
	for node := document.FirstChild(); node != nil; node = node.NextSibling() {
		if node.Kind() != ast.KindParagraph {
			continue
		}
		lines := node.Lines()
		for i := 0; i < lines.Len(); i++ {
			line := lines.At(i)
			if block.Start+line.Start <= image.Start && image.End <= block.Start+line.Stop {
				return true
			}
		}
	}
	return false
}

func validateMarkdownTextEdit(source string, blocks []markdown.Block, index int, next string, removed bool, codeBody string) bool {
	var parsed markdown.Document
	parsed.Parse(next)
	delta := len(next) - len(source)
	want := len(blocks)
	if removed {
		want--
	}
	if len(parsed.Blocks) != want {
		return false
	}
	current := 0
	for i, block := range blocks {
		if removed && i == index {
			continue
		}
		if i >= index {
			block.End += delta
		}
		if i > index {
			block.Start += delta
		}
		got := parsed.Blocks[current]
		current++
		if i == index && block.Kind == markdown.Code {
			closing := block.FenceClose
			if closing >= 0 {
				closing += delta
			} else {
				block.End = len(strings.TrimSuffix(next, "\n"))
			}
			if got.FenceClose != closing || got.Text != codeBody {
				return false
			}
		}
		if got.Start != block.Start || got.End != block.End || got.Kind != block.Kind ||
			got.Level != block.Level || got.Quote != block.Quote || got.Columns != block.Columns ||
			got.Number != block.Number || got.Task != block.Task {
			return false
		}
		if i == index && got.Kind == markdown.Paragraph {
			if _, _, ok := markdownTextRange(next, got); !ok {
				return false
			}
		}
	}
	return true
}

func (m *editorApp) openMarkdownTextEdit(tab *editorTab, index int) bool {
	if tab != m.active || tab.format() != "Markdown" || tab.protection != nil || tab.source.readOnly || m.interactionBlocked() ||
		tab.source.text.CompositionActive() {
		return false
	}
	if edit := tab.markdownTextEdit; edit != nil {
		if edit.index == index && edit.source == tab.source.text.CommittedString() {
			edit.focus = true
			return true
		}
		removed := edit.removesParagraph(edit.field.GetEditor().CommittedString())
		if err := m.commitMarkdownTextEdit(tab); err != nil {
			edit.problem, edit.focus = err.Error(), true
			m.invalidator.Invalidate()
			return true
		}
		if removed && edit.index < index {
			index--
		}
	}
	source := tab.source.text.CommittedString()
	if source != tab.markdown.Source {
		return false
	}
	blocks := tab.markdown.ParsedDocument().Blocks
	if index < 0 || index >= len(blocks) {
		return false
	}
	block := blocks[index]
	start, end, ok := markdownTextRange(source, block)
	if !ok {
		m.status = uiText("此处请在 Markdown 源码中编辑")
		return false
	}
	_, label := markdownTextLabels(block)
	edit := &markdownTextEdit{
		source: source, initial: source[start:end], index: index, start: start, end: end,
		heading: block.Kind == markdown.Heading, label: label, focus: true,
	}
	if block.Kind == markdown.Code {
		edit.initial, edit.code = newMarkdownCodeEdit(source, block, start, end)
	} else if hasMarkdownTextPrefixes(block) {
		edit.initial, edit.structure = structuredMarkdownText(source, block)
	}
	editor := text.NewEditor(edit.initial)
	editor.MoveTo(editor.RuneCount(), false)
	edit.field.Bind(editor)
	tab.markdownTextEdit = edit
	tab.markdownInput.selection.Clear()
	tab.markdownInput.focus = false
	tab.markdown.Selection = components.MarkdownSelection{}
	m.invalidator.Invalidate()
	return true
}

func (m *editorApp) finishMarkdownTextEdit(tab *editorTab) {
	tab.markdownTextEdit = nil
	if m.active == tab && tab.markdownMode != "编辑" {
		tab.markdownInput.focus = true
	}
	m.invalidator.Invalidate()
}

func (edit *markdownTextEdit) removesParagraph(value string) bool {
	return !edit.heading && edit.structure == nil && edit.code == nil && strings.TrimSpace(value) == ""
}

func (m *editorApp) commitMarkdownTextEdit(tab *editorTab) error {
	edit := tab.markdownTextEdit
	if edit == nil {
		return nil
	}
	input, editor := edit.field.GetEditor(), tab.source.text
	if input.CompositionActive() || editor.CompositionActive() {
		return errors.New(uiText("请先完成正文中的中文选词"))
	}
	value := strings.ReplaceAll(input.CommittedString(), "\r\n", "\n")
	if value == edit.initial {
		m.finishMarkdownTextEdit(tab)
		return nil
	}
	source := editor.CommittedString()
	if source != edit.source || tab.source.readOnly || tab.protection != nil || tab.format() != "Markdown" {
		return errors.New(uiText("Markdown 源码已变化，请复制修改内容后重新打开编辑"))
	}
	if strings.ContainsAny(value, "\r\x00") {
		return errors.New(uiText("修改内容含有不支持的字符"))
	}
	if edit.heading && strings.ContainsRune(value, '\n') {
		return errors.New(uiText("Markdown 标题只能输入一行"))
	}
	removed := edit.removesParagraph(value)
	codeBody := ""
	if edit.code != nil {
		codeBody = value
		value = edit.code.sourceText(value)
	} else if edit.structure != nil {
		value = edit.structure.sourceText(value)
	} else if removed {
		value = ""
	} else if edit.heading {
		value = strings.TrimSpace(value)
		if value != "" && source[edit.start-1] == '#' {
			value = " " + value
		}
	} else {
		value = strings.TrimRight(value, "\n")
	}
	next := source[:edit.start] + value + source[edit.end:]
	tab.markdown.Source = source
	if !validateMarkdownTextEdit(source, tab.markdown.ParsedDocument().Blocks, edit.index, next, removed, codeBody) {
		if edit.code != nil {
			return errors.New(uiText("此修改会改变代码围栏，请在源码区编辑"))
		}
		return errors.New(uiText("此修改会改变 Markdown 块结构，请在源码区编辑"))
	}
	if (edit.structure != nil || edit.code != nil && (edit.code.quote > 0 || edit.code.indent > 0)) &&
		!slices.Equal(markdownBlockShape(source), markdownBlockShape(next)) {
		return errors.New(uiText("此修改会改变 Markdown 块结构，请在源码区编辑"))
	}
	start, end, replacement := trimHistoryReplacement(source, edit.start, edit.end, value)
	editor.BreakUndoGroup()
	editor.ReplaceRange(text.Range{Start: editor.RuneIndex(start), End: editor.RuneIndex(end)}, replacement)
	editor.BreakUndoGroup()
	tab.markdown.Source = editor.CommittedString()
	tab.markdownPreviewAt = 0
	m.finishMarkdownTextEdit(tab)
	return nil
}

func (m *editorApp) markdownTextEditor(c ui.C, tab *editorTab) {
	edit := tab.markdownTextEdit
	view := tab.markdownInput.bounds
	anchors := tab.markdown.View.Anchors()
	if edit == nil || m.active != tab || view.Height < 92 || view.Width < 125 {
		return
	}
	height := float32(136)
	if edit.heading {
		height = 92
	}
	y := view.Y
	if edit.index < len(anchors) {
		y += anchors[edit.index].Top - tab.markdown.Offset
		height = max(height, min(218, anchors[edit.index].Bottom-anchors[edit.index].Top+50))
	}
	if edit.problem != "" {
		height += 42
	}
	height = min(height, view.Height)
	bounds := gfx.Rect{X: view.X, Y: max(view.Y, min(view.Bottom()-height, y)), Width: view.Width, Height: height}
	label := uiText(edit.label)
	apply := func() {
		if err := m.commitMarkdownTextEdit(tab); err != nil {
			edit.problem, edit.focus = err.Error(), true
			m.invalidator.Invalidate()
		}
	}
	ui.Overlay(c.Part("markdown-text-editor"), ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: bounds}).Children(func() {
		m.workbenchFrame(ui.Column(c).Fill().Pad(6).Gap(4), 6).Background(m.theme.Card).
			Draw(func(d *ui.DrawContext) { d.Canvas.Block(d.Rect) }).Children(func() {
			var field ui.Box
			if edit.heading {
				field = ui.TextField(c.Part("heading"), &edit.field, label, "")
			} else {
				field = ui.TextArea(c.Part("paragraph"), &edit.field, label, "")
			}
			field.FillWidth().Grow(1).MinHeight(32).OnKey(func(event gfx.KeyEvent) gfx.EventResult {
				if event.Release || edit.field.GetEditor().CompositionActive() {
					return gfx.EventResult{}
				}
				if event.Key == gfx.KeyEscape && event.Modifiers == 0 {
					m.finishMarkdownTextEdit(tab)
					return gfx.EventResult{Handled: true, Repaint: true}
				}
				if edit.heading && event.Key == gfx.KeyEnter && event.Modifiers == 0 {
					apply()
					return gfx.EventResult{Handled: true, Repaint: true}
				}
				return gfx.EventResult{}
			})
			if !edit.field.GetEditor().CompositionActive() && field.Shortcut(ui.Ctrl, "enter") {
				c.After(apply)
			}
			if edit.focus {
				field.AutoFocus()
				edit.focus = false
			}
			if edit.problem != "" {
				ui.Wrap(c, edit.problem).FillWidth().FontSize(12).Color(m.theme.Danger)
			}
			ui.Row(c).FillWidth().Gap(6).Children(func() {
				ui.Spacer(c).Grow(1)
				if ui.Button(c, uiText("取消")).Ghost().Height(26).Clicked() {
					c.After(func() { m.finishMarkdownTextEdit(tab) })
				}
				if ui.Button(c, uiText("应用")).Height(26).Tooltip(uiText("应用 · Ctrl+Enter")).Clicked() {
					c.After(apply)
				}
			})
		})
	})
}
