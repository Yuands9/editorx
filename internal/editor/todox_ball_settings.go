package editor

import (
	"fmt"
	"time"

	tododesktop "github.com/Yuands9/editorx/internal/todox/desktop"
	"github.com/Yuands9/editorx/internal/todox/todo"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const todoXBasicBallStyles = 2

var todoXBallCollapseIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound,
	Commands: []gfx.PathCommand{gfx.MoveTo(7, 14), gfx.LineTo(12, 9), gfx.LineTo(17, 14)},
}

var todoXBallMaterials = [...]struct{ key, label string }{
	{"classic", "经典"}, {"pearl", "月白"},
	{"white-satin", "白帆"}, {"ice-mist", "冰雾"}, {"folded-ear", "猫猫"},
	{"jelly-ghost", "果冻"}, {"layered-mochi", "夹心麻薯"}, {"ceramic-key", "青瓷键"},
}

var todoXBallEyes = [...]struct{ key, label string }{
	{"a", "A 豆眼"}, {"b", "B 弧线眼"}, {"c", "C 星屑眼"}, {"d", "D 像素眼"},
}

type todoXBallSettingsState struct {
	showMore      bool
	opacity       ui.SliderState
	opacityEdited bool
	preview       todoXBallAppearanceSample
	light         bool
	images        map[tododesktop.BallAppearance]gfx.Bitmap
}

type floatingBallPreferences struct {
	Visible    *bool                  `json:"visible,omitempty"`
	Material   string                 `json:"material,omitempty"`
	Eyes       string                 `json:"eyes,omitempty"`
	Opacity    int                    `json:"opacity,omitempty"`
	AutoHide   *bool                  `json:"autoHide,omitempty"`
	Animations *bool                  `json:"animations,omitempty"`
	Placement  *tododesktop.Placement `json:"placement,omitempty"`
	Hover      floatingBallHover      `json:"hover,omitempty"`
	Click      floatingBallPage       `json:"click,omitempty"`
}

func (preferences applicationPreferences) floatingBallEnabled() bool {
	if visible := preferences.FloatingBall.Visible; visible != nil {
		return *visible
	}
	return preferences.TodoXEnabled && preferences.TodoXFloatingBall
}

func (options floatingBallPreferences) applyTo(snapshot *todoXSnapshot) todo.Settings {
	settings := todo.DefaultSettings()
	if snapshot != nil {
		settings = snapshot.settings
	}
	if options.Material != "" {
		settings.BallMaterial = options.Material
	}
	if options.Eyes != "" {
		settings.BallEyes = options.Eyes
	}
	if options.Opacity > 0 {
		settings.BallOpacity = min(options.Opacity, 100)
	}
	if options.AutoHide != nil {
		settings.BallAutoHide = *options.AutoHide
	}
	if options.Animations != nil {
		settings.BallAnimations = *options.Animations
	}
	return settings
}

type todoXBallAppearanceSample struct {
	look    tododesktop.BallAppearance
	light   bool
	bitmap  gfx.Bitmap
	input   ui.Handlers
	pointer gfx.Point
	entered time.Time
	left    time.Time
	motion  tododesktop.BallScaleMotion
}

func (m *editorApp) leaveFloatingBallSettings() {
	if m.appSettings.section != settingsTodoXBall {
		return
	}
	state := &m.appSettings.floatingBall
	if state.opacityEdited && m.desktop != nil {
		if ball := m.desktop.todoDesktop.ball; ball != nil {
			options := m.desktop.preferences.FloatingBall
			ball.SetDockOptions(todoXBallDockOptions(options.applyTo(m.todoWorkbench().current)))
		}
	}
	state.opacity = ui.SliderState{}
	state.opacityEdited = false
	state.preview.entered, state.preview.left = time.Time{}, time.Time{}
	state.preview.motion = tododesktop.BallScaleMotion{}
}

