package editor

import (
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
)

type markdownInsertAction struct {
	label, keywords, content string
	icon                     gfx.Icon
	insert                   func(*markdownLiveInput, int)
}

func markdownInsertActions() []markdownInsertAction {
	return []markdownInsertAction{
		{label: "正文", keywords: "paragraph text", content: uiText("正文")},
		{label: "标题 2", keywords: "heading title h2", content: "## " + uiText("标题")},
		{label: "无序列表", keywords: "bullet list unordered", content: "- " + uiText("条目")},
		{label: "有序列表", keywords: "number list ordered", content: "1. " + uiText("条目")},
		{label: "任务清单", keywords: "task todo checklist", content: "- [ ] " + uiText("任务")},
		{label: "引用", keywords: "quote blockquote", content: "> " + uiText("引用")},
		{label: "代码块", keywords: "code fenced", content: "~~~\n\n~~~", icon: codeIcon},
		{label: "高亮块", keywords: "callout note alert hint 提示", content: "> [!NOTE]\n> " + uiText("正文")},
		{label: "折叠块", keywords: "details disclosure collapse 折叠", content: markdownDetailsPrefix + uiText("正文") + markdownDetailsSuffix},
		{label: "分隔线", keywords: "divider rule hr", content: "---"},
		{label: "分栏", keywords: "columns split layout", insert: (*markdownLiveInput).insertColumns},
		{label: "插入表格", keywords: "table grid", icon: tableViewIcon, insert: (*markdownLiveInput).insertTableAfter},
	}
}

func (action markdownInsertAction) apply(live *markdownLiveInput, after int) {
	if action.insert != nil {
		action.insert(live, after)
		return
	}
	live.insertMarkdownBlock(after, action.content)
}

type markdownInsertPicker struct {
	open, focus bool
	query       ui.Field
	list        ui.ListState
	lastQuery   string
}

func (input *markdownPreviewInput) openInsertPicker() {
	clear(input.toolbarMenus[:])
	input.tablePicker.open = false
	state := &input.insertPicker
	state.open, state.focus = true, true
	state.query.SetText("")
	state.lastQuery = ""
	state.list.Select(0)
	state.list.ScrollIntoView(0)
}

func (m *editorApp) markdownInsertPickerButton(c ui.C, input *markdownPreviewInput, disabled bool) {
	state := &input.insertPicker
	shortcut := keymap.Chord{Modifiers: ui.Ctrl | ui.Alt, Key: gfx.KeyEnter}
	anchor := markdownFormatButton(c.Part("insert"), "插入内容", "", plusIcon, state.open, disabled).
		Tooltip(uiText("插入内容") + " · " + shortcut.Label())
	input.toolbarActions = append(input.toolbarActions, anchor.N().ID)
	if disabled {
		state.open = false
		return
	}
	if anchor.Clicked() {
		if state.open {
			state.open = false
			input.focus = true
		} else {
			input.openInsertPicker()
		}
	}
	if ui.PopoverWith(c, anchor, ui.PopoverSpec{
		Align: ui.Start, Width: 286, Padding: 8, Instant: true,
	}, &state.open, func() {
		m.markdownInsertResults(c, input)
	}) {
		input.focus = true
	}
}

func (m *editorApp) markdownInsertResults(c ui.C, input *markdownPreviewInput) {
	state := &input.insertPicker
	query := strings.TrimSpace(strings.ToLower(state.query.Text()))
	actions := markdownInsertActions()
	matches := actions[:0]
	for _, action := range actions {
		label := strings.ToLower(uiText(action.label) + " " + action.label + " " + action.keywords)
		if strings.Contains(label, query) {
			matches = append(matches, action)
		}
	}
	if query != state.lastQuery {
		state.lastQuery = query
		state.list.Select(0)
		state.list.ScrollIntoView(0)
	}

	choose := func(index int) {
		if index >= 0 && index < len(matches) {
			action := matches[index]
			c.After(func() {
				state.open = false
				input.focus = true
				action.apply(&input.live, -1)
			})
		}
	}

	ui.Column(c).FillWidth().Gap(5).Children(func() {
		field := ui.TextField(c.Part("search"), &state.query, uiText("搜索插入内容"), uiText("搜索插入内容")).
			Icon(searchIcon).FillWidth().Height(32).OnKey(func(event gfx.KeyEvent) gfx.EventResult {
			if event.Release || event.Modifiers != 0 || state.query.GetEditor().CompositionActive() || len(matches) == 0 {
				return gfx.EventResult{}
			}
			direction := 0
			if event.Key == gfx.KeyUp {
				direction = -1
			}
			if event.Key == gfx.KeyDown {
				direction = 1
			}
			if direction == 0 {
				return gfx.EventResult{}
			}
			index := (max(0, state.list.Selected()) + direction + len(matches)) % len(matches)
			state.list.Select(index)
			state.list.ScrollIntoView(index)
			return gfx.EventResult{Handled: true, Repaint: true}
		})
		if state.focus {
			field.AutoFocus()
			state.focus = false
		}
		if field.Submitted() {
			choose(state.list.Selected())
		}
		if len(matches) == 0 {
			ui.Text(c, uiText("找不到匹配的插入项")).Muted().FontSize(12).PadX(8).Height(36)
			return
		}
		state.list.Label = func(index int) string { return uiText(matches[index].label) }
		ui.List(c.Part("matches"), &state.list, len(matches), func(row ui.ListRow) {
			action := matches[row.Index]
			box := row.Element.Height(32).PadX(8).Gap(7).Items(ui.Center).Radius(5)
			if row.Selected() {
				box.Background(m.theme.Selection)
			}
			box.Children(func() {
				icon := action.icon
				if icon.ViewBox <= 0 {
					icon = blankMenuIcon
				}
				ui.Icon(row.C, icon).Size(15, 15).Color(m.theme.MutedForeground)
				ui.Text(row.C, uiText(action.label)).FontSize(13).Grow(1).Ellipsis()
			})
			if box.Clicked() {
				choose(row.Index)
			}
		}).FillWidth().Height(min(224, float32(32*len(matches))))
		if index, submitted := state.list.Submitted(); submitted {
			choose(index)
		}
	})
}
