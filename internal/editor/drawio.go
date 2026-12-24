package editor

import (
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Yuands9/editorx/internal/doccomponents"
	"github.com/Yuands9/editorx/internal/plugins"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

const drawioPreviewKind = "Draw.io"
const maxDrawioFileBytes = 24 << 20

type drawioPreview struct {
	assets       *http.Server
	startTimeout *time.Timer
	requested    bool
}

func (d *drawioPreview) close() {
	if d.startTimeout != nil {
		d.startTimeout.Stop()
		d.startTimeout = nil
	}
	if d.assets != nil {
		_ = d.assets.Close()
		d.assets = nil
	}
}

func readDrawioDocument(path string) (document, error) {
	data, err := plugins.ReadFile(path, maxDrawioFileBytes)
	if err != nil {
		return document{}, err
	}
	doc, err := decodeDocument(path, data)
	if err == nil && strings.TrimSpace(doc.saved) != "" && !validDrawioXML(doc.saved) {
		return document{}, errors.New(uiText("无法读取 draw.io 图表。"))
	}
	return doc, err
}

func validDrawioXML(value string) bool {
	if len(value) > maxDrawioFileBytes {
		return false
	}
	decoder := xml.NewDecoder(strings.NewReader(value))
	// Document decoding has already converted the XML to UTF-8.
	decoder.CharsetReader = func(_ string, reader io.Reader) (io.Reader, error) { return reader, nil }
	depth, foundRoot := 0, false
	for {
		token, err := decoder.Token()
		if err != nil {
			return err == io.EOF && foundRoot && depth == 0
		}
		switch node := token.(type) {
		case xml.StartElement:
			if depth == 0 {
				if foundRoot || node.Name.Local != "mxfile" && node.Name.Local != "mxGraphModel" {
					return false
				}
				foundRoot = true
			}
			depth++
		case xml.EndElement:
			depth--
		case xml.Directive:
			return false
		case xml.CharData:
			if depth == 0 && strings.TrimSpace(string(node)) != "" {
				return false
			}
		}
	}
}

func (m *editorApp) openDrawioPreview(tab *editorTab) {
	preview := tab.preview
	drawing := preview.drawio
	archive, err := m.documentComponent(doccomponents.Drawio)
	if err != nil {
		if drawing.requested || m.documentComponentDownload != nil {
			return
		}
		drawing.requested = true
		m.requestDocumentComponent(doccomponents.Drawio, err, func() {
			drawing.requested = false
			if m.active == tab && tab.preview == preview {
				m.openDocumentPreview(tab)
			}
		}, func() { preview.issue = uiText("下载 draw.io 组件后即可编辑图表。") })
		return
	}
	if !m.webReady {
		return
	}
	assetServer, assetURL, err := serveLocalDocument(archive, func(w http.ResponseWriter, r *http.Request, path string) bool {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self' 'unsafe-inline' 'wasm-unsafe-eval'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data:; connect-src 'self'; worker-src blob:; base-uri 'none'; form-action 'none'; frame-ancestors http://127.0.0.1:*")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if path == "index.html" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			serveEditorPage(w, r, archive, path)
			return true
		}
		return false
	})
	if err != nil {
		preview.issue = err.Error()
		return
	}
	drawing.assets = assetServer
	origin, _ := url.Parse(assetURL)
	frameOrigin := origin.Scheme + "://" + origin.Host
	lang := "zh"
	if m.displayLanguage() == menuEnglish {
		lang = "en"
	}
	dark := "1"
	if m.light {
		dark = "0"
	}
	frameURL := assetURL + "index.html?embed=1&proto=json&offline=1&stealth=1&plugins=0&noExitBtn=1&gapi=0&od=0&db=0&gh=0&gl=0&tr=0&lang=" + lang + "&dark=" + dark
	hostServer, hostURL, err := serveLocalDocument(nil, func(w http.ResponseWriter, r *http.Request, path string) bool {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'unsafe-inline'; frame-src "+frameOrigin+"; base-uri 'none'; frame-ancestors 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		switch path {
		case "editorx-drawio.html", "editorx-drawio.js":
			if path == "editorx-drawio.js" {
				w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
			}
			data, err := archive.Asset(path)
			if err != nil {
				http.NotFound(w, r)
				return true
			}
			if path == "editorx-drawio.html" {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
			}
			_, _ = w.Write(data)
			return true
		default:
			return false
		}
	})
	if err != nil {
		drawing.close()
		preview.issue = err.Error()
		return
	}
	preview.server = hostServer
	location := hostURL + "editorx-drawio.html?" + url.Values{"editor": {frameURL}}.Encode()
	preview.view, err = m.webHost.Open(app.WebViewConfig{
		URL: location, Ephemeral: true, BridgeMainFrameOnly: true,
		Navigate: func(nav app.WebNavigation) bool {
			page, _, _ := strings.Cut(nav.URL, "#")
			if nav.MainFrame {
				return page == location
			}
			return page == frameURL || page == "about:blank"
		},
		OnMessage: func(raw string) {
			if tab.preview == preview && preview.view != nil {
				m.handleDrawioMessage(tab, raw)
			}
		},
	})
	if err != nil {
		preview.close()
		preview.issue = err.Error()
		return
	}
	if m.post != nil {
		drawing.startTimeout = time.AfterFunc(20*time.Second, func() {
			m.post(func() {
				if tab.preview == preview && preview.view != nil && !preview.ready {
					preview.close()
					preview.issue = uiText("draw.io 图表初始化超时，请重试。")
					m.invalidator.Invalidate()
				}
			})
		})
	}
}

