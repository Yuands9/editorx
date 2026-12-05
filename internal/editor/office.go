package editor

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Yuands9/editorx/internal/doccomponents"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

var errLegacyOfficeFormat = errors.New("请先用 Excel 将旧格式另存为 .xlsx 后打开")

type officeSession struct {
	Kind        string
	Original    []byte
	Snapshot    []byte `json:",omitempty"`
	Dirty       bool
	NativeTable bool `json:",omitempty"`
}
type officeDocument struct {
	componentDeferred bool

	grid             *workbookGrid
	state            officeSession
	workbook         func() (*officeWorkbook, error)
	view             *app.WebView
	server           *http.Server
	url              string
	ready            bool
	reclaimFailed    bool
	errorText        string
	pending          func(error)
	flushTimer       *time.Timer
	request          int
	revision         int
	mu               sync.Mutex
	received         []byte
	serverContent    []byte
	serverClosed     bool
	receivedRevision int
	post             func(func())
	invalidate       func()
}

func officeKind(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".xlsx":
		return "xlsx"
	}
	return ""
}
func readOffice(path string) (document, *officeDocument, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return document{}, nil, err
	}
	doc, office, err := decodeOffice(filepath.Base(path), officeKind(path), data)
	if err == nil {
		doc.path = path
	}
	return doc, office, err
}

func decodeOffice(name, kind string, data []byte) (document, *officeDocument, error) {
	office, err := restoreOffice(officeSession{Kind: kind, Original: data}, name)
	if err != nil {
		return document{}, nil, err
	}
	return document{diskHash: sha256.Sum256(data)}, office, nil
}
func restoreOffice(state officeSession, name string) (*officeDocument, error) {
	office := &officeDocument{state: state}
	// Retain opaque bytes from already saved Word drafts for export.
	if state.Kind == "docx" && state.Dirty {
		return office, nil
	}
	if state.Kind != "xlsx" {
		return nil, errUnsupportedWord
	}
	if _, err := zip.NewReader(bytes.NewReader(state.Original), int64(len(state.Original))); err != nil {
		return nil, fmt.Errorf(uiText("无法读取 XLSX 工作簿：%w"), err)
	}
	office.workbook = sync.OnceValues(func() (*officeWorkbook, error) {
		return readWorkbook(state.Original, name)
	})
	if state.NativeTable {
		office.startWorkbookGrid()
	}
	return office, nil
}
func (office *officeDocument) output() ([]byte, error) {
	if err := office.syncWorkbookGrid(); err != nil {
		return nil, err
	}
	if len(office.state.Snapshot) == 0 {
		return office.state.Original, nil
	}
	if office.state.Kind == "docx" {
		return office.state.Snapshot, nil
	}
	var current officeWorkbook
	if err := json.Unmarshal(office.state.Snapshot, &current); err != nil {
		return nil, err
	}
	baseline, err := office.workbook()
	if err != nil {
		return nil, err
	}
	return writeWorkbook(office.state.Original, baseline, &current)
}
func (office *officeDocument) serve(name string) error {
	assets, err := fs.Sub(officeAssets, officeAssetDirectory)
	if err != nil {
		return err
	}
	return office.serveWithAssets(name, assets)
}

