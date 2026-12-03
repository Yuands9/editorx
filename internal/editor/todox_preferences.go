package editor

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Yuands9/editorx/internal/todox/todo"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	todoXMinBackupKeep = 1
	todoXMaxBackupKeep = 99
)

type todoXPreferencesForm struct {
	sortByDue, wide           bool
	floatingBall, background  bool
	ball                      todoXBallSettingsState
	shortcutEdit              shortcutEditState
	stageEdit                 *todoXStageEdit
	categoryEdit              *todoXCategoryEdit
	section                   string
	query                     ui.Field
	stageList, categoryList   ui.ListState
	focus, snooze, backupKeep ui.Field
	quietStart, quietEnd      todoXClock
	quietEnabled              bool
	storage                   *todo.StorageDetails
	autoBackup                string
	problem                   string
}

func newTodoXPreferences(settings todo.Settings) *todoXPreferencesForm {
	form := &todoXPreferencesForm{section: todoXSettingsGeneral, autoBackup: settings.AutoBackup, sortByDue: settings.SortByDue}
	form.focus.SetText(strconv.Itoa(settings.FocusMinutes))
	form.snooze.SetText(strconv.Itoa(settings.SnoozeMinutes))
	form.quietEnabled = settings.QuietStart != "" && settings.QuietEnd != ""
	form.quietStart, form.quietEnd = todoXClock{hour: 22}, todoXClock{hour: 7}
	if start, err := time.Parse("15:04", settings.QuietStart); err == nil {
		form.quietStart = todoXClock{hour: start.Hour(), minute: start.Minute()}
	}
	if end, err := time.Parse("15:04", settings.QuietEnd); err == nil {
		form.quietEnd = todoXClock{hour: end.Hour(), minute: end.Minute()}
	}
	form.backupKeep.SetText(strconv.Itoa(settings.BackupKeep))
	return form
}

const (
	todoXSettingsGeneral    = "通用"
	todoXSettingsStages     = "阶段"
	todoXSettingsCategories = "分类"
	todoXSettingsReminders  = "提醒"
	settingsTodoXBall       = "浮球设置"
)

var todoXSettingsSections = [...]settingSection{
	{todoXSettingsGeneral, "任务排序、交付时间、添加时间", settingsIcon},
	{settingsTodoXBall, "桌面浮球、位置、动画、外形、透明度", todoXBallIcon},
	{settingsStorage, "数据库、附件、备份、存储、空间、压缩", folderIcon},
	{settingsShortcuts, "全局打开待办、全局快速添加、热键", keyboardIcon},
	{todoXSettingsStages, "任务阶段、看板、进行中", todoXStepsIcon},
	{todoXSettingsCategories, "任务分类、颜色、隐藏、筛选", todoXCategoryIcon},
	{todoXSettingsReminders, "专注、稍后提醒、免打扰", todoXClockIcon},
}

func (m *editorApp) activeTodoXSettings() *todoXPreferencesForm {
	if m.appSettings.open {
		if m.appSettings.section == settingsTodoX {
			return m.appSettings.todoX
		}
		return nil
	}
	if m.todoPanel != nil {
		return m.todoPanel.preferences
	}
	return nil
}

