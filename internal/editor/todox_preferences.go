package editor

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Yuands9/editorx/internal/todox/todo"
	"github.com/vivaui/viva/ui"
)

const (
	todoXMinBackupKeep = 1
	todoXMaxBackupKeep = 99
)

type todoXPreferencesForm struct {
	sortByDue                 bool
	stages, originalStages    []todo.Stage
	focusNewStage             bool
	focus, snooze, backupKeep ui.Field
	quietStart, quietEnd      todoXClock
	quietEnabled              bool
	storage                   *todo.StorageDetails
	autoBackup                string
	problem                   string
}

func newTodoXPreferences(settings todo.Settings, stages []todo.Stage) *todoXPreferencesForm {
	form := &todoXPreferencesForm{
		autoBackup: settings.AutoBackup, sortByDue: settings.SortByDue,
		stages: slices.Clone(stages), originalStages: stages,
	}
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

func (m *editorApp) todoXPreferences(c ui.C, p *todoXPanel, blocked bool) {
	form := p.preferences
	ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
		if settingsBackButton(c.Part("back"), blocked).Clicked() {
			p.preferences = nil
		}
		ui.Text(c, uiText("待办设置")).Bold().Grow(1)
		if ui.Button(c, uiText("保存待办设置")).Height(30).Disabled(blocked).Clicked() {
			c.After(func() { m.saveTodoXPreferences(p, form) })
		}
	})
	if form.problem != "" {
		ui.Wrap(c, uiText(form.problem)).FillWidth().Color(m.theme.Danger).FontSize(12)
	}
	ui.Scroll(c.Part("preferences")).FillWidth().Grow(1).MinHeight(0).Scrollbars().Children(func() {
		ui.Column(c).FillWidth().Gap(8).PadRight(5).Children(func() {
			m.todoXSortSettings(c.Part("sort"), form, blocked)
			m.todoXStageSettings(c.Part("stages"), form, blocked)
			m.todoXReminderSettings(c.Part("reminders"), form, blocked)
			m.todoXNumberField(c.Part("backup-keep"), "保留备份数", &form.backupKeep, todoXMinBackupKeep, todoXMaxBackupKeep, blocked)
			ui.Text(c, uiText("自动备份")).Muted().FontSize(12)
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
			if ui.Button(c.Part("shortcuts"), uiText("设置快捷键…")).Icon(keyboardIcon).Ghost().Height(30).Disabled(blocked).Clicked() {
				c.After(m.showTodoXShortcutSettings)
			}
			ui.Row(c.Part("storage-actions")).FillWidth().Gap(4).Children(func() {
				label := "查看存储占用"
				if form.storage != nil {
					label = "刷新占用"
				}
				if ui.Button(c.Part("usage"), uiText(label)).Ghost().Small().Disabled(blocked).Clicked() {
					c.After(func() { m.todoXStorageDetails(form, false) })
				}
				if ui.Button(c.Part("compact"), uiText("压缩待办数据库")).Ghost().Small().Disabled(blocked || form.storage == nil || form.storage.Reclaimable == 0).Clicked() {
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
	})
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

func (m *editorApp) todoXStageSettings(c ui.C, form *todoXPreferencesForm, blocked bool) {
	ui.Column(c).FillWidth().Pad(10).Gap(6).Radius(9).Border(1, m.theme.Border).Children(func() {
		ui.Text(c, uiText("自定义进行中阶段")).Bold()
		ui.Wrap(c, uiText("阶段用于看板分栏，以及任务的开始和推进。")).FillWidth().FontSize(12).Muted()
		for index := range form.stages {
			stage := &form.stages[index]
			row := c.KeyInt(index)
			ui.Row(row).FillWidth().Gap(3).Items(ui.Center).Children(func() {
				field := ui.TextField(row.Part("name"), &stage.Name, uiText("阶段名称"), uiText("阶段名称")).
					Grow(1).MinWidth(0).Height(29).Disabled(blocked)
				if form.focusNewStage && index == len(form.stages)-1 {
					field.AutoFocus()
					form.focusNewStage = false
				}
				for _, direction := range []struct {
					label  string
					offset int
				}{{"上移", -1}, {"下移", 1}} {
					other := index + direction.offset
					if ui.Button(row.Key(direction.label), uiText(direction.label)).Ghost().Small().PadX(4).
						Disabled(blocked || other < 0 || other >= len(form.stages)).Clicked() {
						c.After(func() { form.stages[index], form.stages[other] = form.stages[other], form.stages[index] })
					}
				}
				if ui.Button(row.Part("remove"), uiText("移除")).Ghost().Small().PadX(4).
					Disabled(blocked || len(form.stages) < 2).Clicked() {
					c.After(func() { form.stages = slices.Delete(form.stages, index, index+1) })
				}
			})
		}
		if ui.Button(c.Part("add-stage"), uiText("添加阶段")).Icon(plusIcon).Secondary().Small().Disabled(blocked).Clicked() {
			c.After(func() {
				form.stages = append(form.stages, todo.Stage{})
				form.focusNewStage = true
			})
		}
	})
}

func (m *editorApp) todoXReminderSettings(c ui.C, form *todoXPreferencesForm, blocked bool) {
	ui.Column(c).FillWidth().Gap(8).Children(func() {
		ui.Column(c.Part("duration")).FillWidth().Pad(10).Gap(6).Radius(9).Border(1, m.theme.Border).Children(func() {
			ui.Text(c, uiText("提醒与专注")).Bold()
			ui.Wrap(c, uiText("点击加减按钮，或在按钮上滚动鼠标滚轮。")).FillWidth().FontSize(12).Muted()
			ui.Grid(c.Part("minutes"), 143).FillWidth().Gap(8).Children(func() {
				m.todoXNumberField(c.Part("focus"), "专注分钟数", &form.focus, 1, 720, blocked)
				m.todoXNumberField(c.Part("snooze"), "稍后提醒分钟数", &form.snooze, 10, 180, blocked)
			})
		})
		ui.Column(c.Part("quiet")).FillWidth().Pad(10).Gap(8).Radius(9).Border(1, m.theme.Border).Children(func() {
			ui.Row(c.Part("toggle")).FillWidth().Gap(6).Items(ui.Center).Children(func() {
				ui.Text(c, uiText("免打扰")).Bold().Grow(1)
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

func (m *editorApp) saveTodoXPreferences(p *todoXPanel, form *todoXPreferencesForm) {
	focusInput := strings.TrimSpace(form.focus.Text())
	snoozeInput := strings.TrimSpace(form.snooze.Text())
	keepInput := strings.TrimSpace(form.backupKeep.Text())
	focus, errFocus := strconv.Atoi(focusInput)
	snooze, errSnooze := strconv.Atoi(snoozeInput)
	keep, errKeep := strconv.Atoi(keepInput)
	if errFocus != nil || focus < 1 || focus > 720 || errSnooze != nil || snooze < 10 || snooze > 180 || errKeep != nil || keep < todoXMinBackupKeep || keep > todoXMaxBackupKeep {
		form.problem = "专注 1–720 分钟，稍后提醒 10–180 分钟，保留 1–99 份备份。"
		return
	}
	settings := m.todoWorkbench().current.settings
	settings.FocusMinutes, settings.SnoozeMinutes, settings.BackupKeep = focus, snooze, keep
	settings.QuietStart, settings.QuietEnd = "", ""
	if form.quietEnabled {
		settings.QuietStart, settings.QuietEnd = form.quietStart.String(), form.quietEnd.String()
	}
	settings.AutoBackup = form.autoBackup
	settings.SortByDue = form.sortByDue
	stages, originalStages := slices.Clone(form.stages), form.originalStages
	form.problem = ""
	m.submitTodoX(func(_ context.Context, store *todo.Store) error {
		if slices.Equal(stages, originalStages) {
			return store.SaveSettings(settings)
		}
		latest, err := store.Stages()
		if err != nil {
			return err
		}
		if !slices.Equal(latest, originalStages) {
			return errors.New("阶段已更新，请重新打开待办设置。")
		}
		return store.SaveConfiguration(settings, stages)
	}, func(err error) {
		if err == nil && p.preferences == form {
			p.preferences = nil
			if m.desktop != nil {
				m.desktop.syncTodoXDesktop()
			}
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