func (office *officeDocument) serveWithAssets(name string, assets fs.FS) error {
	office.mu.Lock()
	office.serverContent, office.serverClosed = office.state.Snapshot, false
	office.mu.Unlock()
	info := struct {
		Name     string `json:"name"`
		Dirty    bool   `json:"dirty"`
		Revision int    `json:"revision"`
	}{Name: name, Dirty: office.state.Dirty}
	server, address, err := serveLocalDocument(assets, func(w http.ResponseWriter, r *http.Request, route string) bool {
		// All Office code and document resources stay on this loopback origin.
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self' 'unsafe-eval'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; font-src 'self' data: blob:; connect-src 'self' blob:; worker-src 'self' blob:; object-src 'none'; frame-ancestors 'none'")
		host := r.Host
		if route == "snapshot" {
			if r.Method != "POST" {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return true
			}
			if origin := r.Header.Get("Origin"); origin != "http://"+host {
				http.Error(w, "不允许跨站写入", http.StatusForbidden)
				return true
			}
			revision, e := strconv.Atoi(r.URL.Query().Get("revision"))
			if e != nil || revision < 0 {
				http.Error(w, "无效的文档版本", 400)
				return true
			}
			body, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 128<<20))
			if e != nil {
				http.Error(w, e.Error(), 400)
				return true
			}
			var book officeWorkbook
			e = json.Unmarshal(body, &book)
			if e == nil && (len(book.Sheets) == 0 || len(book.Order) == 0) {
				e = errors.New(uiText("工作簿内容为空"))
			}
			if e != nil {
				http.Error(w, e.Error(), 400)
				return true
			}
			office.mu.Lock()
			if office.serverClosed {
				office.mu.Unlock()
				http.Error(w, "文档已关闭", http.StatusServiceUnavailable)
				return true
			}
			if revision >= office.receivedRevision {
				office.received, office.receivedRevision = body, revision
				office.serverContent = body
			}
			office.mu.Unlock()
			w.WriteHeader(http.StatusNoContent)
			return true
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return true
		}
		if route == "" || route == "index.html" {
			serveEditorPage(w, r, assets, "xlsx.html")
			return true
		}
		if route == "info" {
			w.Header().Set("Content-Type", "application/json")
			metadata := info
			office.mu.Lock()
			metadata.Revision = office.receivedRevision
			office.mu.Unlock()
			json.NewEncoder(w).Encode(metadata)
			return true
		}
		if route == "document" {
			office.mu.Lock()
			current := office.serverContent
			office.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			if len(current) == 0 {
				book, err := office.workbook()
				if err != nil {
					http.Error(w, err.Error(), http.StatusUnprocessableEntity)
					return true
				}
				_ = json.NewEncoder(w).Encode(book)
				return true
			}
			_, _ = w.Write(current)
			return true
		}
		return false
	})
	if err != nil {
		return err
	}
	office.server, office.url = server, address
	return nil
}
func (office *officeDocument) setLightMode(light bool) {
	if office != nil && office.view != nil {
		office.view.Eval("window.office?.setTheme(" + strconv.FormatBool(light) + ")")
	}
}

func (m *editorApp) openOffice(t *editorTab) {
	office := t.office
	if !m.webReady || office == nil || office.view != nil || office.grid != nil || office.componentDeferred {
		return
	}
	if office.state.Kind != "xlsx" {
		return
	}
	if office.server == nil {
		assets, err := m.viewerAssets(doccomponents.Excel)
		if err != nil {
			if m.active == t && !m.interactionBlocked() {
				m.requestDocumentComponent(doccomponents.Excel, err, func() { m.openOffice(t) }, func() { office.componentDeferred = true })
			}
			return
		}
		if err := office.serveWithAssets(t.title(), assets); err != nil {
			office.errorText = err.Error()
			return
		}
	}
	office.post, office.invalidate = m.post, m.invalidator.Invalidate
	options := url.Values{"lang": {string(m.displayLanguage())}}
	if m.light {
		options.Set("theme", "light")
	}
	address := office.url + "?" + options.Encode()
	var view *app.WebView
	var err error
	view, err = m.webHost.Open(app.WebViewConfig{URL: address, Ephemeral: true, TopCornerRadius: 12, BridgeMainFrameOnly: true,
		LetterShortcut: m.openLinkWebShortcut,
		Navigate:       func(n app.WebNavigation) bool { return strings.HasPrefix(n.URL, office.url) },
		OnMessage: func(raw string) {
			if view == nil || office.view != view {
				return
			}
			defer m.invalidator.Invalidate()
			var message struct {
				Kind              string
				Message           string
				Request, Revision int
			}
			if json.Unmarshal([]byte(raw), &message) != nil {
				return
			}
			switch message.Kind {
			case "ready":
				office.ready = true
				office.setLightMode(m.light)
				office.view.Eval(previewLanguageJS(m.displayLanguage()))
				office.errorText = ""
				m.status = uiText("Office 编辑器已就绪")
			case "dirty":
				office.state.Dirty = true
				office.revision = message.Revision
			case "open":
				m.open()
			case "new":
				m.newDocument()
			case "new-window":
				if m.newWindow != nil {
					m.newWindow()
				}
			case "close":
				m.closeTab(t)
			case "next-tab", "previous-tab":
				step := 1
				if message.Kind == "previous-tab" {
					step = -1
				}
				m.stepTab(step)
			case "save":
				m.saveOfficeTab(t, false, nil)
			case "save-as":
				m.saveOfficeTab(t, true, nil)
			case "snapshot":
				office.acceptSnapshot()
				office.finishFlush(message.Request, nil)
			case "flushed":
				office.finishFlush(message.Request, nil)
			case "error":
				office.errorText = message.Message
				m.status = "Office：" + message.Message
				office.finishFlush(message.Request, errors.New(message.Message))
			}
		},
	})
	if err != nil {
		office.close()
		if runtime.GOOS == "darwin" {
			office.errorText = fmt.Sprintf(uiText("无法启动 Office 编辑器（WebKit）：%v"), err)
		} else {
			office.errorText = fmt.Sprintf(uiText("无法启动 Office 编辑器，请检查 WebView2：%v"), err)
		}
		return
	}
	office.reclaimFailed = false
	office.view = view
	m.invalidator.Invalidate()
}

