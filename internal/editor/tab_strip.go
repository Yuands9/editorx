package editor

import (
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	tabStripItemTop       = float32(4)
	tabStripItemSize      = float32(34)
	tabStripRadius        = tabStripItemSize / 2
	tabStripHeight        = tabStripItemTop + tabStripItemSize + 6
	tabStripTitleSize     = float32(13)
	tabStripInset         = float32(3)
	tabStripPaddingLeft   = float32(10)
	tabStripPaddingRight  = float32(5)
	tabStripGap           = float32(5)
	tabStripIconSize      = float32(16)
	tabStripButtonSize    = float32(24)
	tabStripDirtySize     = float32(8)
	tabStripCountSize     = float32(11)
	tabStripMaxTabWidth   = float32(260)
	tabStripMaxGroupWidth = float32(230)
	tabActionSize         = float32(30)
	tabNewMargin          = float32(5)
	tabFormatActionWidth  = float32(24)
	tabIDEActionWidth     = float32(52)
)

func (m *editorApp) tabStrip(c ui.C, scroll ui.Box, blocked bool) float32 {
	state := scroll.ScrollState()
	wrap := m.editorPrefs.WrapFileTabs
	dragged := tabDragSource{first: -1}
	drop := tabDropPosition{index: -1}
	dropSlot := -1
	var dragWidth float32
	var dropAt gfx.Point
	drawDropLine := false
	dragging := m.tabDrag.Dragging() && !blocked
	if dragging {
		dragged = m.tabDragSource(m.tabDrag.Source())
		drop = m.tabDropDestination(dragged, m.tabDrag.Target())
		if tabDropChangesOrder(dragged, drop, m.tabs) {
			dropSlot = 2 * drop.index
			if drop.group != nil && drop.index < len(m.tabs) && m.tabs[drop.index].group == drop.group &&
				(drop.index == 0 || m.tabs[drop.index-1].group != drop.group) {
				dropSlot++
			}
		}
		if dragged.group != nil {
			dragWidth = dragged.group.bounds.Width
			if m.groupGhost != dragged.group {
				m.groupGhost, m.tabGhost = dragged.group, nil
				m.tabGrabX = max(8, m.tabDrag.GetStart().X-dragged.group.bounds.X)
			}
		} else if dragged.first >= 0 {
			tab := m.tabs[dragged.first]
			dragWidth = tab.tabBounds.Width
			if m.tabGhost != tab {
				m.tabGhost, m.groupGhost = tab, nil
				m.tabGrabX = min(dragWidth-8, max(8, m.tabDrag.GetStart().X-tab.tabBounds.X))
			}
		}
	} else {
		m.tabGhost, m.groupGhost = nil, nil
		m.tabScrollAt = 0
	}

	accept, commit := m.acceptTabDrop, m.dropTab
	slideWidth := dragWidth
	if wrap {
		slideWidth = 0
	}
	var activeSlot ui.Box
	var activeLeft, activeRight, usedWidth float32
	scroll.Children(func() {
		var strip ui.Box
		if wrap {
			strip = ui.Flow(c).FillWidth()
		} else {
			strip = ui.Row(c).FillWidth().Height(tabStripHeight)
		}
		strip.Children(func() {
			var left float32
			addTab := func(index int) {
				tab := m.tabs[index]
				modified := tab.modified() && !m.quietTextAutoSave(tab)
				width := tabCardWidth(c.Canvas(), tab.tabTitle(), modified)
				slot := ui.Stack(c.KeyInt(tab.id)).Width(width).Height(tabStripHeight).Shrink(0)
				if wrap {
					slot.MaxWidthPercent(100)
				}
				if tab == m.active {
					activeSlot = slot
					activeLeft, activeRight = left, left+width
				}
				left += width
				if index < dragged.first || index >= dragged.end || dragged.first < 0 {
					slot.Children(func() {
						dx := tabSlide(c, tab.tabHit, dragged, dropSlot, 2*index+1, slideWidth)
						m.drawTabCard(c, tab, index, width, dx, modified, blocked)
					})
					if wrap && tab.group != nil {
						slot.Draw(func(d *ui.DrawContext) {
							drawTabGroupLine(d, tab.group, d.Rect.X+2, d.Rect.Width-4, dropSlot >= 0 && drop.group == tab.group)
						})
					}
				}
				slot.DrawOver(func(d *ui.DrawContext) {
					tab.tabBounds = d.Rect
					if wrap && dropSlot >= 0 && m.tabDrag.Target() == tab.tabHit {
						dropAt, drawDropLine = gfx.Point{X: d.Rect.X + 2, Y: d.Rect.Y}, true
						if drop.index > index {
							dropAt.X = d.Rect.X + d.Rect.Width - 2
						}
					} else if !wrap && dropSlot >= 0 && drop.group == nil && drop.index == index && tab.group == nil {
						dropAt, drawDropLine = gfx.Point{X: d.Rect.X + 2, Y: d.Rect.Y}, true
					}
					if !blocked {
						m.registerTabDrop(d, tab.tabHit, d.Rect, scroll.Rect(), accept, commit)
					}
				})
			}
			for index := 0; index < len(m.tabs); {
				group := m.tabs[index].group
				if group == nil {
					if m.fileTabInScope(m.tabs[index]) {
						addTab(index)
					}
					index++
					continue
				}
				end := index + 1
				for end < len(m.tabs) && m.tabs[end].group == group {
					end++
				}
				first, members := index, end-index
				if m.onlyProjectFileTabs() {
					members = 0
					for _, tab := range m.tabs[first:end] {
						if m.fileTabInScope(tab) {
							members++
						}
					}
					if members == 0 {
						index = end
						continue
					}
				}
				width := tabGroupHeaderWidth(c.Canvas(), group, members)
				groupLeft := left
				var groupWidth, headerOffset float32
				joining := dropSlot >= 0 && drop.group == group
				var widthChange float32
				if dropSlot >= 0 && dragged.group == nil && !group.Collapsed {
					original := m.tabs[dragged.first].group
					if original == group && !joining {
						widthChange = -dragWidth
					} else if original != group && joining {
						widthChange = dragWidth
					}
				}
				slot := ui.Stack(c.KeyInt(-group.ID)).Width(width).Height(tabStripHeight).Shrink(0)
				if wrap {
					slot.MaxWidthPercent(100)
				}
				slot.Children(func() {
					group.beforeDrop = ui.ID(c.Part("insert-before"))
					group.afterDrop = ui.ID(c.Part("insert-after"))
					if group != dragged.group {
						headerOffset = tabSlide(c, group.hit, dragged, dropSlot, 2*index, slideWidth)
						m.drawTabGroupHeader(c, group, members, headerOffset, joining, blocked)
					}
				})
				if group != dragged.group {
					slot.Draw(func(d *ui.DrawContext) {
						lineWidth := groupWidth + widthChange
						if wrap {
							lineWidth = d.Rect.Width
						}
						drawTabGroupLine(d, group, d.Rect.X+headerOffset+8, lineWidth-16, joining)
					})
				}
				slot.DrawOver(func(d *ui.DrawContext) {
					group.bounds = d.Rect
					if !wrap {
						group.bounds.Width = groupWidth
					}
					if dropSlot >= 0 && drop.group == nil && drop.index == first {
						dropAt, drawDropLine = gfx.Point{X: d.Rect.X + 2, Y: d.Rect.Y}, true
					}
					if !blocked {
						m.registerGroupDrop(d, group, d.Rect, scroll.Rect(), accept, commit)
					}
				})
				left += width
				if !group.Collapsed {
					for member := index; member < end; member++ {
						if m.fileTabInScope(m.tabs[member]) {
							addTab(member)
						}
					}
				}
				groupWidth = left - groupLeft
				index = end
			}
			usedWidth = left
			blank := ui.Slot(c).Grow(1).MinWidth(0).Height(tabStripHeight)
			if m.tabDrag.Dragging() {
				blank.MinWidth(44)
			}
			m.tabEndHit = ui.ID(c)
			blank.HitWith(m.tabEndHit, uiText("双击新建"), gfx.HitOptions{Role: gfx.RoleButton, Disabled: blocked})
			blank.DrawOver(func(d *ui.DrawContext) {
				if dropSlot >= 0 && drop.group == nil && drop.index == len(m.tabs) && (!wrap || m.tabDrag.Target() == m.tabEndHit) {
					dropAt, drawDropLine = gfx.Point{X: d.Rect.X + 2, Y: d.Rect.Y}, true
				}
				if !blocked {
					m.registerTabDrop(d, m.tabEndHit, d.Rect, scroll.Rect(), accept, commit)
				}
			})
			if !blocked && blank.DoubleClicked() {
				c.After(m.newDocument)
			}
		})
	})
	reveal, previousWidth, previousHeight := m.tabReveal, state.ViewportWidth, state.Viewport
	m.tabReveal = false
	if !wrap && reveal && !dragging && activeRight > activeLeft {
		state.ScrollToX(tabRevealOffset(activeLeft, activeRight, state.OffsetX, previousWidth))
	}
	scroll.DrawOver(func(d *ui.DrawContext) {
		if dragging {
			m.paintTabGhost(d, dragWidth, dragged.end-dragged.first)
			if drawDropLine && dropAt.X >= d.Rect.X && dropAt.X < d.Rect.X+d.Rect.Width {
				marker := gfx.Rect{X: dropAt.X - 1.5, Y: dropAt.Y + 6, Width: 3, Height: tabStripItemSize + 1}
				d.Canvas.Rounded(marker, 1.5, m.theme.Ring)
			}
			m.scrollTabDrag(d, state)
			return
		}
		width := state.ViewportWidth
		if activeRight <= activeLeft || width <= 0 || !reveal && width == previousWidth && state.Viewport == previousHeight {
			return
		}
		if wrap {
			top := activeSlot.Rect().Y - d.Rect.Y + state.Offset
			offset := min(state.Max(), max(0, tabRevealOffset(top, top+tabStripHeight, state.Offset, state.Viewport)))
			if offset != state.Offset {
				state.ScrollTo(offset)
				d.Canvas.RequestFrame()
			}
			return
		}
		if offset := tabRevealOffset(activeLeft, activeRight, state.OffsetX, width); offset != state.OffsetX {
			state.ScrollToX(offset)
			d.Canvas.RequestFrame()
		}
	})
	return usedWidth
}