func (m *editorApp) floatingBallSettings(c ui.C) {
	preferences := m.appSettings.draft
	options := preferences.FloatingBall
	settings := options.applyTo(m.todoWorkbench().current)
	state := &m.appSettings.floatingBall
	visible := preferences.floatingBallEnabled()
	if m.applicationSettingSwitch(c.Part("visible"), uiText("显示桌面浮球"),
		uiText("在桌面显示 EditorX 浮球。"), &visible) {
		c.After(func() {
			options.Visible = &visible
			m.saveFloatingBallPreferences(options)
		})
	}
	m.applicationSetting(c.Part("hover"), uiText("悬停时显示"), uiText("鼠标移到浮球上时显示的预览。"), func() {
		hover := options.hoverMode()
		if ui.Select(c.Part("hover-choice"), &hover, floatingBallHoverModes[:], floatingBallHoverLabel).
			Label(uiText("悬停时显示")).Width(184).MinWidth(0).Height(34).Changed() {
			c.After(func() {
				options.Hover = hover
				m.saveFloatingBallPreferences(options)
			})
		}
	})
	m.applicationSetting(c.Part("click"), uiText("单击时打开"), uiText("选择浮球面板打开后显示的页面。"), func() {
		page := options.clickPage()
		if ui.Select(c.Part("click-choice"), &page, floatingBallClickPages[:], floatingBallPageLabel).
			Label(uiText("单击时打开")).Width(184).MinWidth(0).Height(34).Changed() {
			c.After(func() {
				options.Click = page
				m.saveFloatingBallPreferences(options)
			})
		}
	})
	m.applicationSetting(c.Part("open-actions"), uiText("双击与拖放"), uiText("双击按默认打开模式启动 EditorX。将文件或文件夹拖到浮球上可直接打开。"), func() {})
	m.applicationSetting(c.Part("position"), uiText("浮球位置"), uiText("移到当前屏幕右侧，并恢复到 100% 不透明。"), func() {
		if ui.Button(c.Part("recover"), uiText("找回浮球")).Secondary().Height(34).Shrink(0).Clicked() {
			c.After(func() { m.recoverFloatingBall(options) })
		}
	})
	m.todoXBallAppearancePicker(c.Part("appearance"), state, settings, options)
	m.applicationSetting(c.Part("opacity"), uiText("浮球透明度"), uiText("1% 最淡，100% 完全显示。"), func() {
		slider := &state.opacity
		if !state.opacityEdited && !slider.Dragging() && slider.ID.IsZero() {
			slider.Value = float32(settings.BallOpacity)
		}
		ui.Row(c.Part("value")).Gap(8).Items(ui.Center).Shrink(0).Children(func() {
			changed := ui.Slider(c.Part("slider"), slider).Range(1, 100).Step(1).Width(124).Height(25).
				Label(uiText("浮球透明度")).Changed()
			if changed {
				state.opacityEdited = true
				if m.desktop != nil && m.desktop.todoDesktop.ball != nil {
					dock := todoXBallDockOptions(settings)
					dock.Opacity = int(slider.Value)
					m.desktop.todoDesktop.ball.SetDockOptions(dock)
				}
			}
			if !state.opacityEdited && !slider.Dragging() {
				slider.Value = float32(settings.BallOpacity)
			}
			ui.Text(c.Part("percent"), fmt.Sprintf("%d%%", int(slider.Value))).FontSize(12).Muted().Width(36)
			if !state.opacityEdited || slider.Dragging() {
				return
			}
			state.opacityEdited = false
			if int(slider.Value) == settings.BallOpacity {
				return
			}
			next := options
			next.Opacity = int(slider.Value)
			save := func() {
				m.saveFloatingBallPreferences(next)
			}
			if c.Canvas().Delivering() {
				c.After(save)
			} else if m.post != nil {
				m.post(save)
			} else {
				save()
			}
		})
	})
	m.applicationSetting(c.Part("auto-hide"), uiText("贴边自动隐藏"), uiText("收起后保留一条细标记，鼠标移到标记即可唤出。"), func() {
		hide := settings.BallAutoHide
		if ui.Switch(c.Part("toggle"), &hide, "").Label(uiText("贴边自动隐藏")).Changed() {
			next := options
			next.AutoHide = &hide
			c.After(func() { m.saveFloatingBallPreferences(next) })
		}
	})
	m.applicationSetting(c.Part("animation"), uiText("浮球动画"), uiText("控制桌面浮球和外观预览的动画效果。"), func() {
		animate := settings.BallAnimations
		if ui.Switch(c.Part("toggle"), &animate, "").Label(uiText("浮球动画")).Changed() {
			next := options
			next.Animations = &animate
			c.After(func() { m.saveFloatingBallPreferences(next) })
		}
	})
}