func (m *editorApp) todoXPreferences(c ui.C, active **todoXPreferencesForm, docked, wide bool) {
	service := m.todoWorkbench()
	if m.desktop == nil || m.desktop.application == nil {
		service.poll()
	}
	if m.todoXEnabled && service.current != nil && (*active == nil || (*active).section == "") {
		preferences, err := m.applicationPreferences()
		form := newTodoXPreferences(service.current.settings)
		form.floatingBall, form.background = preferences.TodoXFloatingBall, preferences.TodoXBackground
		if err != nil {
			form.problem = err.Error()
		}
		*active = form
	}
	form := *active
	blocked := m.interactionBlocked()
	back := m.backFromSettings
	if docked {
		back = m.closeDockedTodoXSettings
	}
	modalOpen := form != nil && (form.stageEdit != nil && form.stageEdit.open || form.categoryEdit != nil && form.categoryEdit.open)
	page := ui.Column(c).FillWidth().Grow(1).MinWidth(0).MinHeight(0).Gap(8)
	if !blocked && !modalOpen {
		escape := false
		if docked {
			escape = page.Shortcut(0, "escape")
		} else {
			escape = ui.Shortcut(c.Part("escape"), 0, "escape")
		}
		if escape {
			if form != nil && form.shortcutEdit.recording() {
				form.shortcutEdit = shortcutEditState{}
			} else {
				c.After(back)
			}
		}
	}
	page.Children(func() {
		ui.Row(c.Part("header")).FillWidth().Height(36).Gap(8).Items(ui.Center).Children(func() {
			if settingsBackButton(c.Part("back"), blocked).Clicked() {
				c.After(back)
			}
			ui.Text(c.Part("title"), uiText(settingsTodoX)).FontSize(17).Bold().Grow(1).MinWidth(0).Ellipsis()
			if docked {
				m.panelMaximizeButton(c.Part("maximize"), panelTodoX, blocked || modalOpen)
				label := uiText("关闭设置页")
				if ui.Button(c.Part("close"), label).Icon(closeIcon).IconOnly().Ghost().Size(28, 28).Tooltip(label).Disabled(blocked).Clicked() {
					c.After(back)
				}
			}
		})
		if !m.todoXEnabled {
			ui.Text(c.Part("disabled"), uiText("请先启用内置 TodoX。")).Muted().FontSize(13)
			return
		}
		if service.problem != nil {
			ui.Wrap(c.Part("error"), uiText(service.problem.Error())).FillWidth().Color(m.theme.Danger).FontSize(12)
		}
		if service.current == nil {
			if service.pending != nil {
				ui.Text(c.Part("loading"), uiText("正在打开待办…")).Muted().FontSize(13)
			} else if ui.Button(c.Part("retry"), uiText("重试")).Ghost().Disabled(blocked).Clicked() {
				c.After(func() { m.submitTodoX(nil, nil) })
			}
			return
		}
		if m.desktop != nil {
			form.floatingBall = m.desktop.preferences.TodoXFloatingBall
			form.background = m.desktop.preferences.TodoXBackground
		}
		form.wide = wide
		m.todoXPreferencesLayout(c.Part("body"), form, service.current, blocked || service.pending != nil)
	})
}

func (m *editorApp) saveTodoXDesktopOptions(form *todoXPreferencesForm, floatingBall, background *bool) {
	preferences, err := m.applicationPreferences()
	if err != nil {
		form.problem = err.Error()
		return
	}
	if floatingBall != nil {
		preferences.TodoXFloatingBall = *floatingBall
	}
	if background != nil {
		preferences.TodoXBackground = *background
	}
	form.problem = ""
	if m.persistApplicationSettings(preferences) {
		form.floatingBall, form.background = preferences.TodoXFloatingBall, preferences.TodoXBackground
	} else {
		form.problem = m.appSettings.problem
	}
}

func (m *editorApp) todoXPreferencesLayout(c ui.C, form *todoXPreferencesForm, data *todoXSnapshot, blocked bool) {
	ui.Row(c).FillWidth().Grow(1).MinHeight(0).Gap(12).Children(func() {
		if form.wide {
			ui.Column(c.Part("navigation")).Width(160).Shrink(0).MinHeight(0).Pad(8).Radius(12).Background(m.theme.Card).Children(func() {
				ui.Scroll(c.Part("sections")).FillWidth().Grow(1).MinHeight(0).Gap(4).Scrollbars().Children(func() {
					for _, section := range todoXSettingsSections {
						m.todoXSettingsNavItem(c.Key(section.label), form, section, blocked)
					}
				})
			})
		}
		ui.Column(c.Part("page")).Grow(1).MinWidth(0).MinHeight(0).Gap(8).Pad(12).Radius(12).
			Border(1, m.theme.Border).Children(func() {
			ui.TextField(c.Part("search"), &form.query, uiText("搜索 TodoX 设置"), uiText("搜索设置")).
				Icon(searchIcon).FillWidth().Height(34).Disabled(blocked)
			matching := make([]string, 0, len(todoXSettingsSections))
			query := strings.ToLower(strings.TrimSpace(form.query.Text()))
			for _, section := range todoXSettingsSections {
				if strings.Contains(strings.ToLower(section.label+" "+uiText(section.label)+" "+section.topics), query) {
					matching = append(matching, section.label)
				}
			}
			if len(matching) == 0 {
				ui.Text(c.Part("empty"), uiText("没有匹配的设置")).Muted().FontSize(13)
				return
			}
			section := form.section
			if !slices.Contains(matching, section) {
				section = matching[0]
			}
			if !form.wide || query != "" {
				ui.Select(c.Part("page-select"), &section, matching, uiText).Label(uiText(settingsTodoX)).
					FillWidth().Height(32).Disabled(blocked)
			}
			m.setTodoXSettingsSection(form, section)
			m.todoXSettingsPage(c.Part("content").Key(section), form, data, section, form.wide, blocked)
		})
	})
}

