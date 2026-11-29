package editor

import (
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

var ideDockPositions = [...]struct{ edge, label string }{
	{"bottom", "底部"}, {"left", "左侧"}, {"right", "右侧"}, {"top", "顶部"},
}

func (tool ideToolWindow) dockKey() ideToolWindow {
	if tool == ideUsages {
		return ideFind
	}
	return tool
}

func (dock *ideToolWindows) edge(tool ideToolWindow) string {
	if edge := dock.edges[tool.dockKey()]; edge != "" {
		return edge
	}
	if tool == ideEndpoints || tool == ideMaven {
		return "right"
	}
	return "bottom"
}

func (dock *ideToolWindows) position(tool ideToolWindow) int {
	for index, position := range ideDockPositions {
		if dock.edge(tool) == position.edge {
			return index
		}
	}
	return 0
}

func (dock *ideToolWindows) split(position int) *ui.SplitterState {
	split := &dock.sizes[position]
	if split.Ratio == 0 {
		switch position {
		case 0:
			split.Ratio, split.Pos = .71, 455
		case 2:
			split.Ratio, split.Pos = .75, 760
		default:
			split.Ratio, split.Pos = .32, 245
		}
	}
	return split
}

func (m *editorApp) ideToolMoveMenu(c ui.C, tool ideToolWindow, blocked bool) {
	dock := &m.ide.dock
	index, key := dock.position(tool), tool.dockKey()
	label := uiText("移动工具窗口")
	button := ui.Button(c.Part("button"), label).Icon(leftPanelIcon).IconOnly().Ghost().Size(28, 26).Disabled(blocked)
	if tool != ideMaven && (tool != ideBuild || !m.ide.build.mavenConsole) {
		button.Tooltip(label)
	}
	if button.Clicked() {
		dock.moveMenus[key] = !dock.moveMenus[key]
	}
	ui.Menu(c, button, &dock.moveMenus[key], func(items *ui.MenuItems) {
		for target, position := range ideDockPositions {
			if items.Item(uiText(position.label)).Checked(index == target).Clicked() {
				c.After(func() {
					dock.open[index] = ideToolCount
					dock.edges[key], dock.moveMenus[key] = position.edge, false
					m.showIDETool(tool)
				})
			}
		}
	})
}

func ideWorkspaceSplitter(splitter ui.Box, surface gfx.Color) ui.Box {
	return splitter.DrawOver(func(d *ui.DrawContext) {
		id := d.Node.ID
		if d.Canvas.Hovered() == id || d.Canvas.Pressed() == id || d.Canvas.FocusVisible() == id {
			return
		}
		d.Canvas.Fill(d.Rect, d.Fade(surface))
	})
}

func (m *editorApp) ideDockedEditor(c ui.C, tab *editorTab, blocked bool) {
	dock := &m.ide.dock
	if !dock.expanded {
		m.declareEditorWorkArea(c.Part("editor"), ui.Row(c.Part("layout")).FillWidth().Grow(1).Basis(0).MinHeight(0), tab, blocked)
		return
	}
	var declare func(ui.C, ui.Box, int)
	declare = func(scope ui.C, area ui.Box, depth int) {
		if depth == len(ideDockPositions) {
			m.declareEditorWorkArea(c.Part("editor"), area, tab, blocked)
			return
		}
		position := [...]int{0, 3, 1, 2}[depth]
		tool := dock.open[position]
		if tool == ideToolCount {
			declare(scope, area, depth+1)
			return
		}
		horizontal := position == 1 || position == 2
		toolFirst := position == 1 || position == 3
		dimensions := dock.split(position)
		area.Children(func() {
			newSlot := func(key string, horizontalChildren, first bool) ui.Box {
				layout := ui.Column
				if horizontalChildren {
					layout = ui.Row
				}
				box := layout(scope.Part(key)).MinWidth(0).MinHeight(0).Clip()
				if horizontal {
					box.FillHeight()
				} else {
					box.FillWidth()
				}
				if !first {
					return box.Grow(1).Basis(0)
				}
				if horizontal {
					return box.Width(dimensions.Pos).Shrink(0)
				}
				return box.Height(dimensions.Pos).Shrink(0)
			}
			drawTool := func(first bool) {
				newSlot("tool-slot", false, first).Children(func() {
					m.ideToolWindows(c.Part("window").KeyInt(int(tool)), tool, blocked)
				})
			}
			drawEditor := func(first bool) {
				nextHorizontal := true
				for next := depth + 1; next < len(ideDockPositions); next++ {
					other := [...]int{0, 3, 1, 2}[next]
					if dock.open[other] != ideToolCount {
						nextHorizontal = other == 1 || other == 2
						break
					}
				}
				declare(scope.Part("body"), newSlot("body-slot", nextHorizontal, first), depth+1)
			}
			if toolFirst {
				drawTool(true)
			} else {
				drawEditor(true)
			}
			minTool, minEditor := float32(175), float32(165)
			adjust := "调整底部面板高度"
			if position == 3 {
				adjust = "调整顶部面板高度"
			}
			if horizontal {
				minTool, minEditor, adjust = 220, 320, "调整工具窗口宽度"
			}
			splitter := ideWorkspaceSplitter(ui.Splitter(scope.Part("split"), dimensions).Label(uiText(adjust)), m.theme.Card)
			if toolFirst {
				splitter.Mins(minTool, minEditor)
				drawEditor(false)
			} else {
				splitter.Mins(minEditor, minTool)
				drawTool(false)
			}
		})
	}
	layout := ui.Row
	if dock.open[0] != ideToolCount || dock.open[3] != ideToolCount {
		layout = ui.Column
	}
	declare(c, layout(c.Part("layout")).FillWidth().Grow(1).Basis(0).MinWidth(0).MinHeight(0), 0)
}
