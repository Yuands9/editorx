package editor

import (
	"fmt"
	"github.com/vivaui/viva/keymap"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

const (
	searchResultFontSize    = 12
	searchResultLabelPixels = 2048
)

type searchResultColors struct {
	query, queryText, file, fileText, guide, number, mark, markText gfx.Color
}

func (m *editorApp) resultColors() searchResultColors {
	theme := m.theme
	query := theme.Card.Mix(theme.Ring, .16)
	file := theme.Card.Mix(theme.Success, .14)
	if m.light {
		return searchResultColors{
			query: query, queryText: theme.Foreground, file: file, fileText: theme.Foreground, guide: theme.Border,
			number: gfx.RGB(141, 72, 30), mark: gfx.RGB(255, 234, 160), markText: gfx.RGB(139, 45, 19),
		}
	}
	return searchResultColors{
		query: query, queryText: theme.Foreground, file: file, fileText: theme.Foreground, guide: theme.Border,
		number: gfx.RGB(228, 163, 114), mark: gfx.RGB(86, 62, 25), markText: gfx.RGB(255, 219, 139),
	}
}

func searchResultCount(count int) string {
	if count < 1000 {
		return strconv.Itoa(count)
	}
	return fmt.Sprintf("%d,%03d", count/1000, count%1000)
}

func (r *searchResultRun) summary() string {
	mode := "普通"
	switch r.options.mode {
	case searchEscapes:
		mode = "转义字符"
	case searchRegexp:
		mode = "正则"
	}
	pattern := strings.ReplaceAll(strings.ReplaceAll(r.query, "\r\n", "\n"), "\n", "↵")
	summary := fmt.Sprintf(uiText("搜索 “%s”  ·  %d 个文件匹配 %s 次  ·  共搜索 %d 个文件  ·  %s"),
		pattern, r.files, searchResultCount(r.total), len(r.groups), mode)
	if r.truncated {
		summary = fmt.Sprintf(uiText("搜索 “%s”  ·  %d 个文件有匹配  ·  已显示 %s 处，部分文件有更多结果  ·  %s"), pattern, r.files, searchResultCount(r.total), mode)
	}
	return summary
}

func (m *editorApp) searchResultsView(c ui.C) {
	r := &m.results
	r.refreshVisible(m, c.Canvas())
	colors := m.resultColors()
	face := gfx.MonoFamily(m.editorPrefs.FontFamily)
	panel := ui.Column(c.Part("search-results")).FillWidth().MinHeight(0).Clip().Background(m.theme.Background)
	if r.panelCollapsed {
		panel.Height(29).Shrink(0)
	} else {
		panel.Grow(1)
	}
	panel.Draw(func(d *ui.DrawContext) {
		r.panelBounds = d.Rect
		if r.panelCollapsed {
			return
		}
		if width, _ := d.Canvas.MonoCellSize(searchResultFontSize, face); width > 0 && width != r.cellWidth {
			r.cellWidth = width
			d.Canvas.RequestFrame()
		}
	}).Children(func() {
		ui.Row(c.Part("toolbar")).FillWidth().Height(29).PadX(10).Gap(6).Items(ui.Center).Background(m.theme.CardElevated).Children(func() {
			if m.ide == nil {
				label, icon := uiText("收起搜索结果"), chevronDownIcon
				if r.panelCollapsed {
					label, icon = uiText("展开搜索结果"), chevronRightIcon
				}
				if ui.Button(c.Part("collapse"), label).Icon(icon).IconOnly().Ghost().Size(24, 24).Tooltip(label).Clicked() {
					c.After(func() {
						r.panelCollapsed = !r.panelCollapsed
						r.clearJump()
						r.list.Select(-1)
						r.selection = searchResultSelection{}
						if r.panelCollapsed {
							m.focusActiveSource()
							r.refreshAt, r.refreshBy = 0, 0
						} else {
							r.refresh(m)
						}
					})
				}
			}
			ui.Text(c, uiText("搜索结果")).Bold().FontSize(12)
			count := searchResultCount(r.total) + uiText(" 处匹配")
			if r.truncated {
				count = searchResultCount(r.total) + "+" + uiText(" 处匹配")
			}
			if len(r.history) != 0 {
				runs := len(r.history)
				if r.query != "" {
					runs++
				}
				count = fmt.Sprintf(uiText("%d 次搜索"), runs)
			}
			if r.panelCollapsed && !r.fixed && r.query != "" {
				count += " · " + uiText("已暂停刷新")
			} else if r.refreshAt != 0 {
				count += " · " + uiText("等待刷新")
			}
			ui.Text(c, count).FontSize(11).Muted().Grow(1).MinWidth(0).Ellipsis()
			if ui.Button(c, uiText("复制搜索结果")).Icon(copyIcon).IconOnly().Ghost().Size(24, 24).Tooltip(uiText("复制搜索结果")).Clicked() {
				c.After(m.copySearchResults)
			}
			if ui.Button(c, uiText("清空搜索结果")).Ghost().Height(24).FontSize(11).Clicked() {
				c.After(m.clearSearchResults)
			}
			if ui.Button(c, uiText("关闭搜索结果")).Icon(closeIcon).IconOnly().Ghost().Size(24, 24).Tooltip(uiText("关闭结果面板")).Clicked() {
				r.clearJump()
				r.list.Select(-1)
				if m.ide != nil {
					c.After(m.hideIDETools)
				} else {
					r.open = false
					m.focusActiveSource()
				}
			}
		})
		if r.panelCollapsed {
			return
		}
		if r.total == 0 && len(r.history) == 0 {
			ui.Row(c).FillWidth().Height(22).PadX(10).Items(ui.Center).Background(colors.query).Children(func() {
				ui.Text(c, r.summary()).Color(colors.queryText).Bold().FontSize(12).Grow(1).MinWidth(0).Ellipsis()
			})
			ui.Text(c, uiText("没有找到匹配内容")).FontSize(12).Muted().Pad(10)
			return
		}
		cell := r.cellWidth
		if cell == 0 {
			cell = 8
		}
		numberWidth := float32(r.lineDigits+4) * cell
		contentWidth := 40 + numberWidth + float32(r.previewCells)*cell
		clicked := -1
		ignoreRepeatedHeadingClick := false
		list := ui.List(c, &r.list, len(r.rows), func(item ui.ListRow) {
			row := r.rows[item.Index]
			item.Element.Height(20).MinWidth(contentWidth).Items(ui.Center).Clip().DrawOver(func(d *ui.DrawContext) {
				r.drawSelection(d, item.Index, face, cell, numberWidth, m.theme.Selection.WithAlpha(0.65))
			})
			if row.line < 0 {
				if item.Element.Clicked() {
					if item.Element.DoubleClicked() {
						ignoreRepeatedHeadingClick = true
					} else {
						clicked = item.Index
					}
				}
				label, collapsed, indent := r.heading(row)
				background, foreground := colors.file, colors.fileText
				if row.group < 0 {
					background, foreground = colors.query, colors.queryText
				}
				searchResultHeading(item, label, collapsed, indent, background, foreground)
			} else {
				line := r.run(row.run).groups[row.group].lines[row.line]
				if item.Selected() {
					item.Element.Background(m.theme.Selection)
				} else if item.Element.State().Hovered {
					item.Element.Background(m.theme.Card)
				}
				item.Element.Draw(func(d *ui.DrawContext) {
					d.Canvas.Fill(gfx.Rect{X: d.Rect.X + 15, Y: d.Rect.Y, Width: 1, Height: d.Rect.Height}, colors.guide)
					d.Canvas.Fill(gfx.Rect{X: d.Rect.X + 30, Y: d.Rect.Y, Width: 1, Height: d.Rect.Height}, colors.guide)
					bounds := d.Rect
					bounds.X += 37
					bounds.Width = numberWidth - 7
					style := gfx.TextStyle{Size: searchResultFontSize, Mono: true, MonoFace: face, Color: colors.number}
					d.Canvas.LabelAligned("行 "+strconv.Itoa(line.number), bounds, style, gfx.AlignRight)
					bounds.X += numberWidth + 3
					bounds.Width = max(0, d.Rect.Right()-bounds.X)
					searchResultExcerpt(d, line, bounds, style, colors)
				})
			}
		}).FillWidth().Grow(1).MinHeight(0).Sideways().AlwaysScrollbars().ScrollbarSize(7).
			ScrollbarLabels("纵向滚动搜索结果", "横向滚动搜索结果").Label(uiText("搜索结果列表"))
		preserveIDEToolScroll(list, &r.scroll, &r.scrollX)
		if r.resetHorizontal {
			list.ScrollState().ScrollToX(0)
			r.resetHorizontal = false
		}
		scroll := list.ScrollState()
		list.DrawOver(func(d *ui.DrawContext) { r.selectWithPointer(d, scroll, face, cell, numberWidth) })
		if list.Shortcut(keymap.Primary, "a") {
			r.selection = searchResultSelection{all: true}
		}
		if list.Shortcut(keymap.Primary, "c") {
			if r.selection.all {
				c.After(m.copySearchResults)
			} else if value := r.selectedText(); value != "" {
				c.After(func() { m.setSearchResultsClipboard(value) })
			}
		}
		index, submitted := r.list.Submitted()
		if clicked >= 0 {
			index, submitted = clicked, true
		}
		if submitted && !ignoreRepeatedHeadingClick {
			c.After(func() { m.chooseSearchResult(index) })
		}
	})
}

func searchResultHeading(item ui.ListRow, label string, collapsed bool, indent float32, background, foreground gfx.Color) {
	icon := chevronDownIcon
	if collapsed {
		icon = chevronRightIcon
	}
	item.Element.Height(22).Background(background).PadX(6).Gap(5)
	if item.Focused() {
		item.Element.Border(1, foreground)
	}
	if indent > 6 {
		ui.Slot(item.C).Width(indent - 6)
	}
	ui.Icon(item.C, icon).Width(12).Height(12).Color(foreground)
	maxWidth := searchResultLabelPixels / item.C.Canvas().PixelScale()
	ui.Text(item.C, label).Color(foreground).Bold().FontSize(searchResultFontSize).MaxWidth(maxWidth).MinWidth(0).Ellipsis()
}

func searchResultExcerpt(d *ui.DrawContext, line searchResultLine, bounds gfx.Rect, style gfx.TextStyle, colors searchResultColors) {
	canvas := d.Canvas
	viewport := d.Frame.Bounds()
	left, right := viewport.X, viewport.Right()
	for _, clip := range canvas.Clips() {
		left = max(left, clip.Bounds.X)
		right = min(right, clip.Bounds.Right())
	}
	if left >= right {
		return
	}
	draw := func(value string, color gfx.Color, marked bool) {
		if value == "" || bounds.X >= right {
			return
		}
		value = strings.ReplaceAll(value, "\t", "    ")
		style.Color = color
		rect := bounds
		rect.Width = canvas.TextWidthStyle(value, style)
		bounds.X += rect.Width
		if rect.Right() <= left {
			return
		}
		if marked {
			start, end := max(rect.X, left), min(rect.Right(), right)
			canvas.Fill(gfx.Rect{X: start, Y: rect.Y + 2, Width: end - start, Height: rect.Height - 4}, colors.mark)
		}
		drawSearchResultLabel(canvas, value, rect, style, left, right)
	}
	if line.clippedLeft {
		draw("…", d.Theme.Muted, false)
	}
	at := 0
	for _, mark := range line.marks {
		from := max(at, mark.Start)
		draw(line.excerpt[at:from], d.Theme.Foreground, false)
		if mark.End > from {
			draw(line.excerpt[from:mark.End], colors.markText, true)
		} else {
			draw("│", colors.markText, true)
		}
		at = max(from, mark.End)
	}
	draw(line.excerpt[at:], d.Theme.Foreground, false)
	if line.clippedRight {
		draw("…", d.Theme.Muted, false)
	}
	if count := line.end - line.first; count > len(line.marks) {
		draw("  · 本行 "+searchResultCount(count)+" 处", d.Theme.Muted, false)
	}
}

// The Windows renderer allocates a texture for the full width of a fixed-pitch
// label before applying its clip. Keep each visible label bounded in device pixels.
func drawSearchResultLabel(canvas *gfx.Canvas, value string, bounds gfx.Rect, style gfx.TextStyle, left, right float32) {
	maxWidth := searchResultLabelPixels / canvas.PixelScale()
	if bounds.Width <= maxWidth {
		canvas.Label(value, bounds, style)
		return
	}
	cell, _ := canvas.MonoCellSize(style.Size, style.MonoFace)
	maxCells := max(2, int(maxWidth/cell))
	for value != "" && bounds.X < right {
		end, cells := searchResultLabelPart(value, maxCells)
		bounds.Width = float32(cells) * cell
		if bounds.Right() > left {
			canvas.Label(value[:end], bounds, style)
		}
		bounds.X += bounds.Width
		value = value[end:]
	}
}

func searchResultLabelPart(value string, maxCells int) (end, cells int) {
	for end < len(value) {
		next := text.NextGraphemeBoundary(value, end)
		clusterCells := 0
		for _, ch := range value[end:next] {
			clusterCells += text.CellWidth(ch)
		}
		if cells+clusterCells > maxCells {
			if end > 0 {
				break
			}
			// A cluster can itself be wider than a texture tile. In that case
			// split it at a UTF-8 character boundary to guarantee progress.
			for at, ch := range value[:next] {
				width := text.CellWidth(ch)
				if cells+width > maxCells {
					return at, cells
				}
				cells += width
			}
		}
		end, cells = next, cells+clusterCells
	}
	return end, cells
}
