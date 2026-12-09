package editor

import (
	"sort"
	"time"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
)

type markdownBlockDrag struct {
	source                    string
	start                     int
	origin, point             gfx.Point
	armed, started, cancelled bool
	lastScroll                time.Time
}

type markdownBlockDrop struct {
	at     int
	scope  markdownBlockScope
	line   gfx.Rect
	column gfx.Rect
}

func markdownBlockDraggable(block *markdown.Block) bool {
	return block.Kind != markdown.Columns && (block.Kind != markdown.Code || block.FenceClose >= 0)
}

func (input *markdownPreviewInput) markdownBlockDragPointer(event gfx.PointerEvent) gfx.EventResult {
	controls := &input.blockControls
	drag := &controls.drag
	point := gfx.Point{X: event.X, Y: event.Y}
	switch event.Kind {
	case gfx.PointerDown:
		if event.Button == gfx.PointerButtonPrimary && !event.Target.IsZero() && event.Target == controls.handleID &&
			!controls.open && !controls.groupOpen &&
			!input.live.tab.source.text.CompositionActive() {
			*drag = markdownBlockDrag{source: input.source, start: controls.start, origin: point, point: point, armed: true}
		}
	case gfx.PointerMove:
		if drag.armed && event.Captured {
			dx, dy := point.X-drag.origin.X, point.Y-drag.origin.Y
			if drag.started || dx*dx+dy*dy >= 25 {
				drag.started, drag.point = true, point
				input.live.follow = false
				return gfx.EventResult{Handled: true, Repaint: true, PreferLatestFrame: true}
			}
		}
	case gfx.PointerUp:
		snapshot := *drag
		*drag = markdownBlockDrag{}
		if snapshot.started {
			controls.point, controls.hovering = point, true
			if !snapshot.cancelled && input.source == snapshot.source {
				if drop, ok := input.markdownDropAt(point); ok {
					input.live.moveMarkdownBlock(snapshot.start, drop.at, drop.scope, snapshot.source)
				}
			}
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	case gfx.PointerExit:
		started := drag.started
		*drag = markdownBlockDrag{}
		if started {
			controls.hovering = false
			return gfx.EventResult{Handled: true, Repaint: true}
		}
	}
	return gfx.EventResult{}
}

func (input *markdownPreviewInput) markdownDropAt(point gfx.Point) (markdownBlockDrop, bool) {
	bounds, preview := input.bounds, input.preview
	if preview == nil || point.X < bounds.X || point.X >= bounds.Right()-10 || point.Y < bounds.Y || point.Y >= bounds.Bottom() {
		return markdownBlockDrop{}, false
	}
	x, y := point.X-bounds.X, point.Y-bounds.Y+input.paintedOffset
	view, doc := &preview.View, preview.ParsedDocument()
	for _, group := range view.ColumnGroups() {
		if y < group.Bounds.Y {
			break
		}
		if y >= group.Bounds.Bottom() {
			continue
		}
		block := markdownBlockAtStart(doc, group.Start)
		if block == nil {
			return markdownBlockDrop{}, false
		}
		for side, part := range group.Contents {
			if x >= part.Bounds.X && x < part.Bounds.Right() {
				at, lineY := markdownInsertionPoint(view.ColumnAnchors(part), &block.ColumnGroup.Contents[side].Document, y, part.Start, part.Bounds.Y+8)
				return markdownBlockDrop{
					at:     at,
					scope:  markdownBlockScope{start: part.Start, end: part.End, side: side},
					line:   gfx.Rect{X: bounds.X + part.Bounds.X + 5, Y: bounds.Y + lineY - input.paintedOffset, Width: max(1, part.Bounds.Width-10), Height: 2},
					column: part.Bounds.Offset(bounds.X, bounds.Y-input.paintedOffset),
				}, true
			}
		}
		// Wait for the pointer to leave the divider before choosing a side.
		return markdownBlockDrop{}, false
	}
	at, lineY := markdownInsertionPoint(view.Anchors(), doc, y, len(input.source), y)
	return markdownBlockDrop{
		at: at, scope: markdownBlockScope{end: len(input.source), side: -1},
		line: gfx.Rect{X: bounds.X, Y: bounds.Y + lineY - input.paintedOffset, Width: max(1, bounds.Width-10), Height: 2},
	}, true
}

func markdownInsertionPoint(anchors []components.MarkdownAnchor, doc *markdown.Document, y float32, fallback int, fallbackY float32) (int, float32) {
	next := sort.Search(len(anchors), func(i int) bool {
		return (anchors[i].Top+anchors[i].Bottom)/2 >= y
	})
	if next < len(anchors) {
		anchor := anchors[next]
		if markdownBlockAtStart(doc, anchor.Start) != nil {
			return anchor.Start, anchor.Top
		}
	}
	for i := next - 1; i >= 0; i-- {
		anchor := anchors[i]
		if markdownBlockAtStart(doc, anchor.Start) != nil {
			return anchor.End, anchor.Bottom
		}
	}
	return fallback, fallbackY
}

func (input *markdownPreviewInput) drawMarkdownBlockDrop(d *ui.DrawContext) {
	drag := &input.blockControls.drag
	if !drag.started || drag.cancelled || input.source != drag.source {
		return
	}
	if drop, ok := input.markdownDropAt(drag.point); ok {
		d.Canvas.Clip(d.Rect)
		if drop.column.Width > 0 {
			tint := d.Theme.Primary
			tint.Alpha *= .10
			d.Canvas.Rounded(drop.column, 5, tint)
		}
		drop.line.Y = min(max(drop.line.Y, d.Rect.Y), d.Rect.Bottom()-2)
		d.Canvas.Rounded(drop.line, 1, d.Theme.Primary)
		d.Canvas.Unclip()
	}
	bounds := input.bounds
	const edge = 32
	if drag.point.X < bounds.X || drag.point.X >= bounds.Right() || drag.point.Y < bounds.Y || drag.point.Y >= bounds.Bottom() {
		return
	}
	amount := max(0, drag.point.Y-(bounds.Bottom()-edge)) - max(0, bounds.Y+edge-drag.point.Y)
	if amount == 0 {
		return
	}
	limit := max(0, input.preview.Height()-bounds.Height)
	next := min(max(input.preview.Offset+amount*.55, 0), limit)
	if next == input.preview.Offset {
		return
	}
	const interval = 25 * time.Millisecond
	if time.Since(drag.lastScroll) >= interval {
		drag.lastScroll = time.Now()
		input.preview.Offset = next
	}
	d.Canvas.RequestFrameIn(interval)
}