func tabRevealOffset(left, right, offset, width float32) float32 {
	if left < offset || right-left > width {
		return left
	}
	if right > offset+width {
		return right - width
	}
	return offset
}

func tabSlide(c ui.C, id gfx.ID, source tabDragSource, to, slot int, width float32) float32 {
	var dx float32
	if to >= 0 {
		first, end := source.firstSlot(), 2*source.end
		switch {
		case to < first && slot >= to && slot < first:
			dx = width
		case to > end && slot >= end && slot < to:
			dx = -width
		}
	}
	motion := gfx.Motion{}
	if source.first >= 0 {
		motion = gfx.Motion{Duration: 120 * time.Millisecond, Easing: gfx.EaseOut}
	}
	if canvas := c.Canvas(); canvas != nil {
		return canvas.Animate(id, 0, dx, motion)
	}
	return dx
}

func tabCardWidth(canvas *gfx.Canvas, title string, modified bool) float32 {
	if canvas == nil {
		return tabStripMaxTabWidth
	}
	const controlsWidth = 2*tabStripInset + tabStripPaddingLeft + tabStripPaddingRight +
		tabStripIconSize + 2*tabStripButtonSize + 3*tabStripGap
	width := controlsWidth + canvas.TextWidth(title, tabStripTitleSize) + 2
	if modified {
		width += tabStripGap + canvas.TextWidth("●", tabStripDirtySize)
	}
	return min(tabStripMaxTabWidth, float32(math.Ceil(float64(width))))
}

