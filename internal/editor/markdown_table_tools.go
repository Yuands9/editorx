package editor

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/markdown"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

const markdownTableGridSize = 8

type markdownTablePicker struct {
	open, focus          bool
	after, rows, columns int
}

func (m *editorApp) markdownTablePickerButton(c ui.C, input *markdownPreviewInput, width float32, disabled bool) {
	picker := &input.tablePicker
	anchor := ui.Button(c, uiText("插入表格")).Icon(tableViewIcon).Height(28).Width(width).Disabled(disabled).
		Tooltip(uiText("插入表格"))
	if width == 28 {
		anchor.IconOnly()
	}
	if picker.open {
		anchor.Secondary()
	} else {
		anchor.Outline()
	}
	input.toolbarActions = append(input.toolbarActions, anchor.N().ID)
	if disabled {
		picker.open = false
		return
	}
	if anchor.Clicked() {
		if picker.open {
			picker.open, input.focus = false, true
		} else {
			input.live.insertTable()
		}
	}
	if ui.PopoverWith(c, anchor, ui.PopoverSpec{Align: ui.Start, Width: 250, Padding: 10, Instant: true}, &picker.open, func() {
		m.markdownTableGrid(c.Part("grid"), input)
	}) {
		input.focus = true
	}
}

func (m *editorApp) markdownTableGrid(c ui.C, input *markdownPreviewInput) {
	picker := &input.tablePicker
	var cells [markdownTableGridSize * markdownTableGridSize]gfx.ID
	sizeAt := func(hovered, focused gfx.ID) (rows, columns int) {
		for _, target := range [...]gfx.ID{hovered, focused} {
			if target.IsZero() {
				continue
			}
			for index, id := range cells {
				if id == target {
					return index/markdownTableGridSize + 1, index%markdownTableGridSize + 1
				}
			}
		}
		return picker.rows, picker.columns
	}
	choose := func(rows, columns int) {
		c.After(func() {
			picker.open = false
			input.live.insertSizedTable(picker.after, rows, columns)
			input.focus = true
		})
	}
	ui.Column(c).FillWidth().Gap(6).Children(func() {
		ui.Text(c.Part("title"), uiText("插入表格")).Bold().FontSize(13)
		ui.Column(c.Part("cells")).Gap(3).Children(func() {
			for row := 1; row <= markdownTableGridSize; row++ {
				ui.Row(c.KeyInt(row)).Gap(3).Children(func() {
					for column := 1; column <= markdownTableGridSize; column++ {
						index := (row-1)*markdownTableGridSize + column - 1
						label := fmt.Sprintf(uiText("%d 行 × %d 列"), row, column)
						button := ui.Button(c.Part("size").KeyInt(index), label).Icon(blankMenuIcon).IconOnly().Ghost().Size(24, 24).
							DrawOver(func(d *ui.DrawContext) {
								rows, columns := sizeAt(d.Canvas.Hovered(), d.Canvas.Focused())
								border, fill := d.Theme.Border, gfx.Color{}
								if row <= rows && column <= columns {
									border, fill = d.Theme.Ring, d.Theme.Selection
								}
								d.Canvas.RoundedBorder(d.Rect.Inset(gfx.All(1)), 3, 1, border, fill)
							})
						cells[index] = button.N().ID
						if picker.focus && row == picker.rows && column == picker.columns {
							button.AutoFocus()
							picker.focus = false
						}
						if button.Clicked() {
							choose(row, column)
						}
					}
				})
			}
		})
		ui.Slot(c.Part("size-label")).FillWidth().Height(22).DrawOver(func(d *ui.DrawContext) {
			rows, columns := sizeAt(d.Canvas.Hovered(), d.Canvas.Focused())
			d.Canvas.Label(fmt.Sprintf(uiText("%d 行 × %d 列（含表头）"), rows, columns), d.Rect,
				gfx.TextStyle{Size: 12, Color: d.Theme.MutedForeground})
		})
	})
}

func (live *markdownLiveInput) insertSizedTable(after, rows, columns int) {
	headers, divider := make([]string, columns), make([]string, columns)
	for column := range headers {
		headers[column] = fmt.Sprintf(uiText("列 %d"), column+1)
		divider[column] = "---"
	}
	if columns == 2 {
		headers[0], headers[1] = uiText("名称"), uiText("状态")
	}
	header := markdownTableLine(headers)
	body := "|" + strings.Repeat("   |", columns)
	value := header + "\n" + markdownTableLine(divider) + strings.Repeat("\n"+body, rows-1)
	live.insertBlockBelow(after, value, 2, 2+len(headers[0]))
}

