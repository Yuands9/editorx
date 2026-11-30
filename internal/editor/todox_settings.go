package editor

import (
	_ "embed"
	"sync"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	todoxGitHubRelease = "https://github.com/Yuands9/todox/releases/latest"
	todoxCNBRelease    = "https://cnb.cool/yuands9/todox/-/releases"
)

//go:embed assets/todox-dark.png
var darkTodoXIconPNG []byte

//go:embed assets/todox-light.png
var lightTodoXIconPNG []byte

var darkTodoXLogo = sync.OnceValue(func() gfx.Bitmap { return applicationIconBitmap(loadApplicationIcon(darkTodoXIconPNG)) })
var lightTodoXLogo = sync.OnceValue(func() gfx.Bitmap { return applicationIconBitmap(loadApplicationIcon(lightTodoXIconPNG)) })

func todoXLogo(light bool) gfx.Bitmap {
	if light {
		return lightTodoXLogo()
	}
	return darkTodoXLogo()
}

func (m *editorApp) todoXSettings(c ui.C) {
	ui.Row(c).FillWidth().PadX(14).PadY(10).Gap(12).Items(ui.Center).
		Radius(12).Border(1, m.theme.Border).Background(m.theme.Background).Children(func() {
		ui.Image(c.Part("logo"), todoXLogo(m.light)).Size(38, 38).Shrink(0)
		ui.Column(c.Part("name")).Grow(1).MinWidth(0).Gap(4).Children(func() {
			ui.Text(c, "TodoX").FontSize(14).Bold()
			ui.Wrap(c, uiText("Windows x64 便携待办工具，支持快速记录、提醒和专注计时。")).FillWidth().FontSize(12).Muted()
		})
		ui.Row(c.Part("actions")).Gap(6).Shrink(0).Items(ui.Center).Children(func() {
			if ui.Button(c.Part("open"), uiText("打开")).Height(30).Disabled(m.todoX.request != nil).Clicked() {
				c.After(func() { m.openTodoX("") })
			}
			m.todoXDownloadButton(c.Part("download"), &m.todoX.settingsDownloadMenu)
		})
	})
}

func (m *editorApp) todoXDownloadButton(c ui.C, open *bool) {
	button := ui.Button(c.Part("button"), uiText("下载")).Icon(chevronDownIcon).Ghost().Height(30)
	if button.Clicked() {
		*open = !*open
	}
	ui.Menu(c, button, open, func(menu *ui.MenuItems) {
		if menu.Item(uiText("GitHub 下载")).Clicked() {
			c.After(func() { m.openReleasePage(todoxGitHubRelease) })
		}
		if menu.Item(uiText("CNB 镜像")).Clicked() {
			c.After(func() { m.openReleasePage(todoxCNBRelease) })
		}
	})
}
