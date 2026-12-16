package editor

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/Yuands9/editorx/internal/doccomponents"
	"github.com/Yuands9/editorx/internal/plugins"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const emptyPluginBoard = `{"type":"excalidraw","version":2,"elements":[],"appState":{},"files":{}}`
const maxPluginBoardBytes = 24 << 20

// Upstream Excalidraw app icon: https://github.com/excalidraw/excalidraw/blob/master/public/favicon-32x32.png
//
//go:embed assets/excalidraw-favicon.png
var excalidrawLogoPNG []byte

var excalidrawLogo = sync.OnceValue(func() gfx.Bitmap {
	return applicationIconBitmap(loadApplicationIcon(excalidrawLogoPNG))
})

var openPluginBoards sync.Map

type pluginBoard struct {
	path           string
	assets         fs.FS
	view           *app.WebView
	server         *http.Server
	ready          bool
	returnToCenter bool
	issue          string
	notice         string
	flush          func()
	timer          *time.Timer
}

func (m *editorApp) defaultPluginBoardPath() string {
	return filepath.Join(m.dataDirectory, "plugins", "data", "excalidraw.excalidraw")
}

func (m *editorApp) openPluginBoard(path string) {
	if !m.drawingPluginEnabled() {
		return
	}
	if path == "" {
		if m.dataDirectory == "" {
			m.fail(errors.New(uiText("尚未设置应用数据目录")))
			return
		}
		path = m.defaultPluginBoardPath()
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		m.fail(err)
		return
	}
	path = absolute
	returnToCenter := m.pluginCenterOpen()
	if returnToCenter {
		m.plugins.problem, m.plugins.notice = "", ""
	}
	if board := m.pluginBoard; board != nil {
		if editorPathsEqual(board.path, path) {
			board.returnToCenter = board.returnToCenter || returnToCenter
			board.notice = ""
			m.closeCtool()
			m.closeSettings()
			return
		}
		m.flushPluginBoard(func() {
			m.closePluginBoard()
			m.openPluginBoard(path)
			if m.pluginBoard != nil && board.returnToCenter {
				m.pluginBoard.returnToCenter = true
			}
		})
		return
	}
	assets, err := m.viewerAssets(doccomponents.Excalidraw)
	if err != nil {
		if externalDocumentComponents {
			m.requestDocumentComponent(doccomponents.Excalidraw, err, func() { m.openPluginBoard(path) }, func() {})
		} else {
			m.fail(err)
		}
		return
	}
	assets, err = fs.Sub(assets, doccomponents.Excalidraw)
	if err != nil {
		m.fail(err)
		return
	}
	key := editorPathKey(path)
	if _, owned := openPluginBoards.LoadOrStore(key, true); owned {
		m.status = uiText("这个白板已在另一个 EditorX 窗口打开")
		if returnToCenter {
			m.plugins.problem = m.status
		}
		return
	}
	m.closeCtool()
	m.closeSettings()
	m.pluginBoard = &pluginBoard{path: path, assets: assets, returnToCenter: returnToCenter}
	m.mountPluginBoard()
	m.invalidator.Invalidate()
}