func (m *editorApp) setTodoXSettingsSection(form *todoXPreferencesForm, section string) {
	if form.section != section {
		m.leaveTodoXBallSettings(form)
		form.shortcutEdit = shortcutEditState{}
		form.section, form.problem = section, ""
	}
}

func (m *editorApp) todoXSettingsNavItem(c ui.C, form *todoXPreferencesForm, section settingSection, blocked bool) {
	label, selected := uiText(section.label), form.section == section.label
	row := ui.Row(c).FillWidth().Height(36).PadX(9).Gap(8).Items(ui.Center).Radius(8).
		HitWith(ui.ID(c), label, gfx.HitOptions{Role: gfx.RoleTab, Selected: selected, Disabled: blocked}).
		Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Ring(1, m.theme.Ring))
	color := m.theme.MutedForeground
	if selected {
		row.Background(m.theme.Secondary)
		color = m.theme.Ring
	}
	row.Children(func() {
		ui.Icon(c.Part("icon"), section.icon).Size(15, 15).Shrink(0).Color(color)
		text := ui.Text(c.Part("name"), label).FontSize(13).MinWidth(0).Ellipsis()
		if selected {
			text.Bold()
		}
	})
	if row.Clicked() {
		c.After(func() {
			m.setTodoXSettingsSection(form, section.label)
			form.query.SetText("")
		})
	}
}

func (m *editorApp) todoXSettingsPage(c ui.C, form *todoXPreferencesForm, data *todoXSnapshot, section string, wide, blocked bool) {
	ui.Row(c.Part("heading")).FillWidth().Gap(6).Items(ui.Center).Children(func() {
		if wide {
			ui.Text(c.Part("name"), uiText(section)).Bold().FontSize(20).Grow(1)
		}
		switch section {
		case todoXSettingsGeneral, todoXSettingsReminders, settingsStorage:
			if ui.Button(c.Part("save"), uiText("保存设置")).Icon(todoXDoneIcon).Height(33).Disabled(blocked).Clicked() {
				c.After(func() { m.saveTodoXPreferences(form, section) })
			}
		case todoXSettingsStages:
			if ui.Button(c.Part("add-stage"), uiText("添加阶段")).Icon(plusIcon).Outline().Height(33).Disabled(blocked).Clicked() {
				form.stageEdit = &todoXStageEdit{open: true}
			}
		case todoXSettingsCategories:
			if ui.Button(c.Part("add-category"), uiText("添加分类")).Icon(plusIcon).Outline().Height(33).Disabled(blocked).Clicked() {
				form.categoryEdit = &todoXCategoryEdit{category: todo.Category{Color: todo.DefaultCategoryColor}, open: true}
			}
		}
	})
	if form.problem != "" {
		ui.Wrap(c.Part("problem"), uiText(form.problem)).FillWidth().Color(m.theme.Danger).FontSize(12)
	}
	switch section {
	case todoXSettingsGeneral:
		m.todoXSortSettings(c.Part("sort"), form, blocked)
	case todoXSettingsStages:
		m.todoXStageSettings(c.Part("stages"), form, data.stages, blocked)
	case todoXSettingsCategories:
		m.todoXCategorySettings(c.Part("categories"), form, data.categories, blocked)
	case todoXSettingsReminders, settingsStorage:
		ui.Scroll(c.Part("options")).FillWidth().Grow(1).MinHeight(0).Gap(8).Scrollbars().Children(func() {
			if section == todoXSettingsReminders {
				m.todoXReminderSettings(c.Part("reminders"), form, blocked)
			} else {
				m.todoXBackupSettings(c.Part("storage"), form, blocked)
			}
		})
	case settingsShortcuts:
		m.todoXShortcutSettings(c.Part("shortcuts"), form, data.settings, blocked)
	case settingsTodoXBall:
		ui.Scroll(c.Part("ball")).FillWidth().Grow(1).MinHeight(0).Gap(8).Scrollbars().Children(func() {
			m.todoXBallSettings(c.Part("ball-options"), form, data.settings, blocked)
		})
	}
}

