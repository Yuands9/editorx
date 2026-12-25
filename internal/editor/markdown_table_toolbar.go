package editor

import (
	"fmt"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/ui"
)

const markdownTableToolbarWide = 460

func (input *markdownPreviewInput) tableToolbarBounds(viewport gfx.Rect, cell components.MarkdownTableCell) gfx.Rect {
	table, ok := input.preview.View.TableBounds(cell.SourceStart)
	if !ok || table.Bottom() <= viewport.Y || table.Y >= viewport.Bottom() ||
		table.Right() <= viewport.X || table.X >= viewport.Right() {
		return gfx.Rect{}
	}
	const margin, gap = 2, 8
	width, height := min(500, viewport.Width-2*margin), float32(36)
	if width < markdownTableToolbarWide {
		width = min(width, 200)
		across := max(1, int((width-12+3)/31))
		rows := (6 + across - 1) / across
		height += float32(31 * (rows - 1))
	}
	if width < 40 || height+2*margin > viewport.Height {
		return gfx.Rect{}
	}
	first, last := viewport.Y+margin, viewport.Bottom()-margin-height
	y := table.Y - gap - height
	if y < first {
		y = table.Bottom() + gap
		if y > last {
			y = first
			if active, ok := input.preview.View.TableCellBounds(cell); ok && active.Bottom() > viewport.Y && active.Y < viewport.Bottom() {
				// A tall table can cover both edges. Keep the actions near the active row.
				y = active.Y - gap - height
				if y < first {
					y = min(active.Bottom()+gap, last)
				}
			}
		}
	}
	x := table.X + (table.Width-width)/2
	x = max(viewport.X+margin, min(x, viewport.Right()-margin-width))
	return roundedMarkdownBounds(gfx.Rect{X: x, Y: y, Width: width, Height: height})
}

func (input *markdownPreviewInput) placeTableToolbar(d *ui.DrawContext, table *markdown.Block, cell components.MarkdownTableCell) {
	var bounds gfx.Rect
	if table != nil {
		bounds = input.tableToolbarBounds(d.Rect, cell)
	}
	if bounds.Width == 0 || input.tableToolbarAt != cell.SourceStart {
		input.tableStyleOpen, input.tableMenuOpen = false, false
	}
	if bounds != input.tableToolbar || input.tableToolbarAt != cell.SourceStart {
		input.tableToolbar = bounds
		input.tableToolbarAt = cell.SourceStart
		d.Canvas.RequestFrame()
	}
}

func (m *editorApp) markdownTableTools(c ui.C, tab *editorTab, table *markdown.Block, cell components.MarkdownTableCell, whole bool) {
	input := &tab.markdownInput
	if table == nil || input.preview == nil {
		return
	}
	bounds := input.tableToolbarBounds(input.bounds, cell)
	if bounds.Width == 0 {
		return
	}
	busy := tab.source.text.CompositionActive()
	compact := bounds.Width < markdownTableToolbarWide
	ui.Overlay(c.KeyInt(table.Start), ui.OverlaySpec{Band: ui.LayerPaneChrome, Bounds: bounds}).Children(func() {
		bar := ui.Flow(c).Fill().PadX(6).PadY(4).Gap(3).LineGap(3).Items(ui.Center)
		m.workbenchFrame(bar, 8).Background(m.theme.Card).
			Draw(func(d *ui.DrawContext) { d.Canvas.Block(d.Rect) }).Children(func() {
			if !compact {
				position := uiText("已选中整张表格")
				if !whole {
					position = fmt.Sprintf(uiText("第 %d 行 · 第 %d 列"), cell.Row+1, cell.Column+1)
				}
				ui.Text(c.Part("position"), position).Muted().FontSize(12).Height(28).PadX(4).MaxWidth(115).Ellipsis()
			}
			for _, item := range []struct {
				label  string
				icon   gfx.Icon
				action markdownTableAction
			}{{"下方加行", markdownAddTableRowIcon, markdownTableRowBelow}, {"右侧加列", markdownAddTableColumnIcon, markdownTableColumnRight}} {
				full := item.action == markdownTableColumnRight && table.Columns >= markdown.MaxTableColumns
				button := ui.Button(c.Key(item.label), uiText(item.label)).Icon(item.icon).IconOnly().Ghost().Size(28, 28).
					Tooltip(uiText(item.label)).Disabled(busy || full)
				input.toolbarActions = append(input.toolbarActions, button.N().ID)
				if button.Clicked() {
					c.After(func() { m.editMarkdownTableStructure(tab, cell, item.action, 1) })
				}
			}
			markdownTableLayoutControls(c.Part("layout"), input, table, busy, compact)
			shortcut := keymap.Chord{Modifiers: keymap.Primary, Key: gfx.KeyEnter}
			after := ui.Button(c.Part("after-table"), uiText("表后继续")).Icon(historyDownIcon).Ghost().Height(28).FontSize(12).Disabled(busy).
				Tooltip(uiText("表后继续") + " · " + shortcut.Label())
			if compact {
				after.IconOnly().Size(28, 28)
			}
			input.toolbarActions = append(input.toolbarActions, after.N().ID)
			if after.Clicked() {
				c.After(func() { input.live.continueAfterTable(table.Start) })
			}
			more := markdownFormatButton(c.Part("more"), "表格操作", "···", gfx.Icon{}, input.tableMenuOpen, busy).
				Size(28, 28).Tooltip(uiText("表格操作"))
			input.toolbarActions = append(input.toolbarActions, more.N().ID)
			if more.Clicked() {
				input.tableMenuOpen = !input.tableMenuOpen
				input.tableStyleOpen = false
			}
			ui.Menu(c, more, &input.tableMenuOpen, func(menu *ui.MenuItems) {
				if whole {
					markdownSelectedTableMenu(c, menu, &input.live, table.Start)
				} else {
					m.markdownTableMenu(c, menu, tab, cell)
				}
			})
		})
	})
}
