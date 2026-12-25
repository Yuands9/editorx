package editor

import (
	"maps"
	"math"
	"slices"
	"strconv"
	"unicode/utf8"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

type markdownTableBorder struct {
	components.MarkdownTableBorder
	id gfx.ID
}

type markdownTableDrag struct {
	border  markdownTableBorder
	source  string
	anchor  float32
	initial []int
	value   int
	layout  markdown.TableLayout
	changed bool
}

func (input *markdownPreviewInput) previewTableLayout(start int, saved *markdown.TableLayout) *markdown.TableLayout {
	drag := &input.tableDrag
	if drag.changed && drag.border.SourceStart == start && drag.source == input.source {
		return &drag.layout
	}
	return saved
}

func (input *markdownPreviewInput) drawMarkdownTableBorders(d *ui.DrawContext, selected *markdown.Block, cell components.MarkdownTableCell) {
	input.tableBorders = input.tableBorders[:0]
	if !input.live.enabled || input.blocked || input.live.tab.source.text.CompositionActive() {
		return
	}
	d.Canvas.Clip(d.Rect)
	defer d.Canvas.Unclip()
	base := len(input.preview.View.Details()) + len(input.preview.View.ColumnGroups())
	input.preview.View.TableBorders(d.Rect, func(border components.MarkdownTableBorder) {
		bounds := border.Bounds
		label, cursor := "拖动调整行高", gfx.PointerCursorResizeVertical
		if border.Column {
			bounds.X, bounds.Width = bounds.X-4, 8
			label, cursor = "拖动调整列宽", gfx.PointerCursorResizeHorizontal
		} else {
			bounds.Y, bounds.Height = bounds.Y-4, 8
			bounds.X, bounds.Width = bounds.X+4, max(0, bounds.Width-8)
		}
		left, top := max(bounds.X, d.Rect.X), max(bounds.Y, d.Rect.Y)
		bounds = gfx.Rect{X: left, Y: top, Width: min(bounds.Right(), d.Rect.Right()) - left,
			Height: min(bounds.Bottom(), d.Rect.Bottom()) - top}
		if bounds.Width <= 0 || bounds.Height <= 0 {
			return
		}
		hit := bounds
		id := input.detailPart(base + len(input.tableBorders))
		input.tableBorders = append(input.tableBorders, markdownTableBorder{MarkdownTableBorder: border, id: id})
		drag := &input.tableDrag
		active := !drag.border.id.IsZero() && drag.border.SourceStart == border.SourceStart &&
			drag.border.Index == border.Index && drag.border.Column == border.Column
		if d.Canvas.Hovered() == id || active {
			if border.Column {
				bounds = bounds.Centered(2, bounds.Height)
			} else {
				bounds = bounds.Centered(bounds.Width, 2)
			}
			d.Canvas.Rounded(bounds, 1, d.Theme.Ring)
		} else if selected != nil && border.SourceStart == selected.Start &&
			(border.Column && border.Index == cell.Column || !border.Column && border.Index == cell.Row) {
			grip := bounds.Centered(12, 3)
			if border.Column {
				grip = bounds.Centered(3, 12)
			}
			d.Canvas.Rounded(grip, 1, d.Theme.MutedForeground)
		}
		d.Canvas.HitWithOptions(id, hit, uiText(label), gfx.HitOptions{
			Role: gfx.RoleSeparator, Cursor: cursor, SkipFocus: true, Value: strconv.Itoa(int(math.Round(float64(border.Size)))),
		})
	})
}

func (input *markdownPreviewInput) tableBorderPointer(event gfx.PointerEvent) gfx.EventResult {
	drag := &input.tableDrag
	if !drag.border.id.IsZero() {
		switch event.Kind {
		case gfx.PointerMove:
			if event.Captured {
				input.resizeMarkdownTable(event)
				return gfx.EventResult{Handled: true, Repaint: true, PreferLatestFrame: true}
			}
		case gfx.PointerUp:
			if event.Button == gfx.PointerButtonPrimary {
				if drag.changed && input.live.tab.source.text.CommittedString() == drag.source {
					input.live.applyMarkdownTableLayout(drag.border.SourceStart, drag.layout)
				}
				input.cancelTableDrag()
				return gfx.EventResult{Handled: true, Repaint: true}
			}
		case gfx.PointerExit:
			if !event.Captured {
				input.cancelTableDrag()
				return gfx.EventResult{Handled: true, Repaint: true}
			}
		}
		return gfx.EventResult{Handled: true}
	}
	if event.Kind != gfx.PointerDown || event.Button != gfx.PointerButtonPrimary || !input.live.available() {
		return gfx.EventResult{}
	}
	editor := input.live.tab.source.text
	if editor.CompositionActive() || input.source != editor.CommittedString() {
		return gfx.EventResult{}
	}
	for _, border := range input.tableBorders {
		if border.id != event.Target {
			continue
		}
		doc := markdownContentDocument(input.live.document(), border.SourceStart)
		block := markdownBlockAtStart(doc, border.SourceStart)
		if block == nil || block.Kind != markdown.Table {
			return gfx.EventResult{}
		}
		*drag = markdownTableDrag{border: border, source: input.source, anchor: event.Y,
			value: int(math.Round(float64(border.Size))), layout: copyMarkdownTableLayout(block)}
		if border.Column {
			drag.anchor = event.X
			drag.initial = make([]int, border.Columns)
			for index := range drag.initial {
				bounds, _ := input.preview.View.TableCellBounds(components.MarkdownTableCell{SourceStart: border.SourceStart, Column: index})
				drag.initial[index] = int(math.Round(float64(bounds.Width)))
			}
		}
		input.live.dragging, input.live.follow = false, false
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return gfx.EventResult{}
}

func (input *markdownPreviewInput) resizeMarkdownTable(event gfx.PointerEvent) {
	drag := &input.tableDrag
	border := drag.border
	initial := int(math.Round(float64(border.Size)))
	value := clampMarkdownTableSize(initial, event.Y-drag.anchor, 28, 1000)
	if border.Column {
		available := int(math.Round(float64(border.AvailableWidth)))
		spare := available
		for _, width := range drag.initial {
			spare -= width
		}
		limit := initial + max(0, spare)
		if border.Index+1 < len(drag.initial) {
			limit += max(0, drag.initial[border.Index+1]-32)
		}
		value = clampMarkdownTableSize(initial, event.X-drag.anchor, min(32, initial), min(4096, limit))
		if value == drag.value {
			return
		}
		drag.layout.Fit = false
		drag.layout.Widths = append(drag.layout.Widths[:0], drag.initial...)
		drag.layout.Widths[border.Index] = value
		if border.Index+1 < len(drag.initial) && (value-initial > max(0, spare) || spare <= 1) {
			drag.layout.Widths[border.Index+1] -= value - initial - max(0, spare)
		}
	} else {
		if value == drag.value {
			return
		}
		if drag.layout.Heights == nil {
			drag.layout.Heights = make(map[int]int)
		}
		drag.layout.Heights[border.Index] = value
	}
	drag.value, drag.changed = value, value != initial
	input.preview.Relayout()
}

func clampMarkdownTableSize(initial int, delta float32, low, high int) int {
	return max(min(initial, low), min(max(initial, high), initial+int(math.Round(float64(delta)))))
}

func (input *markdownPreviewInput) cancelTableDrag() {
	input.tableDrag = markdownTableDrag{}
	input.preview.Relayout()
}

func copyMarkdownTableLayout(block *markdown.Block) markdown.TableLayout {
	if block.TableLayout == nil {
		return markdown.TableLayout{}
	}
	layout := *block.TableLayout
	layout.Widths, layout.Heights = slices.Clone(layout.Widths), maps.Clone(layout.Heights)
	return layout
}

func markdownTableTrailer(source string, block *markdown.Block, layout markdown.TableLayout) string {
	if marker := layout.Comment(); marker != "" {
		prefix := markdown.QuotePrefixUpTo(source[block.Start:block.TableContentEnd()], block.Quote)
		return "\n" + source[block.Start:block.Start+prefix] + marker
	}
	return ""
}

func (live *markdownLiveInput) applyMarkdownTableLayout(start int, layout markdown.TableLayout) {
	if !live.available() || live.tab.source.text.CompositionActive() {
		return
	}
	editor := live.tab.source.text
	source := editor.CommittedString()
	block := markdownBlockAtStart(markdownContentDocument(live.document(), start), start)
	if block == nil || block.Kind != markdown.Table {
		return
	}
	from, end := block.TableContentEnd(), block.End
	value := markdownTableTrailer(source, block, layout)
	if value == source[from:end] {
		return
	}
	target := text.Range{Start: editor.RuneIndex(from), End: editor.RuneIndex(end)}
	inserted := utf8.RuneCountInString(value)
	selection := editor.Selection()
	whole := selection.Start == editor.RuneIndex(block.Start) && selection.End == target.End
	position := func(at int) int {
		switch {
		case whole && at == target.End:
			return target.Start + inserted
		case at <= target.Start:
			return at
		case at >= target.End:
			return at + inserted - (target.End - target.Start)
		default:
			return target.Start + inserted
		}
	}
	if selection.Start != selection.End && editor.Caret() == selection.Start {
		selection.Start, selection.End = selection.End, selection.Start
	}
	after := text.Range{Start: position(selection.Start), End: position(selection.End)}
	if err := editor.ReplaceRangesWith([]text.Replacement{{Range: target, Text: value}}, text.ReplaceRangesOptions{AfterSelection: &after}); err != nil {
		live.app.fail(err)
		return
	}
	live.changed()
	live.tab.markdownInput.focus = true
	live.follow = false
}