func (m *editorApp) drawTabCard(c ui.C, tab *editorTab, index int, width, dx float32, modified, blocked bool) {
	active := tab == m.active
	diskChanged := tab.diskChange != nil && tab.diskChange.changed
	card := ui.Column(c).Absolute().Left(tabStripInset + dx).Right(tabStripInset - dx).Top(tabStripItemTop).Height(tabStripItemSize)
	if active || tab.group == nil {
		background := m.theme.Background
		if active {
			background = m.theme.CardElevated
			if m.workbenchAccent != "" {
				background = m.theme.Selection
			}
		}
		if m.nativeGlassActive() {
			if active {
				background = background.Mix(m.theme.Foreground, .08).WithAlpha(.86)
			} else {
				background = gfx.Color{}
			}
		}
		if m.workbenchStyle == flushWorkbench || m.workbenchStyle == gridWorkbench && active {
			if active {
				card.DrawOver(func(d *ui.DrawContext) {
					bounds := d.Rect
					d.Canvas.Fill(gfx.Rect{X: bounds.X + 4, Y: bounds.Y + bounds.Height - 2,
						Width: max(0, bounds.Width-8), Height: 2}, d.Fade(m.theme.Ring))
				})
			}
		} else {
			card.Radius(m.workbenchTabRadius()).Background(background)
		}
		if m.workbenchStyle == gridWorkbench || m.workbenchStyle == classicWorkbench {
			card.Border(1, m.theme.Border)
		}
	}
	buttonRecipe := m.pinButtonRecipe
	if tab.group != nil {
		buttonRecipe = groupedTabButtonRecipe
	}
	card.Children(func() {
		title := tab.tabTitle()
		label := title
		if modified {
			label = "● " + label
		}
		target := ui.Row(c).FillWidth().Grow(1).PadLeft(tabStripPaddingLeft).PadRight(tabStripPaddingRight).
			Gap(tabStripGap).Items(ui.Center).Radius(m.workbenchTabRadius()).Hover(ui.Look{}.Background(m.theme.Hover))
		target.HitWith(ui.ID(c), label, gfx.HitOptions{Role: gfx.RoleButton, Selected: active, Disabled: blocked})
		if tab.group != nil {
			target.DrawOver(func(d *ui.DrawContext) {
				drawGroupUnderlineHighlight(d, tab.group.accent())
			})
		}
		tab.tabHit = target.N().ID
		if !blocked {
			target.DragSource(&m.tabDrag)
		}
		if !m.tabDrag.Dragging() {
			hint := tab.doc.path
			if width == tabStripMaxTabWidth && (hint == "" || tab.displayName != "") {
				hint = title
				if tab.doc.path != "" {
					hint += "\n" + tab.doc.path
				}
			}
			if diskChanged {
				hint = uiText("磁盘文件已变化") + "\n" + hint
			}
			target.Tooltip(hint)
		}

		target.Children(func() {
			icon, color := m.fileAppearance(tab.title())
			if diskChanged {
				color, _ = m.diskWarningColors()
				icon = diskWarningIcon
			}
			ui.Icon(c, icon).Size(tabStripIconSize, tabStripIconSize).Shrink(0).Color(color)
			name := ui.Text(c, title).FontSize(tabStripTitleSize).Grow(1).MinWidth(0).Ellipsis()
			if tab.projectPreview {
				ui.Text(c, uiText("预览")).FontSize(10).Muted().Shrink(0)
			}
			if !active {
				name.Muted()
			}
			if modified {
				ui.Text(c, "●").FontSize(tabStripDirtySize).Shrink(0).Color(m.theme.Ring)
			}
			pinLabel := "固定 " + title
			if tab.pinned {
				pinLabel = "取消固定 " + title
			}
			pin := ui.Button(c, pinLabel).Icon(pinStateIcon(tab.pinned)).IconOnly().Ghost().
				Size(tabStripButtonSize, tabStripButtonSize).Shrink(0).ButtonRecipe(buttonRecipe).Tooltip(pinLabel).Disabled(blocked)
			if tab.pinned {
				pin.Secondary()
			}
			if pin.Clicked() {
				c.After(func() { m.togglePin(tab) })
			}
			closeHint := m.shortcutHint(uiText("关闭"), shortcutCloseTab)
			closeButton := ui.Button(c, uiText("关闭 ")+title).Icon(closeIcon).IconOnly().Ghost().
				Size(tabStripButtonSize, tabStripButtonSize).Shrink(0).ButtonRecipe(buttonRecipe).
				Tooltip(closeHint).Disabled(blocked)
			showClose, hoveringControl := tabStripCloseVisible(c.Canvas(), tab.tabHit, pin.N().ID, closeButton.N().ID, blocked || m.tabDrag.Dragging())
			if hoveringControl {
				target.Background(m.theme.Hover)
			}
			if !showClose {
				closeButton.Opacity(0)
			}
			if showClose && closeButton.Clicked() {
				c.After(func() { m.closeTab(tab) })
			}
		})
		if !blocked {
			if target.DoubleClicked() {
				c.After(func() {
					if tab.projectPreview {
						tab.projectPreview = false
					} else {
						m.rename.begin(tab, nil)
					}
				})
			} else if target.Clicked() {
				c.After(func() { m.activate(tab) })
			}
			m.tabContextMenu(c, target, index, tab)
		}
	})
}

