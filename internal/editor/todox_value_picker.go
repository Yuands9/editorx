package editor

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type todoXClock struct {
	hour, minute int
}

func (clock todoXClock) String() string {
	return fmt.Sprintf("%02d:%02d", clock.hour, clock.minute)
}

var todoXClockValues = func() [60]int {
	var values [60]int
	for index := range values {
		values[index] = index
	}
	return values
}()

func (m *editorApp) todoXStepperButton(c ui.C, name string, delta int, blocked bool, adjust func(int)) {
	icon, label := plusIcon, fmt.Sprintf(uiText("增加%s"), name)
	if delta < 0 {
		icon, label = minusIcon, fmt.Sprintf(uiText("减少%s"), name)
	}
	handlers := &ui.Handlers{Role: gfx.RoleButton, Scroll: func(event gfx.ScrollEvent) gfx.EventResult {
		if blocked || event.DeltaY == 0 {
			return gfx.EventResult{}
		}
		direction := 1
		if event.DeltaY > 0 {
			direction = -1
		}
		adjust(direction)
		return gfx.EventResult{Handled: true, Repaint: true}
	}}
	button := ui.Control(c, label, handlers).Size(25, 30).Shrink(0).Radius(7).Background(m.theme.Card).
		Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Ring(1, m.theme.Ring)).Disabled(blocked).
		Tooltip(label).Draw(func(d *ui.DrawContext) {
		d.Canvas.DrawIcon(icon, gfx.Rect{X: d.Rect.X + (d.Rect.Width-14)/2, Y: d.Rect.Y + (d.Rect.Height-14)/2, Width: 14, Height: 14}, m.theme.Foreground)
	})
	if button.Clicked() {
		c.After(func() { adjust(delta) })
	}
}

func (m *editorApp) todoXNumberField(c ui.C, label string, field *ui.Field, low, high int, blocked bool) {
	name := uiText(label)
	adjust := func(delta int) {
		number, err := strconv.Atoi(strings.TrimSpace(field.Text()))
		if err != nil {
			number = low
		} else {
			number = min(max(number, low), high) + delta
		}
		field.SetText(strconv.Itoa(min(max(number, low), high)))
	}
	ui.Column(c).FillWidth().Gap(4).Children(func() {
		ui.Text(c, name).Muted().FontSize(12)
		ui.Row(c.Part("number")).FillWidth().Gap(4).Items(ui.Center).Children(func() {
			m.todoXStepperButton(c.Part("minus"), name, -1, blocked, adjust)
			ui.TextField(c.Part("value"), field, name, "").Grow(1).MinWidth(0).Height(30).Disabled(blocked)
			m.todoXStepperButton(c.Part("plus"), name, 1, blocked, adjust)
		})
	})
}

func (m *editorApp) todoXClockPicker(c ui.C, name string, clock *todoXClock, blocked bool) {
	ui.Row(c).FillWidth().Gap(5).Items(ui.Center).Children(func() {
		m.todoXClockPart(c.Part("hour"), fmt.Sprintf(uiText("%s小时"), uiText(name)), &clock.hour, 24, blocked)
		ui.Text(c.Part("colon"), ":").Shrink(0).Muted()
		m.todoXClockPart(c.Part("minute"), fmt.Sprintf(uiText("%s分钟"), uiText(name)), &clock.minute, 60, blocked)
	})
}

func (m *editorApp) todoXClockPart(c ui.C, name string, value *int, count int, blocked bool) {
	adjust := func(delta int) { *value = (*value + delta + count) % count }
	ui.Row(c).Grow(1).MinWidth(0).Gap(3).Items(ui.Center).Children(func() {
		m.todoXStepperButton(c.Part("minus"), name, -1, blocked, adjust)
		ui.Select(c.Part("value"), value, todoXClockValues[:count], func(number int) string {
			return fmt.Sprintf("%02d", number)
		}).Label(name).Grow(1).MinWidth(38).Height(30).Disabled(blocked)
		m.todoXStepperButton(c.Part("plus"), name, 1, blocked, adjust)
	})
}
