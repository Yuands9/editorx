package editor

import (
	"fmt"
	"strings"

	"github.com/Yuands9/editorx/internal/markdownoutput/markdownsyntax"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

func (input *markdownPreviewInput) drawTaskActions(d *ui.DrawContext) {
	if input.toggleTask == nil || input.blocked {
		return
	}
	for index, task := range input.preview.View.Tasks() {
		bounds := task.Bounds.Offset(d.Rect.X, d.Rect.Y-input.preview.Offset)
		if bounds.X < d.Rect.X || bounds.Right() > d.Rect.Right() ||
			bounds.Y < d.Rect.Y || bounds.Bottom() > d.Rect.Bottom() {
			continue
		}
		id := input.preview.TaskPart(index)
		if d.Canvas.Hovered() == id || d.Canvas.FocusVisible() == id {
			d.Canvas.RoundedBorder(gfx.Rect{X: bounds.X - 2, Y: bounds.Y - 2, Width: bounds.Width + 4, Height: bounds.Height + 4},
				4, 1, d.Theme.Primary, gfx.Color{})
		}
		if task.Offset+2 > len(input.source) {
			continue
		}
		line, _, _ := strings.Cut(input.source[task.Offset+2:], "\n")
		label := uiText("任务清单")
		if name := strings.TrimSpace(line); name != "" {
			label = fmt.Sprintf(uiText("任务 · %s"), name)
		}
		d.Canvas.HitWithOptions(id, bounds, label, gfx.HitOptions{
			Role: gfx.RoleCheckbox, Cursor: gfx.PointerCursorHand, Checked: task.Checked,
		})
	}
}

func (m *editorApp) toggleMarkdownTask(tab *editorTab, task components.MarkdownTask) {
	if tab != m.active || tab.source.readOnly || tab.protection != nil || m.interactionBlocked() {
		return
	}
	editor := tab.source.text
	source := editor.CommittedString()
	edit := tab.markdownTextEdit
	if editor.CompositionActive() || tab.markdownInput.source != source || tab.markdown.Source != source ||
		edit != nil && edit.source != source {
		return
	}
	offset := task.Offset
	if offset < 1 || offset+1 >= len(source) || source[offset-1] != '[' || source[offset+1] != ']' {
		return
	}
	if metadata, ok := markdownsyntax.Metadata(source); ok && offset < metadata.End {
		return
	}
	replacement := "x"
	switch source[offset] {
	case 'x', 'X':
		replacement = " "
	case ' ':
	default:
		return
	}
	start := editor.RuneIndex(offset)
	editor.BreakUndoGroup()
	editor.ReplaceRange(text.Range{Start: start, End: start + 1}, replacement)
	editor.BreakUndoGroup()
	tab.markdown.Source = editor.CommittedString()
	tab.markdownPreviewAt = 0
	if edit != nil {
		edit.source = tab.markdown.Source
		if edit.structure != nil && offset >= edit.start && offset < edit.end {
			block := tab.markdown.ParsedDocument().Blocks[edit.index]
			_, edit.structure = structuredMarkdownText(edit.source, block)
		}
		edit.focus = true
	} else {
		tab.markdownInput.focus = true
	}
	m.invalidator.Invalidate()
}