func tabGroupHeaderWidth(canvas *gfx.Canvas, group *tabGroup, members int) float32 {
	if canvas == nil {
		return tabStripMaxGroupWidth
	}
	const controlsWidth = 2*tabStripInset + tabStripPaddingLeft + tabStripPaddingRight +
		tabStripIconSize + 2*tabStripButtonSize + 3*tabStripGap
	width := controlsWidth + canvas.TextWidth(group.Name, tabStripTitleSize) + 2
	if group.Collapsed {
		width += tabStripGap + canvas.TextWidth(strconv.Itoa(members), tabStripCountSize)
	}
	return min(tabStripMaxGroupWidth, float32(math.Ceil(float64(width))))
}

func (m *editorApp) drawTabGroupHeader(c ui.C, group *tabGroup, members int, dx float32, joining, blocked bool) {
	header := ui.Row(c).Absolute().Left(tabStripInset + dx).Right(tabStripInset - dx).Top(tabStripItemTop).Height(tabStripItemSize).
		PadLeft(tabStripPaddingLeft).PadRight(tabStripPaddingRight).Gap(tabStripGap).Items(ui.Center)
	if joining {
		tint := group.accent()
		tint.Alpha = .22
		header.Radius(m.workbenchTabRadius()).Background(tint.Over(m.theme.Background)).
			Border(1, group.accent())
	}
	description := fmt.Sprintf(uiText("%d 个标签"), members)
	header.HitWith(ui.ID(c), group.label(), gfx.HitOptions{
		Role: gfx.RoleButton, Expandable: true, Expanded: !group.Collapsed, Disabled: blocked, Description: description,
	}).Tooltip(group.Name + " · " + description + uiText(" · 双击重命名"))
	if !joining {
		header.DrawOver(func(d *ui.DrawContext) {
			drawGroupUnderlineHighlight(d, group.accent())
		})
	}
	group.hit = header.N().ID
	if !blocked {
		header.DragSource(&m.tabDrag)
	}
	header.Children(func() {
		icon := folderOpenIcon
		if group.Collapsed {
			icon = folderIcon
		}
		ui.Icon(c, icon).Size(tabStripIconSize, tabStripIconSize).Shrink(0).Color(group.accent())
		ui.Text(c, group.Name).FontSize(tabStripTitleSize).Grow(1).MinWidth(0).Ellipsis()
		if group.Collapsed {
			ui.Text(c, strconv.Itoa(members)).FontSize(tabStripCountSize).Muted().Shrink(0)
		}
		label := group.pinLabel() + " " + group.Name
		pin := ui.Button(c, label).Icon(pinStateIcon(group.Pinned)).IconOnly().Ghost().
			Size(tabStripButtonSize, tabStripButtonSize).Shrink(0).ButtonRecipe(groupedTabButtonRecipe).Tooltip(label).Disabled(blocked)
		if group.Pinned {
			pin.Secondary()
		}
		if pin.Clicked() {
			c.After(func() { m.toggleGroupPin(group) })
		}
		closeButton := ui.Button(c, uiText("关闭分组 ")+group.Name).Icon(closeIcon).IconOnly().Ghost().
			Size(tabStripButtonSize, tabStripButtonSize).Shrink(0).ButtonRecipe(groupedTabButtonRecipe).
			Tooltip(uiText("关闭分组")).Disabled(blocked)
		showClose, _ := tabStripCloseVisible(c.Canvas(), group.hit, pin.N().ID, closeButton.N().ID, blocked || m.tabDrag.Dragging())
		if !showClose {
			closeButton.Opacity(0)
		}
		if showClose && closeButton.Clicked() {
			c.After(func() { m.closeTabGroup(group) })
		}
	})
	if !blocked {
		if header.Clicked() {
			doubleClick := header.DoubleClicked()
			c.After(func() { m.clickTabGroup(group, doubleClick) })
		}
		m.groupContextMenu(c, header, group)
	}
}