// Snapshot buffers are immutable after publication. Replacing slice headers lets session
// writes and the loopback server share the same bytes.
func (office *officeDocument) acceptSnapshot() {
	office.mu.Lock()
	received := office.received
	office.mu.Unlock()
	if len(received) == 0 {
		return
	}
	office.state.Snapshot = received
}
func (office *officeDocument) finishFlush(request int, err error) {
	if request != office.request || office.pending == nil {
		return
	}
	if office.flushTimer != nil {
		office.flushTimer.Stop()
		office.flushTimer = nil
	}
	callback := office.pending
	office.pending = nil
	if office.view != nil {
		office.view.Eval("window.office.release()")
	}
	callback(err)
}
func (office *officeDocument) flush(done func(error)) {
	if office.pending != nil {
		done(errors.New(uiText("正在处理文档，请稍后再试")))
		return
	}
	if office.view == nil || !office.ready {
		done(nil)
		return
	}
	office.request++
	office.pending = done
	request := office.request
	if office.post != nil {
		post := office.post
		office.flushTimer = time.AfterFunc(30*time.Second, func() {
			post(func() {
				if office.request != request || office.pending == nil {
					return
				}
				office.finishFlush(request, errors.New(uiText("文档导出超时，原文件未修改，请重试")))
				office.invalidate()
			})
		})
	}
	office.view.Eval(fmt.Sprintf("window.office.flush(%d)", office.request))
}
func (m *editorApp) saveOfficeTab(t *editorTab, saveAs bool, done func(bool)) {
	m.saveOfficeTabWithVersion(t, saveAs, nil, done)
}

func (m *editorApp) saveOfficeTabWithVersion(t *editorTab, saveAs bool, overwrite *[32]byte, done func(bool)) {
	office := t.office
	if office.view != nil && !office.ready {
		m.fail(errors.New(uiText("文档尚未加载完成，请稍后再保存")))
		if done != nil {
			done(false)
		}
		return
	}
	office.flush(func(err error) {
		saved := false
		if done != nil {
			defer func() { done(saved) }()
		}
		if err != nil {
			m.fail(err)
			return
		}
		path := t.doc.path
		extension := "." + office.state.Kind
		if saveAs || !strings.EqualFold(filepath.Ext(path), extension) {
			suggested := t.title()
			if !strings.EqualFold(filepath.Ext(suggested), extension) {
				suggested = strings.TrimSuffix(suggested, filepath.Ext(suggested)) + "." + office.state.Kind
			}
			path, err = app.SaveFile(app.SaveFileOptions{Title: uiText("保存 ") + t.title(), SuggestedName: suggested, Filters: []app.FileFilter{{Name: strings.ToUpper(office.state.Kind) + uiText(" 文档"), Pattern: "*." + office.state.Kind}}})
			if errors.Is(err, app.ErrCanceled) {
				return
			}
			if err != nil {
				m.fail(err)
				return
			}
			if filepath.Ext(path) == "" {
				path += "." + office.state.Kind
			}
		}
		if !strings.EqualFold(filepath.Ext(path), extension) {
			m.fail(fmt.Errorf(uiText("请保存为 .%s 文件"), office.state.Kind))
			return
		}
		path, err = filepath.Abs(path)
		if err != nil {
			m.fail(err)
			return
		}
		if m.savePathInUse(t, path) {
			m.fail(errors.New(uiText("该文件已在另一个标签中打开，请使用其他文件名")))
			return
		}
		doc := t.doc
		if overwrite != nil {
			doc.diskHash = *overwrite
		}
		if err = saveOfficeFile(&doc, office, path, m.documentHistory()); err != nil {
			m.reportSaveError(t, path, err)
			return
		}
		t.doc = doc
		m.markDiskSaved(t)
		m.rememberPath(path, false)
		m.status = uiText("已保存 ") + filepath.Base(path)
		office.errorText = ""
		if office.view != nil {
			office.view.Eval(fmt.Sprintf("window.office.ack(%d)", office.revision))
		}
		saved = true
	})
}
func saveOfficeFile(doc *document, office *officeDocument, path string, history *localHistoryStore) error {
	original, err := doc.checkDisk(context.Background(), path)
	if err != nil {
		return err
	}
	data, err := office.output()
	if err != nil {
		return err
	}
	digest, err := writeDocumentBytes(path, data, original, history)
	if err != nil {
		return err
	}
	doc.path, doc.diskHash = path, digest
	office.state.Dirty = false
	if office.grid != nil {
		office.grid.saved = office.grid.revision
	}
	return nil
}
func (m *editorApp) reclaimOfficeView(tab *editorTab) bool {
	office := tab.office
	if office == nil || office.view == nil {
		return true
	}
	if office.pending != nil || office.state.Dirty && !office.ready {
		return false
	}
	if !office.ready {
		office.close()
		return true
	}
	// The renderer can have a committed edit whose dirty message is still queued.
	view := office.view
	office.flush(func(err error) {
		if m.windowClosed || m.active == tab || tab.office != office || office.view != view {
			return
		}
		office.reclaimFailed = err != nil
		if err == nil {
			office.close()
		}
		m.invalidator.Invalidate()
	})
	return true
}