func (m *editorApp) mountPluginBoard() {
	board := m.pluginBoard
	if board == nil || board.view != nil || !m.webReady || board.issue != "" {
		return
	}
	if _, err := os.Stat(board.path); err == nil {
		data, readErr := plugins.ReadFile(board.path, maxPluginBoardBytes)
		if readErr != nil || !validPluginScene(data) {
			board.issue = uiText("无法读取 Excalidraw 白板或文件超过 24 MB")
			return
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		board.issue = err.Error()
		return
	}
	assets := board.assets
	server, address, err := serveLocalDocument(assets, func(w http.ResponseWriter, r *http.Request, path string) bool {
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data: blob:; connect-src 'self'; worker-src 'self' blob:; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if path == "" && r.Method == http.MethodGet {
			serveEditorPage(w, r, assets, "index.html")
			return true
		}
		if path != "scene.json" {
			return false
		}
		switch r.Method {
		case http.MethodGet:
			data, err := plugins.ReadFile(board.path, maxPluginBoardBytes)
			if errors.Is(err, os.ErrNotExist) {
				data, err = []byte(emptyPluginBoard), nil
			}
			if err != nil || !validPluginScene(data) {
				http.Error(w, "Invalid drawing", http.StatusUnprocessableEntity)
				return true
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(data)
		case http.MethodPut:
			if !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
				w.WriteHeader(http.StatusUnsupportedMediaType)
				return true
			}
			data, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxPluginBoardBytes))
			if err != nil || !validPluginScene(data) {
				http.Error(w, "Invalid drawing", http.StatusUnprocessableEntity)
				return true
			}
			if err = writePluginScene(board.path, data); err != nil {
				http.Error(w, "Could not save drawing", http.StatusInternalServerError)
				return true
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
		return true
	})
	if err != nil {
		board.issue = err.Error()
		return
	}
	board.server = server
	theme := "light"
	if !m.light {
		theme = "dark"
	}
	options := url.Values{"lang": {string(m.displayLanguage())}, "theme": {theme}}
	location := address + "?" + options.Encode()
	board.view, err = m.webHost.Open(app.WebViewConfig{
		URL: location, Ephemeral: true, BridgeMainFrameOnly: true,
		Navigate: func(nav app.WebNavigation) bool { return nav.URL == location },
		OnMessage: func(raw string) {
			if m.pluginBoard != board {
				return
			}
			switch raw {
			case "ready":
				if !board.ready && !editorPathsEqual(board.path, m.defaultPluginBoardPath()) {
					m.rememberPath(board.path, false)
				}
				board.ready = true
			case "load-failed":
				board.issue = uiText("无法打开已保存的白板")
			case "saved", "save-failed":
				if board.timer != nil {
					board.timer.Stop()
					board.timer = nil
				}
				after := board.flush
				board.flush = nil
				if raw == "save-failed" {
					m.status = uiText("白板保存失败")
				} else if after != nil {
					after()
				}
			}
			if detail, ok := strings.CutPrefix(raw, "error:"); ok && !board.ready {
				board.issue = uiText("白板初始化失败") + " · " + detail
			}
			m.invalidator.Invalidate()
		},
	})
	if err != nil {
		_ = server.Close()
		board.server = nil
		board.issue = err.Error()
	}
}

func validPluginScene(data []byte) bool {
	var scene struct {
		Type     string            `json:"type"`
		Elements []json.RawMessage `json:"elements"`
	}
	return json.Unmarshal(data, &scene) == nil && scene.Type == "excalidraw" && scene.Elements != nil
}

func writePluginScene(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return writeFileAtomically(path, func(w io.Writer) error { _, err := w.Write(data); return err })
}

func (m *editorApp) flushPluginBoard(after func()) {
	board := m.pluginBoard
	if board == nil || board.view == nil || !board.ready {
		after()
		return
	}
	if board.flush != nil {
		return
	}
	board.flush = after
	board.view.Eval("window.editorxCloseBoard?.()")
	if m.post != nil {
		board.timer = time.AfterFunc(8*time.Second, func() {
			m.post(func() {
				if m.pluginBoard != board || board.flush == nil {
					return
				}
				board.flush, board.timer = nil, nil
				m.status = uiText("白板保存超时，请重试")
				m.invalidator.Invalidate()
			})
		})
	}
}

func (m *editorApp) closePluginBoard() {
	board := m.pluginBoard
	if board == nil {
		return
	}
	m.pluginBoard = nil
	if board.timer != nil {
		board.timer.Stop()
	}
	if board.view != nil {
		board.view.Close()
	}
	if board.server != nil {
		_ = board.server.Close()
	}
	openPluginBoards.Delete(editorPathKey(board.path))
	m.invalidator.Invalidate()
}

func (m *editorApp) leavePluginBoard() {
	board := m.pluginBoard
	if board == nil {
		return
	}
	m.flushPluginBoard(func() {
		m.closePluginBoard()
		if board.returnToCenter {
			m.openPluginCenter()
		}
	})
}

func (m *editorApp) pluginBoardView(c ui.C, blocked bool) {
	board := m.pluginBoard
	if board == nil {
		return
	}
	ui.Column(c).Grow(1).FillHeight().MinWidth(0).MinHeight(0).Background(m.theme.Background).Pad(8).Gap(6).Children(func() {
		ui.Row(c.Part("header")).FillWidth().Height(34).Gap(6).Items(ui.Center).Children(func() {
			ui.Image(c.Part("icon"), excalidrawLogo()).Size(18, 18).Shrink(0)
			ui.Text(c, "Excalidraw").Bold()
			ui.Text(c, filepath.Base(board.path)).Grow(1).MinWidth(0).Ellipsis()
			disabled := blocked || board.flush != nil
			if ui.Button(c.Part("open"), uiText("打开白板文件…")).Icon(folderOpenIcon).Ghost().Disabled(disabled).Clicked() {
				c.After(m.openPluginBoardFile)
			}
			if ui.Button(c.Part("copy"), uiText("另存白板…")).Icon(saveIcon).Ghost().Disabled(disabled || !board.ready).Clicked() {
				c.After(func() { m.flushPluginBoard(func() { m.copyPluginBoard(board.path) }) })
			}
			label, icon := "关闭白板", closeIcon
			if board.returnToCenter {
				label, icon = "返回插件中心", chevronLeftIcon
			}
			if ui.Button(c.Part("close"), uiText(label)).Icon(icon).Ghost().Disabled(disabled).Clicked() {
				c.After(m.leavePluginBoard)
			}
		})
		if board.notice != "" {
			m.pluginFeedback(c.Part("notice"), board.notice, false, blocked, func() { board.notice = "" })
		}
		switch {
		case board.issue != "":
			ui.Wrap(c.Part("error"), board.issue).FillWidth().Color(m.theme.Danger)
		case board.view != nil:
			ui.Slot(c.Part("canvas")).FillWidth().Grow(1).MinHeight(0).NativeView(board.view.ID())
		default:
			ui.Text(c.Part("loading"), uiText("正在打开白板…"))
		}
	})
}

func (m *editorApp) openPluginBoardFile() {
	paths, err := app.OpenFiles(app.OpenFileOptions{Title: uiText("打开白板文件…"), Filters: []app.FileFilter{{Name: "Excalidraw", Pattern: "*.excalidraw"}}})
	if m.handlePluginPickerResult(err, len(paths) == 0, "已取消打开白板文件", "无法打开文件选择窗口：%w") {
		return
	}
	m.openPluginBoard(paths[0])
}

func (m *editorApp) copyPluginBoard(path string) {
	data, err := plugins.ReadFile(path, maxPluginBoardBytes)
	if errors.Is(err, os.ErrNotExist) {
		data, err = []byte(emptyPluginBoard), nil
	}
	if err != nil {
		m.fail(err)
		return
	}
	target, err := app.SaveFile(app.SaveFileOptions{Title: uiText("另存白板…"), SuggestedName: filepath.Base(path), DefaultExtension: "excalidraw", Filters: []app.FileFilter{{Name: "Excalidraw", Pattern: "*.excalidraw"}}})
	if m.handlePluginPickerResult(err, target == "", "已取消另存白板", "无法打开保存窗口：%w") {
		return
	}
	if err = writePluginScene(target, data); err != nil {
		m.fail(err)
		return
	}
	m.status = fmt.Sprintf(uiText("已保存 %s"), filepath.Base(target))
	if board := m.pluginBoard; board != nil {
		board.notice = m.status
	}
}