func tabStripCloseVisible(canvas *gfx.Canvas, card, pin, close gfx.ID, blocked bool) (visible, hoveringControl bool) {
	if blocked || canvas == nil {
		return false, false
	}
	hovered, focused := canvas.Hovered(), canvas.FocusVisible()
	hoveringControl = hovered == pin || hovered == close
	return hoveringControl || hovered == card || focused == card || focused == pin || focused == close, hoveringControl
}

func drawTabGroupLine(d *ui.DrawContext, group *tabGroup, x, width float32, joining bool) {
	accent := group.accent()
	line := gfx.Rect{X: x, Y: d.Rect.Y + tabStripHeight - 4, Width: max(0, width), Height: 2}
	if joining {
		line.Y--
		line.Height = 4
	} else {
		accent.Alpha = .72
	}
	d.Canvas.Rounded(line, line.Height/2, d.Fade(accent))
}

func drawGroupUnderlineHighlight(d *ui.DrawContext, accent gfx.Color) {
	if d.State.Disabled || !d.State.Hovered && !d.State.FocusVisible {
		return
	}
	line := gfx.Rect{X: d.Rect.X + 6, Y: d.Rect.Y + d.Rect.Height + 2, Width: d.Rect.Width - 12, Height: 2}
	d.Canvas.Rounded(line, 1, d.Fade(accent))
}