func (office *officeDocument) close() {
	if office == nil {
		return
	}
	if office.flushTimer != nil {
		office.flushTimer.Stop()
		office.flushTimer = nil
	}
	office.pending = nil
	office.request++
	office.ready = false
	office.mu.Lock()
	office.serverClosed = true
	office.serverContent, office.received = nil, nil
	office.mu.Unlock()
	if office.view != nil {
		office.view.Close()
		office.view = nil
	}
	if office.server != nil {
		office.server.Close()
		office.server = nil
	}
}
func (m *editorApp) officeView(c ui.C, t *editorTab, blocked bool) {
	office := t.office
	if office.state.Kind == "xlsx" {
		if t.doc.path != "" && officeKind(t.doc.path) != "xlsx" {
			ui.Wrap(c.Part("workbook-extension"), uiText("内容为 XLSX 工作簿，保存时请选择 .xlsx 文件名。")).
				FillWidth().PadX(10).PadY(5).FontSize(12).Muted()
		}
		if office.grid == nil && (m.application == nil || office.errorText != "") && office.view == nil && !blocked {
			office.startWorkbookGrid()
		}
		if office.grid != nil {
			m.workbookGridView(c, t, blocked)
			return
		}
		ui.Row(c.Part("view-mode")).FillWidth().PadX(10).Height(37).Items(ui.Center).Children(func() {
			if ui.Button(c.Part("native"), uiText("原生表格")).Icon(tableViewIcon).Secondary().Height(29).Disabled(blocked || office.pending != nil).Clicked() {
				c.After(func() {
					office.flush(func(err error) {
						if err != nil {
							m.fail(err)
							return
						}
						office.close()
						office.startWorkbookGrid()
						m.invalidator.Invalidate()
					})
				})
			}
		})
	}
	if office.state.Kind != "xlsx" {
		ui.Wrap(c, errUnsupportedWord.Error()).FillWidth().Pad(24).Muted()
		if office.state.Dirty && ui.Button(c, uiText("另存草稿…")).MarginX(24).Disabled(blocked).Clicked() {
			c.After(func() { m.saveOfficeTab(t, true, nil) })
		}
		return
	}
	if office.componentDeferred && !blocked {
		if ui.Button(c, uiText("下载 Excel 编辑组件…")).MarginX(24).Clicked() {
			c.After(func() { office.componentDeferred = false; m.openOffice(t) })
		}
		return
	}
	if m.webReady && office.view == nil && office.errorText == "" && !blocked {
		c.After(func() { m.openOffice(t) })
	}
	if office.view != nil && !blocked {
		ui.Slot(c).FillWidth().Grow(1).NativeView(office.view.ID())
		return
	}
	message := "正在打开 " + strings.ToUpper(office.state.Kind) + " 编辑器…"
	if office.errorText != "" {
		message = office.errorText
	}
	if blocked {
		message = "请完成当前操作"
	}
	ui.Text(c, message).FillWidth().Pad(24).Muted()
	if office.view == nil && office.errorText != "" && ui.Button(c, uiText("重试打开文档")).MarginX(24).Clicked() {
		c.After(func() { office.errorText = ""; m.openOffice(t) })
	}
}
func (m *editorApp) flushOfficeTabs(index int, done func(error)) {
	for index < len(m.tabs) {
		tab := m.tabs[index]
		index++
		if tab.office != nil && tab.office.view != nil {
			tab.office.flush(func(err error) {
				if err != nil {
					done(fmt.Errorf(uiText("无法保存 %s 的会话：%w"), tab.title(), err))
					return
				}
				m.flushOfficeTabs(index, done)
			})
			return
		}
	}
	done(nil)
}
func (office *officeDocument) snapshotSession() *officeSession {
	if err := office.syncWorkbookGrid(); err != nil {
		office.errorText = err.Error()
	}
	state := office.state
	state.NativeTable = office.grid != nil
	// A session owns slice headers, not a mutable backing buffer. Updates replace the
	// entire validated export, so background serialization can safely share these bytes.
	return &state
}
