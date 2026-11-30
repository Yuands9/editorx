package editor

import (
	"fmt"
	"strings"
	"time"

	"github.com/Yuands9/editorx/internal/todox/todo"
	"github.com/vivaui/viva/ui"
)

type todoXDatePicker struct {
	open, reminder bool
	month          time.Time
	day            string
	hour, minute   int
}

var todoXClockValues = func() [60]int {
	var values [60]int
	for index := range values {
		values[index] = index
	}
	return values
}()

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
		hour: date.Hour(), minute: date.Minute()}
}

func (m *editorApp) todoXDateField(c ui.C, form *todoXTaskForm, reminder, blocked bool) {
	label, hint, value, edited, button := "截止日期", "YYYY-MM-DD", &form.due, &form.dueEdited, "选择截止日期"
	if reminder {
		label, hint, value, edited, button = "提醒时间", "YYYY-MM-DD HH:MM", &form.reminder, &form.reminderEdited, "选择提醒时间"
	}
	ui.Row(c).FillWidth().Gap(5).Items(ui.Center).Children(func() {
		ui.Text(c.Part("label"), uiText(label)).Width(68).Shrink(0).Muted().FontSize(12)
		if ui.TextField(c.Part("value"), value, uiText(label), hint).Grow(1).MinWidth(0).Height(30).Disabled(blocked).Changed() {
			*edited = true
		}
		if ui.Button(c.Part("pick"), uiText(button)).Icon(todoXCalendarIcon).IconOnly().Ghost().Size(30, 30).Disabled(blocked).Clicked() {
			c.After(func() { form.datePicker = newTodoXDatePicker(value.Text(), reminder, time.Now()) })
		}
	})
}

func (m *editorApp) todoXDateDialog(c ui.C, form *todoXTaskForm) {
	picker := form.datePicker
	if picker == nil {
		return
	}
	title, value, edited := "选择截止日期", &form.due, &form.dueEdited
	if picker.reminder {
		title, value, edited = "选择提醒时间", &form.reminder, &form.reminderEdited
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
				format := func(value int) string { return fmt.Sprintf("%02d", value) }
				ui.Row(c.Part("time")).FillWidth().Items(ui.Center).Gap(6).Children(func() {
					ui.Select(c.Part("hour"), &picker.hour, todoXClockValues[:24], format).Label(uiText("小时")).Grow(1).Height(30)
					ui.Text(c, ":")
					ui.Select(c.Part("minute"), &picker.minute, todoXClockValues[:], format).Label(uiText("分钟")).Grow(1).Height(30)
				})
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
				date += fmt.Sprintf(" %02d:%02d", picker.hour, picker.minute)
			}
			c.After(func() { commit(date) })
		}
	}) {
		form.datePicker = nil
	}
}