func (m *editorApp) handleDrawioMessage(tab *editorTab, raw string) {
	var message struct{ Event, XML string }
	if len(raw) > 6*maxDrawioFileBytes || json.Unmarshal([]byte(raw), &message) != nil {
		return
	}
	preview := tab.preview
	switch message.Event {
	case "init":
		if preview.view != nil && !preview.ready {
			load, _ := json.Marshal(struct{ XML, Title string }{tab.source.text.CommittedString(), tab.title()})
			preview.view.Eval("window.editorxDrawio.load(" + string(load) + ")")
		}
	case "load":
		preview.ready = true
		if preview.drawio.startTimeout != nil {
			preview.drawio.startTimeout.Stop()
			preview.drawio.startTimeout = nil
		}
	case "autosave", "save":
		if !preview.ready {
			return
		}
		if !validDrawioXML(message.XML) {
			m.fail(errors.New(uiText("draw.io 返回的图表无效或超过大小限制。")))
			return
		}
		if message.XML != tab.source.text.CommittedString() {
			tab.source.setResult(message.XML)
			tab.projectPreview = false
		}
		if message.Event == "save" {
			m.saveTextTabWithCallback(tab, false, func(saved bool) {
				if saved && preview.view != nil && !tab.modified() {
					preview.view.Eval("window.editorxDrawio.saved()")
				}
			})
		}
	}
	m.invalidator.Invalidate()
}

func (m *editorApp) drawioPreviewView(c ui.C, tab *editorTab, blocked bool) {
	preview := tab.preview
	if preview.issue != "" {
		ui.Wrap(c.Part("error"), preview.issue).FillWidth().Pad(16).Color(m.theme.Danger)
		if ui.Button(c.Part("retry"), uiText("重试打开文档")).MarginX(16).Disabled(blocked).Clicked() {
			c.After(func() {
				preview.issue, preview.drawio.requested = "", false
				m.openDocumentPreview(tab)
			})
		}
		return
	}
	if preview.view == nil {
		if !blocked && m.documentComponentDownload == nil {
			c.After(func() { m.openDocumentPreview(tab) })
		}
		ui.Text(c.Part("loading"), uiText("正在打开 draw.io 图表…")).Pad(16).Muted()
		return
	}
	ui.Row(c.Part("header")).FillWidth().PadX(12).Height(36).Gap(10).Items(ui.Center).Children(func() {
		ui.Text(c, "draw.io").Bold()
		ui.Text(c, tab.title()).Grow(1).MinWidth(0).Ellipsis()
		if ui.Button(c, uiText("保存")).Icon(saveIcon).Secondary().Height(28).Disabled(blocked || !preview.ready || tab.savingText != nil).Clicked() {
			c.After(func() { preview.view.Eval("window.editorxDrawio.save()") })
		}
	})
	if !blocked {
		ui.Slot(c.Part("diagram")).FillWidth().Grow(1).MinHeight(0).NativeView(preview.view.ID())
	}
}