func (m *editorApp) paintTabGhost(d *ui.DrawContext, slotWidth float32, count int) {
	tab, group := m.tabGhost, m.groupGhost
	if tab == nil && group == nil {
		return
	}
	width := min(slotWidth-2*tabStripInset, d.Rect.Width)
	const textLeft = tabStripPaddingLeft + tabStripIconSize + tabStripGap
	if group != nil {
		width = min(width, tabStripMaxGroupWidth)
	}
	if width <= textLeft+tabStripPaddingRight {
		return
	}
	at := m.tabDrag.At()
	grabX := min(m.tabGrabX, width-8)
	bounds := gfx.Rect{X: max(d.Rect.X, min(at.X-grabX+tabStripInset, d.Rect.X+d.Rect.Width-width)), Y: d.Rect.Y + tabStripItemTop, Width: width, Height: tabStripItemSize}
	if m.editorPrefs.WrapFileTabs {
		bounds.Y = max(d.Rect.Y, min(at.Y-tabStripItemSize/2, d.Rect.Y+d.Rect.Height-tabStripItemSize))
	}
	var title string
	var icon gfx.Icon
	accent := m.theme.Ring
	var tint gfx.Color
	if group != nil {
		title = group.Name + " · " + strconv.Itoa(count)
		icon, tint = folderOpenIcon, group.accent()
		if group.Collapsed {
			icon = folderIcon
		}
		accent = tint
	} else {
		title = tab.tabTitle()
		icon, tint = m.fileAppearance(tab.title())
		if tab.group != nil {
			accent = tab.group.accent()
		}
	}
	radius := m.workbenchTabRadius()
	d.Canvas.Elevate(bounds, radius, gfx.ShadowSM)
	d.Canvas.RoundedBorder(bounds, radius, 1, accent, m.theme.CardElevated)
	d.Canvas.DrawIcon(icon, gfx.Rect{X: bounds.X + tabStripPaddingLeft, Y: bounds.Y + (tabStripItemSize-tabStripIconSize)/2, Width: tabStripIconSize, Height: tabStripIconSize}, tint)
	style := gfx.TextStyle{Size: tabStripTitleSize, Color: m.theme.Foreground}
	textBounds := gfx.Rect{X: bounds.X + textLeft, Y: bounds.Y + (tabStripItemSize-24)/2, Width: bounds.Width - textLeft - tabStripPaddingRight, Height: 24}
	var lines [1]string
	if visible := d.Canvas.WrapLines(lines[:0], title, style.Size, style.Weight, textBounds.Width, 1); len(visible) != 0 {
		d.Canvas.Label(visible[0], textBounds, style)
	}
}
