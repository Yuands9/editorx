package editor

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/ui"
)

type jsonPaneView uint8

const (
	jsonBothPanes jsonPaneView = iota
	jsonSourceOnly
	jsonResultOnly
)

func (t *editorTab) focusJSONResult() {
	if t.jsonPane != jsonSourceOnly {
		t.source.focus, t.result.focus = false, true
	}
}

func (t *editorTab) setJSONPaneView(view jsonPaneView) {
	target := t.source
	if view == jsonResultOnly || view == jsonBothPanes && t.jsonPane == jsonSourceOnly {
		target = t.result
	}
	if view != jsonBothPanes {
		hidden := t.source
		if view == jsonSourceOnly {
			hidden = t.result
		}
		hidden.text.CancelComposition()
		t.updateResult()
		hidden.focused = false
	}
	t.jsonPane, t.scroll.ready = view, false
	t.source.focus, t.result.focus = target == t.source, target == t.result
	if t.search.open && !t.searchPaneVisible(t.search.target) {
		t.search.target, t.search.ready = target, false
		if target == t.result {
			t.search.replacing = false
		}
	}
}

var jsonExtraActions = [...]string{"Form-Data", "转义", "去转义", "Unicode 编码", "Unicode 解码"}

func (m *editorApp) jsonToolbar(c ui.C, t *editorTab, blocked bool) {
	ui.Flow(c).FillWidth().MinHeight(40).PadX(8).PadY(3).Gap(2).LineGap(3).Items(ui.Center).Children(func() {
		if !t.jsonCompare {
			ui.Row(c).Pad(3).Gap(2).Radius(16).Background(m.theme.Card).Children(func() {
				for _, action := range []string{"格式化", "压缩", "键排序"} {
					button := ui.Button(c, uiText(action)).Ghost().Height(28).FontSize(12).Disabled(blocked)
					if t.jsonAction == action {
						button.Secondary()
					}
					if button.Clicked() {
						c.After(func() { m.jsonAction(t, action) })
					}
				}
			})
			if ui.Button(c, uiText("转 XML")).Ghost().Height(30).FontSize(12).Disabled(blocked).Clicked() {
				c.After(func() { m.jsonAction(t, "转 XML") })
			}
		}
		compare := ui.Button(c, uiText("对比")).Ghost().Height(30).FontSize(12).Disabled(blocked).Tooltip(uiText("比较两个 JSON 的字段、类型和值"))
		if t.jsonCompare {
			compare.Secondary().Tooltip(uiText("退出 JSON 对比"))
		}
		if compare.Clicked() {
			c.After(func() {
				t.jsonCompare = !t.jsonCompare
				t.diffReady = false
				t.jsonMenu, t.diffMenus = false, [2]bool{}
				t.source.text.CancelComposition()
				t.result.text.CancelComposition()
				t.comparison.text.CancelComposition()
				t.source.focus, t.comparison.focus = !t.jsonCompare, t.jsonCompare
			})
		}
		if !t.jsonCompare {
			more := ui.Button(c, uiText("更多")).Icon(chevronDownIcon).Ghost().Height(30).FontSize(12).Disabled(blocked)
			if isJSONExtraAction(t.jsonAction) {
				more.Secondary().Tooltip(fmt.Sprintf(uiText("已应用 %s，再次选择可取消"), uiText(t.jsonAction)))
			}
			if more.Clicked() {
				t.jsonMenu = !t.jsonMenu
			}
			ui.Menu(c, more, &t.jsonMenu, func(menu *ui.MenuItems) {
				styleJSONMenu(menu)
				menu.WidthRange(200, 240)
				menu.Label(m.menuText("转换与编码"))
				for _, action := range jsonExtraActions {
					if menu.Item(m.menuText(action)).Checked(t.jsonAction == action).Clicked() {
						c.After(func() { m.jsonAction(t, action) })
					}
				}
			})
		}
		ui.Slot(c).Grow(1)
		ui.Row(c.Part("scroll-and-indent")).Items(ui.Center).Gap(2).Children(func() {
			if !t.jsonCompare && t.jsonPane != jsonBothPanes {
				label := "显示源文件"
				if t.jsonPane == jsonSourceOnly {
					label = "显示处理结果"
				}
				if ui.Button(c.Part("restore-pane"), uiText(label)).Ghost().Height(28).FontSize(12).Disabled(blocked).Clicked() {
					c.After(func() { t.setJSONPaneView(jsonBothPanes) })
				}
			}
			sync := ui.Button(c.Part("sync-scroll"), uiText("同步滚动")).Icon(syncScrollIcon).IconOnly().Ghost().Size(28, 28).
				Disabled(blocked || !t.jsonCompare && t.jsonPane != jsonBothPanes).Tooltip(uiText("左右面板同步滚动；点击切换"))
			if t.scroll.enabled {
				sync.Secondary()
			}
			if sync.Clicked() {
				t.scroll.enabled, t.scroll.ready = !t.scroll.enabled, false
			}
			for _, indent := range []int{2, 4} {
				button := ui.Button(c.Part("json-indent").KeyInt(indent), fmt.Sprintf(uiText("%d 空格"), indent)).Ghost().Height(28).FontSize(11).Disabled(blocked).Tooltip(uiText("格式化缩进"))
				if t.jsonIndent == indent {
					button.Secondary()
				}
				if button.Clicked() {
					c.After(func() {
						t.indentOverride = true
						t.setJSONIndent(indent)
						t.focusJSONResult()
					})
				}
			}
		})
	})
}

