package editor

import (
	"strings"
	"time"

	"github.com/Yuands9/editorx/internal/todox/todo"
	"github.com/vivaui/viva/ui"
)

type todoXDatePicker struct {
	open, reminder bool
	month          time.Time
	day            string
	target         *ui.Field
	todoXClock
}

func newTodoXDatePicker(value string, reminder bool, now time.Time) *todoXDatePicker {
	layout := todo.DateLayout
	if reminder {
		layout = todo.TimestampLayout
	}
	date, err := time.ParseInLocation(layout, strings.TrimSpace(value), now.Location())
	if err != nil {
		date = now
	}
	return &todoXDatePicker{open: true, reminder: reminder, month: date, day: date.Format(todo.DateLayout),
		todoXClock: todoXClock{hour: date.Hour(), minute: date.Minute()}}
}

func (m *editorApp) todoXDateField(c ui.C, form *todoXTaskForm, reminderField *ui.Field, blocked bool) {
	reminder := reminderField != nil
	label, hint, value, edited, button := "截止日期", "YYYY-MM-DD", &form.due, &form.dueEdited, "选择截止日期"
	if reminder {
		label, hint, value, edited, button = "提醒时间", "YYYY-MM-DD HH:MM", reminderField, &form.reminderEdited, "选择提醒时间"
	}
	editing := form.task.ID != 0
	icon := todoXCalendarIcon
	if editing && reminder {
		icon = todoXClockIcon
	}
	row := func(at ui.C) {
		ui.Row(at).FillWidth().Gap(5).Items(ui.Center).Children(func() {
			if !editing {
				ui.Text(c.Part("label"), uiText(label)).Width(68).Shrink(0).Muted().FontSize(12)
			}
			if ui.TextField(c.Part("value"), value, uiText(label), hint).Grow(1).MinWidth(0).Height(30).Disabled(blocked).Changed() {
				*edited = true
			}
			if ui.Button(c.Part("pick"), uiText(button)).Icon(icon).IconOnly().Ghost().Size(30, 30).Disabled(blocked).Clicked() {
				c.After(func() {
					form.datePicker = newTodoXDatePicker(value.Text(), reminder, time.Now())
					form.datePicker.target = value
				})
			}
		})
	}
	if !editing {
		row(c)
		return
	}
	if !reminder {
		label = "交付日期"
	}
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Text(c.Part("label"), uiText(label)).Muted().FontSize(12)
		row(c.Part("input-row"))
	})
}

func (m *editorApp) todoXDateDialog(c ui.C, form *todoXTaskForm) {
	picker := form.datePicker
	if picker == nil {
		return
	}
	title, value, edited := "选择截止日期", &form.due, &form.dueEdited
	if picker.reminder {
		title, edited = "选择提醒时间", &form.reminderEdited
		value = &form.reminder
		if picker.target != nil {
			value = picker.target
		}
	}
	commit := func(date string) {
		value.SetText(date)
		*edited = true
		form.problem = ""
		form.datePicker = nil
	}
	if ui.ModalWith(c, &picker.open, uiText(title), ui.ModalSpec{Width: 350}, func() {
		ui.Column(c).FillWidth().Gap(9).Children(func() {
			todoXMonthGrid(c.Part("calendar"), picker.month, picker.day, nil, false,
				func(month time.Time) { picker.month = month },
				func(day string) { picker.day = day })
			ui.Row(c.Part("selection")).FillWidth().Items(ui.Center).Gap(5).Children(func() {
				ui.Text(c, picker.day).Muted().FontSize(12).Grow(1)
				if ui.Button(c.Part("today"), uiText("今天")).Ghost().Height(27).Clicked() {
					now := time.Now()
					picker.month, picker.day = now, now.Format(todo.DateLayout)
				}
			})
			if picker.reminder {
				m.todoXClockPicker(c.Part("time"), "提醒时间", &picker.todoXClock, false)
			}
		})
	}, func() {
		if ui.Button(c.Part("clear"), uiText("清除")).Ghost().Clicked() {
			c.After(func() { commit("") })
		}
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Clicked() {
			form.datePicker = nil
		}
		if ui.Button(c.Part("apply"), uiText("确定")).Clicked() {
			date := picker.day
			if picker.reminder {
				date += " " + picker.todoXClock.String()
			}
			c.After(func() { commit(date) })
		}
	}) {
		form.datePicker = nil
	}
}