func (m *editorApp) todoXBackupSettings(c ui.C, form *todoXPreferencesForm, blocked bool) {
	ui.Column(c).FillWidth().Pad(12).Gap(8).Radius(10).Border(1, m.theme.Border).Background(m.theme.Card).Children(func() {
		m.todoXNumberField(c.Part("backup-keep"), "保留备份数", &form.backupKeep, todoXMinBackupKeep, todoXMaxBackupKeep, blocked)
		ui.Text(c.Part("auto-label"), uiText("自动备份")).Muted().FontSize(12)
		ui.Select(c.Part("auto"), &form.autoBackup, []string{"", "daily", "weekly"}, func(value string) string {
			switch value {
			case "daily":
				return uiText("每天")
			case "weekly":
				return uiText("每周")
			default:
				return uiText("关闭")
			}
		}).FillWidth().Height(30).Label(uiText("自动备份")).Disabled(blocked)
		ui.Flow(c.Part("storage-actions")).FillWidth().Gap(5).LineGap(5).Children(func() {
			label := "查看存储占用"
			if form.storage != nil {
				label = "刷新占用"
			}
			if ui.Button(c.Part("usage"), uiText(label)).Outline().Small().Disabled(blocked).Clicked() {
				c.After(func() { m.todoXStorageDetails(form, false) })
			}
			if ui.Button(c.Part("compact"), uiText("压缩待办数据库")).Outline().Small().Disabled(blocked || form.storage == nil || form.storage.Reclaimable == 0).Clicked() {
				c.After(func() { m.todoXStorageDetails(form, true) })
			}
		})
		if usage := form.storage; usage != nil {
			for _, entry := range []struct {
				label string
				size  int64
			}{{"数据库", usage.Database}, {"附件", usage.Attachments}, {"备份", usage.Backups}, {"可回收空间", usage.Reclaimable}} {
				ui.Text(c.Key(entry.label), fmt.Sprintf("%s · %s", uiText(entry.label), historySize(entry.size))).Muted().FontSize(12)
			}
		}
	})
}

func (m *editorApp) todoXSettingsList(c ui.C, list *ui.ListState, count int, label string, draw func(ui.ListRow)) {
	const rowHeight = 44
	list.Handle = c.Canvas().Tree().Feature("todox-settings-order")
	ui.List(c, list, count, func(item ui.ListRow) {
		item.Element.Height(rowHeight).MinHeight(rowHeight).PadX(3).Gap(6).Items(ui.Center).Children(func() {
			if item.Index+1 < count {
				ui.Slot(item.C.Part("divider")).Absolute().Left(0).Right(0).Bottom(0).Height(1).Background(m.theme.Border)
			}
			draw(item)
		})
	}).Label(uiText(label)).FillWidth().Height(float32(count * rowHeight)).MinHeight(0).Shrink(1).Scrollbars()
}

func todoXSettingsIconButton(c ui.C, label string, icon gfx.Icon, blocked bool) ui.Box {
	name := uiText(label)
	return ui.Button(c, name).Icon(icon).IconOnly().Outline().Size(30, 30).Shrink(0).Tooltip(name).Disabled(blocked)
}

func (m *editorApp) todoXSettingsGrip(c ui.C, list *ui.ListState, index int, name string) {
	disabled := list.Reorder == nil
	label := fmt.Sprintf(uiText("排序 %s"), name)
	row := ui.Row(c).Size(27, 30).Shrink(0).Center().Radius(6).
		HitWith(list.Handle.At(index), label, gfx.HitOptions{Role: gfx.RoleButton, Disabled: disabled}).
		Tooltip(uiText("拖动排序，或按上下方向键移动")).Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Ring(1, m.theme.Ring))
	color := m.theme.MutedForeground
	if disabled {
		color = color.Mix(m.theme.Card, .55)
	}
	row.Children(func() { ui.Icon(c.Part("grip"), todoXReorderIcon).Size(15, 15).Color(color) })
}

func (m *editorApp) todoXSortSettings(c ui.C, form *todoXPreferencesForm, blocked bool) {
	ui.Column(c).FillWidth().Pad(10).Gap(5).Radius(9).Border(1, m.theme.Border).Children(func() {
		ui.Text(c, uiText("任务排序")).Bold()
		ui.Wrap(c, uiText("加急优先，已完成按完成时间从新到旧。")).FillWidth().FontSize(12).Muted()
		ui.Flow(c.Part("options")).FillWidth().Gap(3).LineGap(3).Children(func() {
			for index, label := range []string{"交付时间", "添加时间"} {
				byDue := index == 0
				option := ui.Button(c.KeyInt(index), uiText(label)).Ghost().Small().PadX(8).Disabled(blocked)
				if form.sortByDue == byDue {
					option.Secondary()
				}
				if option.Clicked() {
					form.sortByDue = byDue
				}
			}
		})
	})
}

