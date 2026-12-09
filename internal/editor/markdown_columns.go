package editor

import (
	"fmt"
	"math"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/window"
)

const (
	markdownColumnsPrefix = markdown.ColumnsOpen + "050 -->\n\n"
	markdownColumnsSuffix = "\n\n" + markdown.ColumnsMiddle + "\n\n\n\n" + markdown.ColumnsClose
)

type markdownColumnDrag struct {
	id                       gfx.ID
	source                   string
	start, percent, original int
	x, width, grab           float32
}

func markdownContentDocument(doc *markdown.Document, offset int) *markdown.Document {
	if block := markdownLiveBlock(doc, offset); block != nil && block.Kind == markdown.Columns {
		if part, ok := block.ColumnGroup.ContentAt(offset); ok {
			return &part.Document
		}
	}
	return doc
}

func markdownColumnEditAllowed(source string, part *markdown.ColumnContent, start, end int, value string) bool {
	if part == nil || end > part.End {
		return false
	}
	if !strings.Contains(value, "editorx:") && !strings.Contains(source[part.Start:part.End], "editorx:") {
		return true
	}
	from := max(part.Start, strings.LastIndexByte(source[:start], '\n')+1)
	through := part.End
	if newline := strings.IndexByte(source[end:part.End], '\n'); newline >= 0 {
		through = end + newline
	}
	for _, line := range strings.Split(source[from:start]+value+source[end:through], "\n") {
		if markdown.IsColumnMarker(line) {
			return false
		}
	}
	return true
}

func (live *markdownLiveInput) insertColumns(after int) {
	live.insertBlockBelow(after, markdownColumnsPrefix+markdownColumnsSuffix, len(markdownColumnsPrefix), len(markdownColumnsPrefix))
}

func (live *markdownLiveInput) convertToColumns(at int) {
	if !live.available() || live.tab.source.text.CompositionActive() {
		return
	}
	block, caret := live.blockAt(at)
	if block == nil {
		live.insertColumns(at)
		return
	}
	if block.Kind == markdown.Columns || markdownBlockEditScope(live.document(), caret, len(live.tab.source.text.CommittedString())).side >= 0 {
		return
	}
	source := live.tab.source.text.CommittedString()
	raw := source[block.Start:block.End]
	value := markdownColumnsPrefix + raw + markdownColumnsSuffix
	doc := live.document()
	var parsed markdown.Document
	parsed.Parse(value)
	if len(parsed.Blocks) != 1 || parsed.Blocks[0].Kind != markdown.Columns ||
		!markdownLiveNeighborsSafe(doc, source, block.Start, block.End, value) {
		live.reject()
		return
	}
	caret = block.Start + len(markdownColumnsPrefix) + min(max(caret-block.Start, 0), len(raw))
	live.replace(block.Start, block.End, value, caret)
	live.tab.markdownInput.focus = true
}

func (input *markdownPreviewInput) columnDividerID(index int) gfx.ID {
	// The scrollbar follows tasks, then disclosure actions and column dividers.
	return input.detailPart(len(input.preview.View.Details()) + index)
}

func (input *markdownPreviewInput) previewColumnWidth(start, saved int) int {
	drag := input.columnDrag
	if !drag.id.IsZero() && drag.start == start && drag.source == input.source {
		return drag.percent
	}
	return saved
}

func (input *markdownPreviewInput) drawMarkdownColumns(d *ui.DrawContext) {
	groups := input.preview.View.ColumnGroups()
	if len(groups) == 0 {
		return
	}
	d.Canvas.Clip(d.Rect)
	defer d.Canvas.Unclip()
	caret := -1
	if input.live.enabled && d.Canvas.Focused() == input.id {
		editor := input.live.tab.source.text
		caret = editor.ByteOffset(editor.Caret())
	}
	for i, group := range groups {
		x, y := d.Rect.X, d.Rect.Y-input.preview.Offset
		bounds := group.Bounds.Offset(x, y)
		if bounds.Bottom() < d.Rect.Y || bounds.Y > d.Rect.Bottom() {
			continue
		}
		for side, part := range group.Contents {
			bounds := part.Bounds.Offset(x, y)
			border := d.Theme.Border
			focused := part.Start <= caret && caret <= part.End
			if focused {
				border = d.Theme.Primary
				border.Alpha *= .4
			}
			d.Canvas.RoundedOutline(bounds, 5, 1, border)
			if input.live.enabled && part.Start == part.End && !focused {
				placeholder := uiText("左栏")
				if side == 1 {
					placeholder = uiText("右栏")
				}
				d.Canvas.Label(placeholder, gfx.Rect{X: bounds.X + 24, Y: bounds.Y + 8, Width: max(1, bounds.Width-32), Height: 22},
					gfx.TextStyle{Size: 12, Color: d.Theme.MutedForeground})
			}
		}
		divider := group.Divider.Offset(x, y)
		divider.X += 1
		divider.Width -= 2
		id := input.columnDividerID(i)
		if d.Canvas.Hovered() == id || input.columnDrag.id == id {
			tint := d.Theme.Primary
			tint.Alpha *= .65
			d.Canvas.Rounded(gfx.Rect{X: divider.X + (divider.Width-2)/2, Y: max(divider.Y, d.Rect.Y), Width: 2,
				Height: min(divider.Bottom(), d.Rect.Bottom()) - max(divider.Y, d.Rect.Y)}, 1, tint)
		}
		if input.live.enabled && !input.blocked {
			d.Canvas.HitWithOptions(id, divider, uiText("调整分栏宽度"), gfx.HitOptions{
				Role: gfx.RoleSeparator, Cursor: gfx.PointerCursorResizeHorizontal, SkipFocus: true,
				Value: fmt.Sprintf("%d%% / %d%%", group.Percent, 100-group.Percent),
			})
		}
	}
}

