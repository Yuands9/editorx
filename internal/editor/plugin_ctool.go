package editor

import (
	"io/fs"
	"net/http"
	"net/url"
	"strings"

	"github.com/Yuands9/editorx/internal/doccomponents"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

const builtinCtoolID = "editorx.ctool"
const ctoolPage = "tool.html"

type ctoolPanel struct {
	assets         fs.FS
	view           *app.WebView
	server         *http.Server
	issue          string
	returnToCenter bool
}

func (m *editorApp) openCtool() {
	fromCenter := m.pluginCenterOpen()
	if m.ctool != nil {
		m.ctool.returnToCenter = m.ctool.returnToCenter || fromCenter
		m.closeSettings()
		return
	}
	archive, err := m.documentComponent(doccomponents.Ctool)
	if err != nil {
		m.requestDocumentComponent(doccomponents.Ctool, err, m.openCtool, func() {})
		return
	}
	if _, err = archive.Asset(ctoolPage); err != nil {
		m.fail(err)
		return
	}
	m.closeSettings()
	m.ctool = &ctoolPanel{assets: archive, returnToCenter: fromCenter}
	m.mountCtool()
	m.invalidator.Invalidate()
}

func (m *editorApp) mountCtool() {
	panel := m.ctool
	if panel == nil || panel.view != nil || !m.webReady || panel.issue != "" {
		return
	}
	server, address, err := serveLocalDocument(panel.assets, func(w http.ResponseWriter, r *http.Request, path string) bool {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self' 'wasm-unsafe-eval'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; worker-src 'self' blob:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		return false
	})
	if err != nil {
		panel.issue = err.Error()
		return
	}
	location := address + ctoolPage
	local, _ := url.Parse(location)
	blobOrigin := "blob:" + local.Scheme + "://" + local.Host + "/"
	panel.view, err = m.webHost.Open(app.WebViewConfig{
		URL: location, Ephemeral: true, BridgeMainFrameOnly: true,
		Navigate: func(nav app.WebNavigation) bool {
			page, _, _ := strings.Cut(nav.URL, "#")
			return nav.MainFrame && page == location
		},
		Download: func(address string) bool { return strings.HasPrefix(address, blobOrigin) },
	})
	if err != nil {
		_ = server.Close()
		panel.issue = err.Error()
		return
	}
	panel.server = server
}

func (m *editorApp) closeCtool() {
	panel := m.ctool
	if panel == nil {
		return
	}
	m.ctool = nil
	if panel.view != nil {
		panel.view.Close()
	}
	if panel.server != nil {
		_ = panel.server.Close()
	}
	m.invalidator.Invalidate()
}

func (m *editorApp) ctoolView(c ui.C, blocked bool) {
	panel := m.ctool
	ui.Column(c).Grow(1).FillHeight().MinWidth(0).MinHeight(0).Background(m.theme.Background).Pad(8).Gap(6).Children(func() {
		ui.Row(c.Part("header")).FillWidth().Height(34).Gap(8).Items(ui.Center).Children(func() {
			ui.Text(c.Part("title"), "Ctool").Bold().Grow(1)
			label, icon := "关闭工具", closeIcon
			if panel.returnToCenter {
				label, icon = "返回插件中心", chevronLeftIcon
			}
			if ui.Button(c.Part("close"), uiText(label)).Icon(icon).Ghost().Disabled(blocked).Clicked() {
				c.After(func() {
					m.closeCtool()
					if panel.returnToCenter {
						m.openPluginCenter()
					}
				})
			}
		})
		switch {
		case panel.issue != "":
			ui.Wrap(c.Part("error"), panel.issue).FillWidth().Color(m.theme.Danger)
		case panel.view != nil:
			ui.Slot(c.Part("canvas")).FillWidth().Grow(1).MinWidth(0).MinHeight(0).NativeView(panel.view.ID())
		default:
			ui.Text(c.Part("loading"), uiText("正在打开 Ctool…"))
		}
	})
}
