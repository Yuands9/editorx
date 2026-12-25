package editor

import (
	"sort"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
)

const (
	markdownBlockGripSize = 22
	markdownBlockGripGap  = 2
)

type markdownBlockVisual struct {
	start     int
	handle    gfx.Rect
	highlight gfx.Rect
}

type markdownBlockControls struct {
	markdownBlockVisual
	group     markdownBlockVisual
	point     gfx.Point
	hovering  bool
	open      bool
	groupOpen bool
	source    string
	handleID  gfx.ID
	drag      markdownBlockDrag
}

func (m *editorApp) withMarkdownBlockPointer(config app.Config) app.Config {
	previous, previousKey := config.OnPointer, config.OnKey
	config.OnPointer = func(event gfx.PointerEvent) gfx.EventResult {
		var result gfx.EventResult
		if previous != nil {
			result = previous(event)
		}
		tab := m.active
		if tab == nil || result.Handled || tab.format() != "Markdown" || tab.markdownMode == "编辑" || tab.showingDocumentTranslation() {
			return result
		}
		input := &tab.markdownInput
		controls := &input.blockControls
		if !input.live.available() {
			controls.drag = markdownBlockDrag{}
			return result
		}
		if drag := input.markdownBlockDragPointer(event); drag.Handled {
			return drag
		}
		if (event.Kind == gfx.PointerMove || event.Kind == gfx.PointerExit) && !controls.open && !controls.groupOpen {
			controls.point = gfx.Point{X: event.X, Y: event.Y}
			controls.hovering = event.Kind != gfx.PointerExit
			block, group := input.markdownBlockBounds()
			if block != controls.markdownBlockVisual || group != controls.group {
				result.Repaint = true
				result.PreferLatestFrame = true
			}
		}
		return result
	}
	config.OnKey = func(event gfx.KeyEvent) gfx.EventResult {
		if tab := m.active; tab != nil && event.Key == gfx.KeyEscape && !event.Release {
			drag := &tab.markdownInput.blockControls.drag
			if drag.started {
				drag.cancelled = true
				return gfx.EventResult{Handled: true, Repaint: true}
			}
		}
		if previousKey != nil {
			return previousKey(event)
		}
		return gfx.EventResult{}
	}
	return config
}

func (input *markdownPreviewInput) markdownBlockBounds() (blockVisual, groupVisual markdownBlockVisual) {
	controls := &input.blockControls
	preview := input.preview
	if preview == nil || !input.live.enabled || input.live.dragging || input.live.tab.source.text.CompositionActive() ||
		input.scrollDragging || !input.columnDrag.id.IsZero() || !input.tableDrag.border.id.IsZero() || controls.drag.started {
		return
	}
	bounds, point := input.bounds, controls.point
	gripX := bounds.X - markdownBlockGripSize - markdownBlockGripGap
	grip := controls.handle
	overGrip := controls.hovering && point.X >= grip.X && point.X < grip.Right() && point.Y >= grip.Y && point.Y < grip.Bottom()
	fixedBlock := controls.open || controls.drag.armed || overGrip
	fixed := fixedBlock || controls.groupOpen
	if !fixed && (!controls.hovering || point.X < gripX || point.X >= bounds.Right()-10 ||
		point.Y < bounds.Y || point.Y >= bounds.Bottom()) {
		return
	}
	if (controls.open || controls.groupOpen) && controls.source != preview.Source {
		return
	}

	x, y := point.X-bounds.X, point.Y-bounds.Y+input.paintedOffset
	doc := preview.ParsedDocument()
	for _, group := range preview.View.ColumnGroups() {
		if controls.groupOpen && controls.group.start != group.Start ||
			!fixed && (y < group.Bounds.Y || y >= group.Bounds.Bottom()) {
			continue
		}
		if fixedBlock && (controls.start < group.Contents[0].Start || controls.start > group.Contents[1].End) {
			continue
		}
		groupVisual = input.makeMarkdownBlockVisual(group.Start, group.Bounds, gripX)
		if controls.groupOpen {
			return
		}
		for _, column := range group.Contents {
			if !fixed && (x < column.Bounds.X || x >= column.Bounds.Right()) ||
				fixed && (controls.start < column.Start || controls.start > column.End) {
				continue
			}
			anchors := preview.View.ColumnAnchors(column)
			if anchor, ok := markdownHoverAnchor(anchors, fixed, controls.start, y); ok &&
				markdownBlockAtStart(markdownContentDocument(doc, anchor.Start), anchor.Start) != nil {
				rect := gfx.Rect{X: column.Bounds.X + 2, Y: anchor.Top, Width: max(0, column.Bounds.Width-4), Height: anchor.Bottom - anchor.Top}
				blockVisual = input.makeMarkdownContentVisual(anchor.Start, rect, bounds.X+column.Bounds.X+2, fixed)
			}
			return
		}
		return
	}

	anchors := preview.View.Anchors()
	anchor, ok := markdownHoverAnchor(anchors, fixed, controls.start, y)
	if !ok || markdownBlockAtStart(doc, anchor.Start) == nil {
		return
	}
	rect := gfx.Rect{Y: anchor.Top, Width: max(0, bounds.Width-9), Height: anchor.Bottom - anchor.Top}
	return input.makeMarkdownContentVisual(anchor.Start, rect, gripX, fixed), groupVisual
}