type todoXStageEdit struct {
	id       int64
	name     ui.Field
	open     bool
	deleting bool
}

func (m *editorApp) todoXStageSettings(c ui.C, form *todoXPreferencesForm, stages []todo.Stage, blocked bool) {
	ui.Column(c).FillWidth().MinHeight(0).Shrink(1).Pad(10).Gap(6).Radius(10).Border(1, m.theme.Border).Background(m.theme.Card).Children(func() {
		ui.Wrap(c.Part("description"), uiText("阶段用于看板分栏，以及任务的开始和推进。")).FillWidth().FontSize(12).Muted()
		list := &form.stageList
		list.Key = func(index int) int { return int(stages[index].ID) }
		list.Reorder = nil
		if !blocked && len(stages) > 1 {
			list.Reorder = func(rows []int, to int) {
				if len(rows) != 1 {
					return
				}
				from := rows[0]
				if from < to {
					to--
				}
				if from != to {
					updated := slices.Delete(slices.Clone(stages), from, from+1)
					m.saveTodoXStages(form, slices.Insert(updated, to, stages[from]), nil)
				}
			}
		}
		m.todoXSettingsList(c.Part("list"), list, len(stages), "阶段名称", func(item ui.ListRow) {
			stage, row := stages[item.Index], item.C
			ui.Icon(row.Part("icon"), todoXStepsIcon).Size(14, 14).Color(m.theme.MutedForeground)
			ui.Text(row.Part("name"), uiText(stage.Name)).FontSize(13).Grow(1).MinWidth(0).Ellipsis()
			if todoXSettingsIconButton(row.Part("edit"), "编辑阶段", modelEditIcon, blocked).Clicked() {
				edit := &todoXStageEdit{id: stage.ID, open: true}
				edit.name.SetText(stage.Name)
				form.stageEdit = edit
			}
			if todoXSettingsIconButton(row.Part("remove"), "移除阶段", storageClearIcon, blocked || len(stages) < 2).Clicked() {
				form.stageEdit = &todoXStageEdit{id: stage.ID, open: true, deleting: true}
			}
			m.todoXSettingsGrip(row.Part("grip"), list, item.Index, uiText(stage.Name))
		})
	})
	edit := form.stageEdit
	if edit == nil {
		return
	}
	label := "编辑阶段"
	if edit.id == 0 {
		label = "添加阶段"
	}
	if edit.deleting {
		label = "移除阶段？"
	}
	submitted := false
	if ui.ModalWith(c.Part("stage-edit"), &edit.open, uiText(label), ui.ModalSpec{Width: 350}, func() {
		if form.problem != "" {
			ui.Wrap(c.Part("error"), uiText(form.problem)).FillWidth().Color(m.theme.Danger)
		}
		if edit.deleting {
			ui.Wrap(c, uiText("该阶段的任务将移到首个保留阶段。")).FillWidth()
			return
		}
		field := ui.TextField(c.Part("name"), &edit.name, uiText("阶段名称"), uiText("阶段名称")).FillWidth().AutoFocus().Disabled(blocked)
		submitted = field.Submitted()
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Small().Clicked() {
			edit.open = false
			form.problem = ""
		}
		var save ui.Box
		name := strings.TrimSpace(edit.name.Text())
		if edit.deleting {
			save = ui.Button(c.Part("confirm"), uiText("确认删除")).Destructive().Small().Disabled(blocked || len(stages) < 2)
		} else {
			save = ui.Button(c.Part("save"), uiText("保存")).Small().Disabled(blocked || name == "")
		}
		if save.Clicked() || (submitted && !blocked && name != "") {
			updated := slices.Clone(stages)
			if edit.id == 0 {
				updated = append(updated, todo.Stage{Name: name})
			} else if index := slices.IndexFunc(stages, func(stage todo.Stage) bool { return stage.ID == edit.id }); index >= 0 {
				if edit.deleting {
					updated = slices.Delete(updated, index, index+1)
				} else {
					updated[index].Name = name
				}
			}
			c.After(func() { m.saveTodoXStages(form, updated, edit) })
		}
	}) || !edit.open {
		form.stageEdit = nil
	}
}