func (input *markdownPreviewInput) currentMarkdownTableSelection() (*markdown.Block, components.MarkdownTableCell, bool) {
	tab := input.live.tab
	if tab == nil || !input.live.enabled || input.live.batch || tab.markdown.Source != tab.source.text.CommittedString() {
		return nil, components.MarkdownTableCell{}, false
	}
	editor := tab.source.text
	at := editor.ByteOffset(editor.Caret())
	doc := markdownContentDocument(tab.markdown.ParsedDocument(), at)
	block := markdownLiveBlock(doc, at)
	if block == nil || block.Kind != markdown.Table {
		return nil, components.MarkdownTableCell{}, false
	}
	selection := editor.Selection()
	start, end := editor.ByteOffset(min(selection.Start, selection.End)), editor.ByteOffset(max(selection.Start, selection.End))
	if start == block.Start && end == block.End {
		return block, components.MarkdownTableCell{SourceStart: start, Row: len(doc.Cells(block))/block.Columns - 1, Column: block.Columns - 1}, true
	}
	cell, index, ok := markdownLiveCell(doc, block, at)
	if !ok || start < cell.RawStart || end > cell.RawEnd {
		return nil, components.MarkdownTableCell{}, false
	}
	return block, components.MarkdownTableCell{SourceStart: block.Start, Row: index / block.Columns, Column: index % block.Columns}, false
}

func (live *markdownLiveInput) selectMarkdownTable(start int) {
	if !live.available() || live.tab.source.text.CompositionActive() {
		return
	}
	input := &live.tab.markdownInput
	editor := live.tab.source.text
	if input.source != editor.CommittedString() {
		return
	}
	block, _ := live.blockAt(start)
	if block == nil || block.Kind != markdown.Table {
		return
	}
	editor.SetSelection(text.Range{Start: editor.RuneIndex(block.End), End: editor.RuneIndex(block.Start)})
	live.changed()
	live.follow, live.revealAtCaret = false, false
	input.focus = true
}

func (input *markdownPreviewInput) drawMarkdownTableSelection(d *ui.DrawContext, cell components.MarkdownTableCell, whole bool) {
	if !input.selectionFocused(d.Canvas.Focused()) && !input.formattingMenuOpen() {
		return
	}
	var bounds gfx.Rect
	var ok bool
	if whole {
		bounds, ok = input.preview.View.TableBounds(cell.SourceStart)
	} else {
		bounds, ok = input.preview.View.TableCellBounds(cell)
	}
	if !ok {
		return
	}
	d.Canvas.Clip(d.Rect)
	d.Canvas.RoundedBorder(bounds.Inset(gfx.All(1)), 3, 2, d.Theme.Ring, gfx.Color{})
	d.Canvas.Unclip()
}

func markdownSelectedTableMenu(c ui.C, menu *ui.MenuItems, live *markdownLiveInput, start int) {
	menu.WidthRange(148, 198)
	if menu.Item(uiText("复制块")).Icon(copyIcon).Clicked() {
		c.After(func() { live.copyBlockAt(start) })
	}
	if menu.Item(uiText("剪切块")).Clicked() {
		c.After(func() { live.removeBlockAt(start, true) })
	}
	if menu.Item(uiText("删除表格")).Destructive().Clicked() {
		c.After(func() { live.removeBlockAt(start, false) })
	}
	menu.Sub(uiText("在下方添加"), func(next *ui.MenuItems) {
		markdownInsertMenu(c, next, live, start)
	}).Icon(plusIcon)
}

func (live *markdownLiveInput) continueAfterTable(start int) {
	if !live.available() || live.tab.source.text.CompositionActive() {
		return
	}
	editor := live.tab.source.text
	source := editor.CommittedString()
	doc := live.document()
	table := markdownBlockAtStart(markdownContentDocument(doc, start), start)
	if table == nil || table.Kind != markdown.Table {
		return
	}
	end := table.End
	scope := markdownBlockEditScope(doc, start, len(source))
	before, after := markdownBlockPadding(source, end, scope)
	if suffix := source[end:scope.end]; strings.TrimSpace(suffix) == "" && strings.HasPrefix(suffix, before) {
		at := end + len(before)
		editor.BreakUndoGroup()
		editor.MoveTo(editor.RuneIndex(at), false)
		live.changed()
	} else {
		// Keep the writing position separated from both the table and following blocks.
		live.replace(end, end, before+after, end+len(before))
	}
	live.tab.markdownInput.focus = true
}