func (input *markdownPreviewInput) columnDividerPointer(event gfx.PointerEvent) gfx.EventResult {
	if input.preview == nil || !input.live.available() {
		return gfx.EventResult{}
	}
	drag := &input.columnDrag
	if drag.id.IsZero() {
		if event.Kind != gfx.PointerDown || event.Button != gfx.PointerButtonPrimary {
			return gfx.EventResult{}
		}
		for index, group := range input.preview.View.ColumnGroups() {
			if event.Target != input.columnDividerID(index) {
				continue
			}
			if input.live.tab.source.text.CompositionActive() {
				return gfx.EventResult{Handled: true}
			}
			divider := input.bounds.X + group.Divider.X
			*drag = markdownColumnDrag{
				id: event.Target, source: input.source, start: group.Start, percent: group.Percent,
				original: group.Percent, x: input.bounds.X + group.Bounds.X,
				width: group.Bounds.Width - group.Divider.Width, grab: event.X - divider,
			}
			input.live.dragging, input.live.follow = false, false
			return gfx.EventResult{Handled: true, Repaint: true}
		}
		return gfx.EventResult{}
	}
	switch event.Kind {
	case gfx.PointerMove:
		if event.Captured && drag.width > 0 {
			percent := int(math.Round(float64(100 * (event.X - drag.x - drag.grab) / drag.width)))
			percent = min(max(percent, markdown.ColumnsMinPercent), markdown.ColumnsMaxPercent)
			if percent != drag.percent {
				drag.percent = percent
				input.preview.Relayout()
				return gfx.EventResult{Handled: true, Repaint: true, PreferLatestFrame: true}
			}
		}
	case gfx.PointerUp:
		input.finishColumnDrag()
		return gfx.EventResult{Handled: true, Repaint: true}
	case gfx.PointerExit:
		if !event.Captured {
			*drag = markdownColumnDrag{}
			input.preview.Relayout()
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	return gfx.EventResult{Handled: true}
}

func (input *markdownPreviewInput) finishColumnDrag() {
	drag := input.columnDrag
	input.columnDrag = markdownColumnDrag{}
	input.preview.Relayout()
	editor := input.live.tab.source.text
	source := editor.CommittedString()
	if source != drag.source || drag.original == drag.percent || editor.CompositionActive() {
		return
	}
	start := drag.start + len(markdown.ColumnsOpen)
	selection := editor.Selection()
	editor.BreakUndoGroup()
	editor.ReplaceRange(text.Range{Start: editor.RuneIndex(start), End: editor.RuneIndex(start + 3)}, fmt.Sprintf("%03d", drag.percent))
	editor.SetSelection(selection)
	editor.BreakUndoGroup()
	input.live.changed()
	input.live.follow = false
}

func (live *markdownLiveInput) moveAcrossColumnBoundary(command window.TextCommand, doc *markdown.Document, sourceLength, from, to int) bool {
	switch command {
	case window.TextMoveLeft, window.TextMoveRight, window.TextMoveLeftAndModifySelection, window.TextMoveRightAndModifySelection:
	default:
		return false
	}
	editor := live.tab.source.text
	at := editor.ByteOffset(editor.Caret())
	block := markdownLiveBlock(doc, at)
	if block == nil || block.Kind != markdown.Columns {
		return false
	}
	lanes := &block.ColumnGroup.Contents
	left := command == window.TextMoveLeft || command == window.TextMoveLeftAndModifySelection
	extend := command == window.TextMoveLeftAndModifySelection || command == window.TextMoveRightAndModifySelection
	if !extend && from != to {
		return false
	}
	destination := -1
	switch {
	case left && at <= lanes[0].Start:
		destination = lanes[0].Start
		if block.Start > 0 {
			destination = block.Start - 1
		}
	case !left && at < lanes[0].Start:
		destination = lanes[0].Start
	case left && at > lanes[0].End && at <= lanes[1].Start:
		destination = lanes[0].End
	case !left && at >= lanes[0].End && at < lanes[1].Start:
		destination = lanes[1].Start
	case left && at > lanes[1].End:
		destination = lanes[1].End
	case !left && at >= lanes[1].End:
		destination = lanes[1].End
		if block.End < sourceLength {
			destination = block.End + 1
		}
	}
	if destination < 0 {
		return false
	}
	if !extend {
		editor.MoveTo(editor.RuneIndex(destination), false)
	}
	return true
}
