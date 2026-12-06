package editor

import (
	"context"
	"errors"
	"fmt"
	"image"
	"path/filepath"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const defaultBackgroundTransparency = 85

type workbenchBackgroundPreferences struct {
	Path         string `json:"path"`
	Transparency int    `json:"transparency"`
}

func (p workbenchBackgroundPreferences) normalized() workbenchBackgroundPreferences {
	if !filepath.IsAbs(p.Path) {
		return workbenchBackgroundPreferences{}
	}
	p.Transparency = min(100, max(0, p.Transparency))
	return p
}

type workbenchBackground struct {
	preferences workbenchBackgroundPreferences
	selected    string
	loaded      string
	problem     string
	bitmap      gfx.Bitmap
	load        *ui.EffectState[*imageDocument, string]
}

func (m *editorApp) updateWorkbenchBackground(c ui.C) {
	background := &m.workbenchBackground
	path := background.preferences.Path
	if background.selected != "" {
		path = background.selected
	}
	if path == "" {
		background.loaded, background.bitmap, background.load = "", gfx.Bitmap{}, nil
		return
	}
	if background.selected == "" && background.loaded == path {
		return
	}
	if background.load == nil {
		background.load = ui.NewEffectKeyed(func(_ context.Context, path string) (*imageDocument, error) {
			return readImageAtSize(path, image.Pt(2560, 2560))
		})
	}
	ui.Effect(c, background.load, path)
	picture, err, ready := background.load.Take()
	if !ready {
		return
	}
	selected := background.selected != ""
	background.selected, background.load = "", nil
	if err != nil {
		background.problem = uiText("无法读取背景图片：") + err.Error()
		if !selected {
			background.loaded, background.bitmap = path, gfx.Bitmap{}
		}
		return
	}
	background.problem = ""
	if !selected {
		background.loaded, background.bitmap = path, picture.bitmap
		return
	}
	preferences, err := m.applicationPreferences()
	if err != nil {
		m.appSettings.problem = uiText("无法读取设置：") + err.Error()
		return
	}
	if preferences.WorkbenchBackground.Path == "" {
		preferences.WorkbenchBackground.Transparency = defaultBackgroundTransparency
	}
	preferences.WorkbenchBackground.Path = path
	if m.persistApplicationSettings(preferences) {
		background.loaded, background.bitmap = path, picture.bitmap
		m.appSettings.backgroundTransparency = ui.SliderState{}
	}
}

func (m *editorApp) chooseWorkbenchBackground() {
	paths, err := app.OpenFiles(app.OpenFileOptions{Title: uiText("选择图片"), Filters: []app.FileFilter{
		{Name: uiText("图片"), Pattern: imageFilePatterns},
	}})
	if err != nil && !errors.Is(err, app.ErrCanceled) {
		m.workbenchBackground.problem = uiText("无法读取背景图片：") + err.Error()
	}
	if err == nil && len(paths) > 0 {
		m.workbenchBackground.selected, m.workbenchBackground.problem = paths[0], ""
	}
	m.invalidator.Invalidate()
}

func (m *editorApp) workbenchBackgroundSettings(c ui.C) {
	background := &m.workbenchBackground
	settings := &m.appSettings
	draft := &settings.draft.WorkbenchBackground
	description := uiText("选择用于整个窗口内容区的本地背景图片。")
	if draft.Path != "" {
		description = filepath.Base(draft.Path)
	}
	if background.selected != "" || draft.Path != "" && background.loaded != draft.Path {
		description = uiText("正在加载背景图片…")
	}
	m.applicationSetting(c.Part("image"), uiText("背景图片"), description, func() {
		if ui.Button(c.Part("choose"), uiText("选择图片")).Secondary().Height(34).Shrink(0).Clicked() {
			c.After(m.chooseWorkbenchBackground)
		}
		if (draft.Path != "" || background.selected != "") &&
			ui.Button(c.Part("remove"), uiText("移除图片")).Ghost().Height(34).Shrink(0).Clicked() {
			c.After(func() {
				background.selected, background.problem = "", ""
				*draft = workbenchBackgroundPreferences{}
				m.saveApplicationSettings()
			})
		}
	})
	if background.problem != "" {
		ui.Wrap(c.Part("image-error"), background.problem).FillWidth().Color(m.theme.Danger).FontSize(12)
	}
	if draft.Path == "" {
		return
	}
	label := uiText("背景图透明度")
	m.applicationSetting(c.Part("image-transparency"), label, uiText("100% 时完全隐藏背景图。"), func() {
		slider := &settings.backgroundTransparency
		if slider.ID.IsZero() {
			slider.Value = float32(draft.Transparency)
		}
		changed := ui.Slider(c.Part("percent"), slider).Range(0, 100).Step(1).Width(138).Height(25).Label(label).Changed()
		if changed {
			draft.Transparency = int(slider.Value)
		}
		ui.Text(c.Part("value"), fmt.Sprintf("%d%%", draft.Transparency)).FontSize(12).Width(36)
		ui.Slot(c.Part("preview")).Size(86, 44).Shrink(0).Background(m.theme.Background).Draw(func(d *ui.DrawContext) {
			paintWorkbenchBackground(d, background.bitmap, m.theme.Background, draft.Transparency)
		})
		if slider.Dragging() || draft.Transparency == settings.original.WorkbenchBackground.Transparency {
			return
		}
		if !changed {
			c.After(m.saveApplicationSettings)
		} else if m.post != nil {
			m.post(m.saveApplicationSettings)
		} else {
			m.saveApplicationSettings()
		}
	})
}

func (m *editorApp) drawWorkbenchBackground(box ui.Box) {
	background := &m.workbenchBackground
	transparency := m.workbenchBackgroundTransparency()
	if transparency >= 100 {
		return
	}
	box.Draw(func(d *ui.DrawContext) {
		paintWorkbenchBackground(d, background.bitmap, m.theme.Card, transparency)
	})
}

func (m *editorApp) workbenchBackgroundTransparency() int {
	background := &m.workbenchBackground
	if background.bitmap.Width == 0 || background.loaded != background.preferences.Path {
		return 100
	}
	if m.appSettings.open && m.appSettings.backgroundTransparency.Dragging() {
		return m.appSettings.draft.WorkbenchBackground.Transparency
	}
	return background.preferences.Transparency
}

func (m *editorApp) wallpaperSurface(color gfx.Color) gfx.Color {
	if m.workbenchBackgroundTransparency() < 100 {
		color.Alpha *= .24
	}
	return color
}

func paintWorkbenchBackground(d *ui.DrawContext, bitmap gfx.Bitmap, base gfx.Color, transparency int) {
	if bitmap.Width == 0 || bitmap.Height == 0 || transparency >= 100 || d.Rect.Width <= 0 || d.Rect.Height <= 0 {
		return
	}
	width, height := float32(bitmap.Width), float32(bitmap.Height)
	scale := max(d.Rect.Width/width, d.Rect.Height/height)
	cropWidth, cropHeight := d.Rect.Width/scale, d.Rect.Height/scale
	d.Canvas.DrawBitmapRegion(bitmap, gfx.Rect{X: (width - cropWidth) / 2, Y: (height - cropHeight) / 2,
		Width: cropWidth, Height: cropHeight}, d.Rect)
	if transparency > 0 {
		d.Canvas.Fill(d.Rect, base.WithAlpha(float32(transparency)/100))
	}
}