func markdownHoverAnchor(anchors []components.MarkdownAnchor, fixed bool, start int, y float32) (components.MarkdownAnchor, bool) {
	if fixed {
		i := sort.Search(len(anchors), func(i int) bool { return anchors[i].Start >= start })
		if i < len(anchors) && anchors[i].Start == start {
			return anchors[i], true
		}
	} else {
		i := sort.Search(len(anchors), func(i int) bool { return anchors[i].Bottom > y })
		if i < len(anchors) && anchors[i].Top <= y {
			return anchors[i], true
		}
	}
	return components.MarkdownAnchor{}, false
}

func (input *markdownPreviewInput) makeMarkdownContentVisual(start int, rect gfx.Rect, gripX float32, fixed bool) markdownBlockVisual {
	if table, ok := input.preview.View.TableBounds(start); ok {
		gripX = max(gripX, table.X-markdownBlockGripSize-markdownBlockGripGap)
		point := input.blockControls.point
		if !fixed && (point.X < gripX || point.X >= table.Right() || point.Y < table.Y || point.Y >= table.Bottom()) {
			return markdownBlockVisual{}
		}
		rect = table.Offset(-input.bounds.X, input.paintedOffset-input.bounds.Y)
	}
	return input.makeMarkdownBlockVisual(start, rect, gripX)
}

func (input *markdownPreviewInput) makeMarkdownBlockVisual(start int, rect gfx.Rect, handleX float32) markdownBlockVisual {
	bounds := input.bounds
	top := max(bounds.Y, bounds.Y+rect.Y-input.paintedOffset)
	bottom := min(bounds.Bottom(), bounds.Y+rect.Bottom()-input.paintedOffset)
	if bottom <= top {
		return markdownBlockVisual{}
	}
	handleY := top
	if firstLine, ok := input.preview.View.CaretAtSource(start); ok && firstLine.Y >= top && firstLine.Y < bottom {
		handleY = firstLine.Y + (firstLine.Height-markdownBlockGripSize)/2
	}
	handleY = max(bounds.Y, min(handleY, bottom-markdownBlockGripSize/2, bounds.Bottom()-markdownBlockGripSize))
	return markdownBlockVisual{
		start:     start,
		handle:    roundedMarkdownBounds(gfx.Rect{X: handleX, Y: handleY, Width: markdownBlockGripSize, Height: markdownBlockGripSize}),
		highlight: gfx.Rect{X: bounds.X + rect.X, Y: top, Width: rect.Width, Height: bottom - top},
	}
}

func (input *markdownPreviewInput) drawMarkdownBlockControls(d *ui.DrawContext) {
	controls := &input.blockControls
	block, group := input.markdownBlockBounds()
	if block.handle.Width == 0 {
		controls.open = false
	}
	if group.handle.Width == 0 {
		controls.groupOpen = false
	}
	if block.handle != controls.handle || block.start != controls.start || group.handle != controls.group.handle || group.start != controls.group.start {
		d.Canvas.RequestFrame()
	}
	controls.markdownBlockVisual, controls.group = block, group
	tint := d.Theme.Primary
	tint.Alpha *= .12
	if controls.open {
		d.Canvas.Rounded(block.highlight, 4, tint)
	}
	if controls.groupOpen {
		d.Canvas.Rounded(group.highlight, 4, tint)
	}
	input.drawMarkdownBlockDrop(d)
}

