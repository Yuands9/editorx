package editor

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/Yuands9/editorx/internal/todox/todo"
	"github.com/vivaui/viva/ui"
)

type todoXPreferencesForm struct {
	focus, snooze, quietStart, quietEnd ui.Field
	backupKeep                          ui.Field
	autoBackup                          string
	problem                             string
}

func newTodoXPreferences(settings todo.Settings) *todoXPreferencesForm {
	form := &todoXPreferencesForm{autoBackup: settings.AutoBackup}
	form.focus.SetText(strconv.Itoa(settings.FocusMinutes))
	form.snooze.SetText(strconv.Itoa(settings.SnoozeMinutes))
	form.quietStart.SetText(settings.QuietStart)
	form.quietEnd.SetText(settings.QuietEnd)
	form.backupKeep.SetText(strconv.Itoa(settings.BackupKeep))
	return form
}

func (m *editorApp) todoXPreferences(c ui.C, p *todoXPanel, blocked bool) {
	form := p.preferences
	ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
		if ui.Button(c, uiText("返回待办")).Icon(chevronLeftIcon).IconOnly().Ghost().Size(28, 28).Disabled(blocked).Clicked() {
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
			if ui.Button(c.Part("shortcuts"), uiText("设置快捷键…")).Icon(keyboardIcon).Ghost().Height(30).Disabled(blocked).Clicked() {
				c.After(m.showTodoXShortcutSettings)
			}
			for _, field := range []struct {
				key, name string
				value     *ui.Field
			}{
				{"focus", "专注分钟数", &form.focus}, {"snooze", "稍后提醒分钟数", &form.snooze},
				{"quiet-start", "免打扰开始 · HH:MM", &form.quietStart}, {"quiet-end", "免打扰结束 · HH:MM", &form.quietEnd},
				{"backup-keep", "保留备份数", &form.backupKeep},
			} {
				ui.Column(c.Part(field.key)).FillWidth().Gap(3).Children(func() {
					label := uiText(field.name)
					ui.Text(c, label).Muted().FontSize(12)
					ui.TextField(c, field.value, label, "").FillWidth().Height(30).Disabled(blocked)
				})
			}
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
			}).FillWidth().Height(30).Disabled(blocked)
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
	if errFocus != nil || focus < 1 || focus > 720 || errSnooze != nil || snooze < 10 || snooze > 180 || errKeep != nil || keep < 1 || keep > 99 {
		form.problem = "专注 1–720 分钟，稍后提醒 10–180 分钟，保留 1–99 份备份。"
		return
	}
	start, end := strings.TrimSpace(form.quietStart.Text()), strings.TrimSpace(form.quietEnd.Text())
	for _, value := range []string{start, end} {
		if value == "" {
			continue
		}
		if _, err := time.Parse("15:04", value); err != nil || len(value) != len("15:04") {
			form.problem = "免打扰时间格式为 HH:MM。"
			return
		}
	}
	if (start == "") != (end == "") {
		form.problem = "请填写免打扰的开始和结束时间。"
		return
	}
	settings := m.todoWorkbench().current.settings
	settings.FocusMinutes, settings.SnoozeMinutes, settings.BackupKeep = focus, snooze, keep
	settings.QuietStart, settings.QuietEnd, settings.AutoBackup = start, end, form.autoBackup
	form.problem = ""
	m.submitTodoX(func(_ context.Context, store *todo.Store) error { return store.SaveSettings(settings) }, func(err error) {
		if err == nil {
			p.preferences = nil
			if m.desktop != nil {
				m.desktop.syncTodoXDesktop()
			}
		}
	})
}
