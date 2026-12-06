package editor

import (
	"runtime"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const editorTitlebarHeight = 28
const editorWindowEdge = 3
const supportsWindowBackdrop = runtime.GOOS == "windows" || runtime.GOOS == "darwin"

func (m *editorApp) newWindowPage() *ui.Page {
	// The shell paints the workspace over the native window material.
	return ui.NewPage(ui.PageConfig{
		View: m.windowPage, Background: &gfx.Color{}, Theme: &m.theme,
		Styles: &editorControlStyles, Appearance: app.SystemAppearance,
	})
}

func (m *editorApp) windowControlsStyle() app.WindowControlsStyle {
	return app.WindowControlsStyle{
		Foreground: m.theme.Foreground,
		Minimize:   m.menuText("最小化"), Maximize: m.menuText("最大化"),
		Restore: m.menuText("还原窗口"), CloseName: m.menuText("关闭窗口"),
	}
}

func (m *editorApp) windowPage(c ui.C) {
	if !supportsWindowBackdrop || m.nativeWindow.Fullscreen() {
		m.page(c)
		return
	}
	title := applicationName
	if m.ide != nil {
		title = applicationIDEName
	}
	leading, trailing := app.TitlebarInsets()
	// Keep the client area and its controls in place when only the frame material changes.
	ui.Column(c.Part("window-frame")).Fill().PadBottom(editorWindowEdge).PadX(editorWindowEdge).Draw(m.drawWindowFrame).Children(func() {
		titlebar := ui.Row(c.Part("titlebar")).FillWidth().Height(editorTitlebarHeight).Shrink(0).
			PadLeft(8).PadRight(trailing).Gap(5).Items(ui.Center).MovesWindow()
		if runtime.GOOS == "darwin" {
			titlebar = titlebar.PadX(leading).Justify(ui.Center)
		}
		titlebar.Children(func() {
			if runtime.GOOS == "windows" {
				ui.Image(c.Part("window-icon"), editorLogo(m.light)).Size(16, 16).Shrink(0)
			}
			ui.Text(c.Part("window-title"), title).FontSize(12).Ellipsis()
		})
		ui.Stack(c.Part("window-content")).FillWidth().Grow(1).MinHeight(0).Children(func() {
			m.page(c)
		})
	})
}

func (m *editorApp) drawWindowFrame(d *ui.DrawContext) {
	tint := m.workbenchShell()
	r := d.Rect
	titleHeight := min(r.Height, editorTitlebarHeight)
	d.Canvas.Fill(gfx.Rect{X: r.X, Y: r.Y, Width: r.Width, Height: titleHeight}, tint)
	edgeHeight := max(0, r.Height-titleHeight-editorWindowEdge)
	d.Canvas.Fill(gfx.Rect{X: r.X, Y: r.Y + titleHeight, Width: editorWindowEdge, Height: edgeHeight}, tint)
	d.Canvas.Fill(gfx.Rect{X: r.X + r.Width - editorWindowEdge, Y: r.Y + titleHeight, Width: editorWindowEdge, Height: edgeHeight}, tint)
	d.Canvas.Fill(gfx.Rect{X: r.X, Y: r.Y + titleHeight + edgeHeight, Width: r.Width, Height: min(r.Height-titleHeight, editorWindowEdge)}, tint)
}