func (m *editorApp) saveTodoXStages(form *todoXPreferencesForm, stages []todo.Stage, edit *todoXStageEdit) {
	form.problem = ""
	m.submitTodoX(func(_ context.Context, store *todo.Store) error {
		return store.SaveStages(stages)
	}, func(err error) {
		if err != nil {
			form.problem = err.Error()
			return
		}
		if edit != nil {
			edit.open = false
		}
	})
}

func (m *editorApp) todoXReminderSettings(c ui.C, form *todoXPreferencesForm, blocked bool) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Column(c.Part("duration")).FillWidth().Pad(10).Gap(6).Radius(9).Border(1, m.theme.Border).Children(func() {
			ui.Text(c, uiText("提醒与专注")).Bold()
			ui.Wrap(c, uiText("设置专注计时和稍后提醒的默认时长。")).FillWidth().FontSize(12).Muted()
			ui.Grid(c.Part("minutes"), 143).FillWidth().Gap(8).Children(func() {
				m.todoXNumberField(c.Part("focus"), "专注分钟数", &form.focus, 1, 720, blocked)
				m.todoXNumberField(c.Part("snooze"), "稍后提醒分钟数", &form.snooze, 10, 180, blocked)
			})
		})
		ui.Column(c.Part("quiet")).FillWidth().Pad(10).Gap(8).Radius(9).Border(1, m.theme.Border).Children(func() {
			ui.Row(c.Part("toggle")).FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.Column(c.Part("description")).Grow(1).Gap(4).Children(func() {
					ui.Text(c, uiText("免打扰")).Bold()
					ui.Wrap(c, uiText("在指定时段暂停提醒。")).FillWidth().Muted().FontSize(12)
				})
				ui.Switch(c.Part("enabled"), &form.quietEnabled, "").Label(uiText("免打扰")).Disabled(blocked)
			})
			if !form.quietEnabled {
				return
			}
			ui.Grid(c.Part("times"), 217).FillWidth().Gap(8).Children(func() {
				for _, entry := range []struct {
					key, label string
					clock      *todoXClock
				}{
					{"start", "免打扰开始", &form.quietStart},
					{"end", "免打扰结束", &form.quietEnd},
				} {
					ui.Column(c.Part(entry.key)).FillWidth().Gap(4).Children(func() {
						ui.Text(c, uiText(entry.label)).Muted().FontSize(12)
						m.todoXClockPicker(c.Part("clock"), entry.label, entry.clock, blocked)
					})
				}
			})
		})
	})
}

func (m *editorApp) saveTodoXPreferences(form *todoXPreferencesForm, section string) {
	settings := m.todoWorkbench().current.settings
	form.problem = ""
	switch section {
	case todoXSettingsGeneral:
		settings.SortByDue = form.sortByDue
	case todoXSettingsReminders:
		focus, errFocus := strconv.Atoi(strings.TrimSpace(form.focus.Text()))
		snooze, errSnooze := strconv.Atoi(strings.TrimSpace(form.snooze.Text()))
		if errFocus != nil || focus < 1 || focus > 720 || errSnooze != nil || snooze < 10 || snooze > 180 {
			form.problem = "专注 1–720 分钟，稍后提醒 10–180 分钟。"
			return
		}
		settings.FocusMinutes, settings.SnoozeMinutes = focus, snooze
		settings.QuietStart, settings.QuietEnd = "", ""
		if form.quietEnabled {
			settings.QuietStart, settings.QuietEnd = form.quietStart.String(), form.quietEnd.String()
		}
	case settingsStorage:
		keep, err := strconv.Atoi(strings.TrimSpace(form.backupKeep.Text()))
		if err != nil || keep < todoXMinBackupKeep || keep > todoXMaxBackupKeep {
			form.problem = "保留 1–99 份备份。"
			return
		}
		settings.BackupKeep, settings.AutoBackup = keep, form.autoBackup
	}
	m.submitTodoX(func(_ context.Context, store *todo.Store) error {
		return store.SaveSettings(settings)
	}, func(err error) {
		if err != nil {
			form.problem = err.Error()
			return
		}
		m.status = uiText("已保存设置")
		if m.desktop != nil {
			m.desktop.syncTodoXDesktop()
		}
	})
}

func (m *editorApp) todoXStorageDetails(form *todoXPreferencesForm, compact bool) {
	var details todo.StorageDetails
	m.submitTodoX(func(ctx context.Context, store *todo.Store) (err error) {
		if compact {
			if err = store.CompactStorage(ctx); err != nil {
				return err
			}
		}
		details, err = store.StorageDetails()
		return err
	}, func(err error) {
		if err == nil {
			form.storage = &details
		}
	})
}