func (m *editorApp) saveFloatingBallPreferences(options floatingBallPreferences) bool {
	preferences, err := m.allApplicationPreferences()
	if err != nil {
		m.appSettings.problem = err.Error()
		return false
	}
	// Position changes come from the native ball while the settings page is open.
	options.Placement = preferences.FloatingBall.Placement
	preferences.FloatingBall = options
	return m.persistAllApplicationSettings(preferences)
}

func (m *editorApp) recoverFloatingBall(options floatingBallPreferences) {
	visible := true
	options.Visible, options.Opacity = &visible, 100
	if !m.saveFloatingBallPreferences(options) || m.desktop == nil {
		return
	}
	if ball := m.desktop.todoDesktop.ball; ball != nil {
		m.desktop.closeTodoXPreview()
		ball.ResetPosition()
	} else {
		m.appSettings.problem = m.desktop.todoDesktop.problem
	}
}

func (m *editorApp) todoXBallAppearancePicker(c ui.C, state *todoXBallSettingsState, settings todo.Settings, options floatingBallPreferences) {
	material, eyes := settings.BallAppearanceKeys()
	current := tododesktop.ParseBallAppearance(material, eyes)
	if state.light != m.light || state.images == nil {
		state.light, state.images = m.light, make(map[tododesktop.BallAppearance]gfx.Bitmap)
	}
	m.workbenchFrame(ui.Column(c).FillWidth().PadX(14).PadY(10).Gap(8), 12).
		Background(m.theme.Card.WithAlpha(.36)).Children(func() {
		ui.Text(c.Part("title"), uiText("浮球外观")).FontSize(14).Bold()
		ui.Wrap(c.Part("hint"), uiText("选择外形和眼睛，悬停预览视线跟随和完成动画。")).FillWidth().FontSize(12).Muted()
		state.preview.draw(c.Part("sample"), current, m.light, settings.BallAnimations, m.theme.Card)
		ui.Row(c.Part("material-heading")).FillWidth().Items(ui.Center).Children(func() {
			ui.Text(c.Part("label"), uiText("外形")).Grow(1).FontSize(12).Muted()
			label, icon := "查看更多", chevronDownIcon
			if state.showMore {
				label, icon = "收起", todoXBallCollapseIcon
			}
			if ui.Button(c.Part("more-styles"), uiText(label)).Icon(icon).Ghost().Height(25).PadX(6).FontSize(12).Clicked() {
				state.showMore = !state.showMore
			}
		})
		choose := func(c ui.C, material, eyes, label string) {
			look := tododesktop.ParseBallAppearance(material, eyes)
			if m.todoXBallAppearanceChoice(c, state, label, look, look == current, false) {
				next := options
				currentMaterial, currentEyes := settings.BallAppearanceKeys()
				if material != currentMaterial {
					next.Material = material
				}
				if eyes != currentEyes {
					next.Eyes = eyes
				}
				c.After(func() { m.saveFloatingBallPreferences(next) })
			}
		}
		ui.Row(c.Part("materials")).FillWidth().Gap(6).Children(func() {
			for _, option := range todoXBallMaterials[:todoXBasicBallStyles] {
				choose(c.Key(option.key), option.key, eyes, option.label)
			}
		})
		if state.showMore {
			ui.Grid(c.Part("more-materials"), 96).FillWidth().Gap(6).Children(func() {
				for _, option := range todoXBallMaterials[todoXBasicBallStyles:] {
					choose(c.Key(option.key), option.key, eyes, option.label)
				}
			})
		}
		ui.Text(c.Part("eyes-heading"), uiText("眼睛")).FontSize(12).Muted()
		ui.Row(c.Part("eyes")).FillWidth().Gap(6).Children(func() {
			for _, option := range todoXBallEyes {
				choose(c.Key(option.key), material, option.key, option.label)
			}
		})
	})
}