func (m *editorApp) markdownBlockHandle(c ui.C, input *markdownPreviewInput) {
	controls := &input.blockControls
	controls.handleID = gfx.ID{}
	if input.live.tab.source.text.CompositionActive() || controls.drag.started {
		return
	}
	if controls.group.handle.Width > 0 && !controls.open {
		m.markdownBlockMenu(c, input, controls.group, &controls.groupOpen, true)
	}
	if controls.handle.Width > 0 && !controls.groupOpen {
		_, table := input.preview.View.TableBounds(controls.start)
		if input.selectionToolbar.Width == 0 || table {
			m.markdownBlockMenu(c, input, controls.markdownBlockVisual, &controls.open, false)
		}
	}
}

func (m *editorApp) markdownBlockMenu(c ui.C, input *markdownPreviewInput, visual markdownBlockVisual, open *bool, group bool) {
	controls := &input.blockControls
	doc := input.preview.ParsedDocument()
	start := visual.start
	block := markdownBlockAtStart(markdownContentDocument(doc, start), start)
	if block == nil {
		return
	}
	style := markdownStyleAt(block)
	selectTable := block.Kind == markdown.Table
	convert := block.Kind != markdown.Columns && block.Kind != markdown.Table && block.Kind != markdown.Rule && (block.Kind != markdown.Code || block.FenceClose >= 0)
	insideColumn := markdownBlockEditScope(doc, start, len(input.source)).side >= 0
	indent, outdent := input.live.canIndentBlock(block)
	id, label, icon := "markdown-block-controls", "块操作", markdownBlockGripIcon
	if group {
		id, label, icon = "markdown-columns-controls", "分栏操作", markdownColumnsGripIcon
	} else if selectTable {
		label = "选中整张表格"
	}
	ui.Overlay(c.Part(id), ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: visual.handle}).Children(func() {
		ui.Row(c).Fill().Children(func() {
			anchor := markdownFormatButton(c.Part("handle"), label, "", icon, *open, false).
				Width(visual.handle.Width).Height(visual.handle.Height).MinWidth(0).PadX(0)
			if !group && markdownBlockDraggable(block) {
				controls.handleID = anchor.N().ID
				if !selectTable {
					anchor.Tooltip(uiText("单击打开块操作，拖动可移动块"))
				}
			}
			if selectTable {
				anchor.Tooltip(uiText("单击选中整张表格，拖动可移动表格"))
				if anchor.Clicked() {
					c.After(func() { input.live.selectMarkdownTable(start) })
				}
				return
			}
			if anchor.Clicked() {
				*open = !*open
				controls.source = input.source
			}
			ui.Menu(c, anchor, open, func(menu *ui.MenuItems) {
				menu.WidthRange(148, 198)
				if group {
					if menu.Item(uiText("取消分栏")).Clicked() {
						c.After(func() { input.live.unwrapMarkdownColumns(start) })
					}
				} else {
					menu.Sub(uiText("转换为"), func(next *ui.MenuItems) {
						next.WidthRange(182, 245)
						format := func(value int) {
							input.live.convertBlockAt(start, markdownBlockStyles[markdownToggledStyle(style, value)])
						}
						markdownHeadingRows(c, next, style, !convert, format)
						next.Separator()
						markdownOtherBlockRows(c, next, style, !convert, insideColumn, format)
					}).Icon(refreshIcon).Disabled(!convert)
				}
				menu.Separator()
				if menu.Item(uiText("复制块")).Icon(copyIcon).Clicked() {
					c.After(func() { input.live.copyBlockAt(start) })
				}
				if menu.Item(uiText("剪切块")).Clicked() {
					c.After(func() { input.live.removeBlockAt(start, true) })
				}
				if menu.Item(uiText("删除块")).Destructive().Clicked() {
					c.After(func() { input.live.removeBlockAt(start, false) })
				}
				menu.Separator()
				if !group {
					menu.Sub(uiText("缩进"), func(next *ui.MenuItems) {
						markdownIndentMenu(c, next, &input.live, start, indent, outdent)
					}).Disabled(!indent && !outdent)
				}
				menu.Sub(uiText("在下方添加"), func(next *ui.MenuItems) {
					markdownInsertMenu(c, next, &input.live, start)
				}).Icon(plusIcon).Disabled(block.Kind == markdown.Code && block.FenceClose < 0)
			})
		})
	})
}