func (m *editorApp) jsonView(c ui.C, t *editorTab, blocked bool) {
	if t.jsonCompare {
		m.jsonDiffView(c, t, blocked)
		return
	}
	t.source.view.Snapshot.MarkLayers = nil
	if t.jsonPane == jsonResultOnly && t.source.focus {
		t.source.focus, t.result.focus = false, true
	}
	resultMatchesSource := false
	if t.jsonPane != jsonSourceOnly && t.resultKind == "JSON" {
		source := t.source.text.String()
		resultMatchesSource = source == t.result.text.String()
		if resultMatchesSource && t.result.foldSource != source {
			t.source.updateFolds()
			if t.source.foldSource == source {
				t.result.foldSource, t.result.folds = source, t.source.folds
			}
			clear(t.result.collapsed)
		} else {
			t.result.updateFolds()
		}
	}
	foldable := t.resultError == "" && t.resultKind == "JSON" && len(t.result.folds) > 0
	stacked := t.jsonStacked
	layout, split := ui.Row, &t.split
	if stacked {
		layout, split = ui.Column, &t.jsonStackedSplit
		if split.Ratio == 0 {
			split.Ratio = .5
		}
	}
	layout(c).FillWidth().Grow(1).MinHeight(0).PadX(10).PadBottom(10).DrawOver(func(d *ui.DrawContext) {
		if narrow := d.Rect.Width < 500; t.jsonPane == jsonBothPanes && narrow != stacked {
			t.jsonStacked = narrow
			d.Canvas.RequestFrame()
		}
	}).Children(func() {
		if t.jsonPane != jsonResultOnly {
			source := ui.Column(c).MinWidth(0).MinHeight(0).Radius(16).Background(m.theme.Card).Clip()
			switch {
			case t.jsonPane == jsonSourceOnly:
				source.Fill().Grow(1)
			case stacked:
				source.FillWidth().Height(split.Pos).Shrink(0)
			default:
				source.Width(split.Pos).FillHeight()
			}
			source.Children(func() { m.jsonSourcePane(c, t, blocked) })
		}
		if t.jsonPane == jsonSourceOnly {
			return
		}
		if t.jsonPane == jsonBothPanes {
			divider := ui.Splitter(c, split)
			if stacked {
				divider.Mins(92, 104).SplitterThickness(8).Label(uiText("调整 JSON 编辑区高度"))
			} else {
				divider.Mins(210, 260).SplitterThickness(10)
			}
			workspaceSplitter(divider, m.theme.Background)
		}
		result := ui.Column(c).Fill().Grow(1).MinWidth(0).MinHeight(0).Radius(16).Background(m.theme.Card).Clip()
		result.Children(func() { m.jsonResultPane(c, t, blocked, foldable, resultMatchesSource) })
	})
}

func (m *editorApp) jsonSourcePane(c ui.C, t *editorTab, blocked bool) {
	ui.Row(c).FillWidth().Height(38).PadX(14).Gap(6).Items(ui.Center).Children(func() {
		ui.Text(c, uiText("源文件")).FontSize(12).Bold()
		ui.Slot(c).Grow(1)
		ui.Text(c, uiText("原样输入")).FontSize(11).Muted()
		if t.jsonPane == jsonBothPanes {
			jsonHidePaneButton(c, t, jsonResultOnly, "收起源文件", blocked)
		}
	})
	m.sourceEditor(c, t, blocked).FillWidth().Grow(1)
	ui.Row(c).FillWidth().Height(28).PadX(12).Items(ui.Center).Children(func() {
		ui.Text(c, fmt.Sprintf(uiText("%d 字符 · %d 行"), t.source.text.RuneCount(), strings.Count(t.source.text.String(), "\n")+1)).FontSize(11).Muted()
	})
}

func jsonHidePaneButton(c ui.C, t *editorTab, view jsonPaneView, label string, blocked bool) {
	title := uiText(label)
	if ui.Button(c.Part("hide-json-pane").KeyInt(int(view)), title).Icon(closeIcon).IconOnly().Ghost().Size(28, 28).Disabled(blocked).Tooltip(title).Clicked() {
		c.After(func() { t.setJSONPaneView(view) })
	}
}

