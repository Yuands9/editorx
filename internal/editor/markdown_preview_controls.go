package editor

import (
	"math"
	"slices"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func roundedMarkdownBounds(bounds gfx.Rect) gfx.Rect {
	left, top := float32(math.Round(float64(bounds.X))), float32(math.Round(float64(bounds.Y)))
	right, bottom := float32(math.Round(float64(bounds.Right()))), float32(math.Round(float64(bounds.Bottom())))
	return gfx.Rect{X: left, Y: top, Width: right - left, Height: bottom - top}
}

func (input *markdownPreviewInput) selectionFocused(id gfx.ID) bool {
	return !id.IsZero() && (id == input.id || slices.Contains(input.selectionActions[:], id) || slices.Contains(input.toolbarActions, id))
}

func (input *markdownPreviewInput) placeSelectionToolbar(d *ui.DrawContext, inTable bool) {
	bounds := gfx.Rect{}
	live := &input.live
	editor := live.tab.source.text
	selection := editor.Selection()
	if live.enabled && !inTable && !live.dragging && !input.menu && !input.formattingMenuOpen() && !input.blockControls.open && !input.blockControls.groupOpen && !input.blockControls.drag.started &&
		selection.Start != selection.End && !editor.CompositionActive() &&
		input.selectionFocused(d.Canvas.Focused()) && input.source == editor.String() {
		start, end := min(selection.Start, selection.End), max(selection.Start, selection.End)
		first, firstFound := input.preview.View.CaretAtSource(editor.ByteOffset(start))
		last, lastFound := input.preview.View.CaretAtSource(editor.ByteOffset(end))
		const width, height, gap = 130, 34, 6
		if d.Rect.Width >= width {
			x, y := first.X, first.Y-height-gap
			if !firstFound || y < d.Rect.Y || first.Bottom() > d.Rect.Bottom() {
				if lastFound && last.Y >= d.Rect.Y && last.Bottom() <= d.Rect.Bottom() {
					if !firstFound || first.Y < d.Rect.Y {
						x = last.X
					}
					y = last.Bottom() + gap
				} else {
					y = d.Rect.Bottom()
				}
			}
			if y >= d.Rect.Y && y+height <= d.Rect.Bottom() {
				bounds = roundedMarkdownBounds(gfx.Rect{X: min(max(d.Rect.X, x), d.Rect.Right()-width),
					Y: y, Width: width, Height: height})
			}
		}
	}
	if bounds != input.selectionToolbar {
		input.selectionToolbar = bounds
		d.Canvas.RequestFrame()
	}
}

func (m *editorApp) markdownSelectionToolbar(c ui.C, input *markdownPreviewInput) {
	selection := input.live.tab.source.text.Selection()
	if input.selectionToolbar.Width == 0 || selection.Start == selection.End || input.live.tab.source.text.CompositionActive() {
		clear(input.selectionActions[:])
		return
	}
	live := &input.live
	ui.Overlay(c.Part("selection-toolbar"), ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: input.selectionToolbar}).Children(func() {
		m.workbenchFrame(ui.Row(c).Fill().Items(ui.Center).PadX(4).Gap(2), 8).Background(m.theme.Card).
			Draw(func(d *ui.DrawContext) { d.Canvas.Block(d.Rect) }).Children(func() {
			for i, action := range []struct {
				label, symbol, marker string
				icon                  gfx.Icon
			}{
				{label: "加粗", symbol: "B", marker: "**"},
				{label: "斜体", symbol: "𝑰", marker: "*"},
				{label: "插入链接", icon: linkIcon},
				{label: "行内代码", marker: "\x60", icon: codeIcon},
			} {
				active := action.marker != "" && live.inlineFormattingActive(action.marker, action.marker)
				disabled := action.marker == "**" && live.headingAtCaret()
				button := markdownFormatButton(c.Key(action.label), action.label, action.symbol, action.icon, active && !disabled, disabled)
				input.selectionActions[i] = button.N().ID
				if button.Clicked() {
					if action.marker == "" {
						c.After(live.openLinkForm)
					} else {
						c.After(func() { live.formatInline(action.marker) })
					}
				}
			}
		})
	})
}

func (input *markdownPreviewInput) drawScrollbar(d *ui.DrawContext) {
	preview := input.preview
	// Custom Markdown actions own the parts following links, code and tasks.
	input.scrollPart = preview.TaskPart(len(preview.View.Tasks()))
	area := components.BeginScrollArea(d.Canvas, *d.Theme, d.Rect, gfx.Size{Height: preview.Height()}).
		Offset(0, preview.Offset).ScrollbarSize(10).VerticalScrollbar(input.scrollPart, uiText("Markdown 滚动条"), "")
	if input.blocked {
		area = area.Disabled()
	}
	input.scrollGeometry = area.EndContent()
}

func (input *markdownPreviewInput) scrollbarPointer(event gfx.PointerEvent) gfx.EventResult {
	if !input.scrollDragging && event.Target != input.scrollPart {
		return gfx.EventResult{}
	}
	geometry := input.scrollGeometry
	thumb := geometry.VerticalThumb
	if geometry.MaxOffsetY <= 0 {
		input.scrollDragging = false
		return gfx.EventResult{}
	}
	switch {
	case event.Kind == gfx.PointerDown && event.Button == gfx.PointerButtonPrimary:
		input.scrollDragging = true
		input.scrollGrab = thumb.Height / 2
		if thumb.Y <= event.Y && event.Y <= thumb.Bottom() {
			input.scrollGrab = event.Y - thumb.Y
		}
	case event.Kind == gfx.PointerUp || event.Kind == gfx.PointerExit:
		input.scrollDragging = false
		return gfx.EventResult{Handled: true, Repaint: true}
	case event.Kind == gfx.PointerMove && input.scrollDragging && event.Captured:
	default:
		return gfx.EventResult{}
	}
	input.live.follow = false
	input.preview.Offset = geometry.VerticalOffsetForThumb(event.Y - input.scrollGrab)
	return gfx.EventResult{Handled: true, Repaint: true, PreferLatestFrame: true}
}