func (m *editorApp) todoXBallAppearanceChoice(c ui.C, state *todoXBallSettingsState, label string, look tododesktop.BallAppearance, selected, blocked bool) bool {
	bitmap, found := state.images[look]
	if !found {
		const size = 64
		bitmap = todoXBallBitmap(size, tododesktop.BallPreview(size, state.light, look))
		state.images[look] = bitmap
	}
	fill, border := m.theme.Card, m.workbenchEdge()
	if selected {
		fill, border = m.theme.Secondary, m.theme.Ring
	}
	option := ui.Column(c).Grow(1).MinWidth(0).Height(70).Center().Gap(2).Radius(9).
		Border(1, border).Background(fill).Hover(ui.Look{}.Background(m.theme.Hover)).
		HitWith(ui.ID(c), uiText(label), gfx.HitOptions{Role: gfx.RoleButton, Selected: selected, Disabled: blocked})
	option.Children(func() {
		ui.Image(c.Part("thumb"), bitmap).Size(44, 44)
		ui.Text(c.Part("label"), uiText(label)).FontSize(12).TextCenter().MinWidth(0).Ellipsis()
	})
	return option.Clicked() && !selected && !blocked
}

func (sample *todoXBallAppearanceSample) draw(c ui.C, look tododesktop.BallAppearance, light, animate bool, background gfx.Color) {
	const pixels = 176
	if sample.bitmap.Width == 0 || sample.look != look || sample.light != light {
		sample.look, sample.light = look, light
		sample.bitmap = todoXBallBitmap(pixels, tododesktop.BallPreview(pixels, light, look))
	}
	if sample.input.Pointer == nil {
		sample.input.Pointer = func(event gfx.PointerEvent) gfx.EventResult {
			if event.Kind == gfx.PointerMove {
				sample.pointer = gfx.Point{X: event.X, Y: event.Y}
				return gfx.EventResult{Repaint: true, PreferLatestFrame: true}
			}
			return gfx.EventResult{}
		}
	}
	ui.Control(c, uiText("浮球搭配预览"), &sample.input).FillWidth().Height(120).Radius(10).Background(background).
		Draw(func(d *ui.DrawContext) {
			const size = 108
			rect := gfx.Rect{X: d.Rect.X + (d.Rect.Width-size)/2, Y: d.Rect.Y + (d.Rect.Height-size)/2, Width: size, Height: size}
			bitmap := sample.bitmap
			if !animate {
				sample.entered, sample.left = time.Time{}, time.Time{}
				sample.motion = tododesktop.BallScaleMotion{}
				d.Canvas.DrawBitmap(bitmap, rect)
				return
			}
			now := time.Now()
			if d.State.Hovered && (sample.entered.IsZero() || !sample.left.IsZero()) {
				sample.entered, sample.left = now, time.Time{}
				sample.motion.Set(now, 1)
			} else if !d.State.Hovered && !sample.entered.IsZero() && sample.left.IsZero() {
				sample.left = now
				sample.motion.Set(now, 0)
			}
			if !sample.left.IsZero() && now.Sub(sample.left) >= tododesktop.BallScaleDuration {
				sample.entered, sample.left = time.Time{}, time.Time{}
			}
			if !sample.entered.IsZero() {
				elapsed := now.Sub(sample.entered)
				x := float64(2*(sample.pointer.X-rect.X)/rect.Width - 1)
				y := float64(2*(sample.pointer.Y-rect.Y)/rect.Height - 1)
				bitmap = todoXBallBitmap(pixels, tododesktop.BallMotionPreview(pixels, light, look, x, y, elapsed, sample.motion.Value(now)))
				switch {
				case !sample.left.IsZero() || elapsed < tododesktop.BallScaleDuration:
					d.Canvas.RequestFrame()
				case elapsed < tododesktop.BallPreviewFollowTime:
					d.Canvas.RequestFrameIn(tododesktop.BallPreviewFollowTime - elapsed)
				case elapsed < tododesktop.BallPreviewDuration:
					d.Canvas.RequestFrame()
				}
			}
			d.Canvas.DrawBitmap(bitmap, rect)
		})
}

func todoXBallBitmap(size int, pixels []byte) gfx.Bitmap {
	return gfx.Bitmap{Pix: pixels, Width: size, Height: size, Stride: size * 4}
}