func (m *editorApp) jsonResultPane(c ui.C, t *editorTab, blocked, foldable, resultMatchesSource bool) {
	ui.Row(c).FillWidth().Height(38).PadX(10).Gap(2).Items(ui.Center).Children(func() {
		title := fmt.Sprintf(uiText("%s结果"), uiText(t.jsonAction))
		if t.jsonPreview != nil {
			title += uiText(" · 正在更新…")
		}
		if t.resultDraft {
			title = uiText("右侧草稿")
		}
		ui.Text(c, title).FontSize(12).Bold().Grow(1).MinWidth(0).Ellipsis().Hit(ui.ID(c), title).Tooltip(title)
		if ui.Button(c, uiText("复制")).Icon(copyIcon).IconOnly().Ghost().Width(28).Height(28).Disabled(blocked || t.jsonPreview != nil || t.resultError != "").Tooltip(uiText("复制完整结果")).Clicked() {
			c.After(func() { m.copyResult(t) })
		}
		if ui.Button(c, uiText("另存")).Icon(exportIcon).IconOnly().Ghost().Width(28).Height(28).Disabled(blocked || t.jsonPreview != nil || t.resultError != "").Tooltip(uiText("另存处理结果")).Clicked() {
			c.After(func() { m.exportResult(t) })
		}
		ui.Slot(c).Width(1).Height(14).Background(m.theme.Border)
		if ui.Button(c, uiText("展开")).Icon(expandIcon).IconOnly().Ghost().Width(28).Height(28).Disabled(blocked || !foldable).Tooltip(uiText("展开全部结构（仅多行 JSON）")).Clicked() {
			c.After(func() { t.result.foldAll(false) })
		}
		if ui.Button(c, uiText("折叠")).Icon(collapseIcon).IconOnly().Ghost().Width(28).Height(28).Disabled(blocked || !foldable).Tooltip(uiText("折叠全部结构（仅多行 JSON）")).Clicked() {
			c.After(func() { t.result.foldAll(true) })
		}
		if t.jsonPane == jsonBothPanes {
			jsonHidePaneButton(c, t, jsonSourceOnly, "收起处理结果", blocked)
		}
	})
	if t.resultError != "" {
		ui.Column(c).FillWidth().Pad(18).Gap(12).Children(func() {
			ui.Text(c, uiText("JSON 处理失败")).FontSize(15).Color(m.theme.Danger)
			ui.Text(c, t.resultError).FontSize(12).FillWidth().Ellipsis().Hit(ui.ID(c), t.resultError).Tooltip(t.resultError)
			if ui.Button(c, uiText("定位错误")).Secondary().Disabled(blocked || t.resultErrorOffset < 0 || t.resultErrorPane == nil).Clicked() {
				c.After(func() {
					pane := t.resultErrorPane
					if pane == t.source && t.jsonPane == jsonResultOnly {
						t.setJSONPaneView(jsonBothPanes)
					}
					pane.foldAll(false)
					pane.text.MoveTo(pane.text.RuneIndex(t.resultErrorOffset), false)
					t.source.focus, t.result.focus = pane == t.source, pane == t.result
				})
			}
		})
	}
	box := t.result.declare(c, "JSON 处理结果", !blocked).FillWidth().Grow(1).MinHeight(0)
	if !blocked {
		m.editorContextMenu(c, box, t, t.result)
	}
	ui.Row(c).FillWidth().Height(28).PadX(12).Gap(6).Items(ui.Center).Children(func() {
		status := fmt.Sprintf(uiText("同步编辑 · %d 字符"), t.result.text.RuneCount())
		if t.resultError != "" {
			status = uiText("等待修正")
		} else if t.resultDraft {
			status = fmt.Sprintf(uiText("右侧草稿 · %d 字符"), t.result.text.RuneCount())
		} else if t.resultKind == "Form-Data" {
			status = uiText("转换预览 · key:value")
		} else if !t.jsonLiveResult() {
			status = uiText("转换预览")
		}
		if folded := len(t.result.view.Snapshot.FoldedLines); folded > 0 {
			status += fmt.Sprintf(uiText(" · %d 节点已折叠"), folded)
		}
		ui.Text(c, status).FontSize(11).Muted().Grow(1).MinWidth(0).Ellipsis().Hit(ui.ID(c), status).Tooltip(status)
		if label := t.jsonResultApplyLabel(resultMatchesSource); label != "" {
			if ui.Button(c.Part("apply-result"), uiText(label)).Ghost().Height(24).FontSize(11).Disabled(blocked || t.jsonPreview != nil || t.jsonComposing()).Clicked() {
				c.After(func() { m.applyResult(t) })
			}
		}
	})
}
