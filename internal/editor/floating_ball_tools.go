package editor

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"time"

	tododesktop "github.com/Yuands9/editorx/internal/todox/desktop"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

type floatingBallHover string

const (
	ballHoverTodo     floatingBallHover = "todo"
	ballHoverRecent   floatingBallHover = "recent"
	ballHoverPinned   floatingBallHover = "pinned"
	ballHoverContinue floatingBallHover = "continue"
	ballHoverNone     floatingBallHover = "none"
	ballHoverDrop     floatingBallHover = "drop"
)

var floatingBallHoverModes = [...]floatingBallHover{ballHoverTodo, ballHoverRecent, ballHoverPinned, ballHoverContinue, ballHoverNone}

func (p floatingBallPreferences) hoverMode() floatingBallHover {
	if slices.Contains(floatingBallHoverModes[:], p.Hover) {
		return p.Hover
	}
	return ballHoverTodo
}

func floatingBallHoverLabel(mode floatingBallHover) string {
	switch mode {
	case ballHoverRecent:
		return uiText("最近文件和项目")
	case ballHoverPinned:
		return uiText("固定入口")
	case ballHoverContinue:
		return uiText("继续工作")
	case ballHoverNone:
		return uiText("不显示预览")
	case ballHoverDrop:
		return uiText("松开打开")
	default:
		return uiText("待办预览")
	}
}

type floatingBallPage string

const (
	ballPageTodo      floatingBallPage = "todo"
	ballPageOpen      floatingBallPage = "quick-open"
	ballPageNote      floatingBallPage = "note"
	ballPageClipboard floatingBallPage = "clipboard"
	ballPageLast      floatingBallPage = "last"
)

var floatingBallPages = [...]floatingBallPage{ballPageTodo, ballPageOpen, ballPageNote, ballPageClipboard}
var floatingBallClickPages = [...]floatingBallPage{ballPageTodo, ballPageOpen, ballPageNote, ballPageClipboard, ballPageLast}

func (p floatingBallPreferences) clickPage() floatingBallPage {
	if slices.Contains(floatingBallClickPages[:], p.Click) {
		return p.Click
	}
	return ballPageTodo
}

func floatingBallPageLabel(page floatingBallPage) string {
	switch page {
	case ballPageOpen:
		return uiText("快速打开")
	case ballPageNote:
		return uiText("记一笔")
	case ballPageClipboard:
		return uiText("剪贴板工具")
	case ballPageLast:
		return uiText("上次使用的页面")
	default:
		return uiText("TodoX 面板")
	}
}

type floatingBallData struct {
	// Keep the original trial's placement entry readable by that version.
	Placement *tododesktop.Placement `json:"placement,omitempty"`
	Pinned    []recentPath           `json:"pinned,omitempty"`
	Draft     string                 `json:"draft,omitempty"`
	Markdown  bool                   `json:"markdown,omitempty"`
	LastPage  floatingBallPage       `json:"lastPage,omitempty"`
}

type floatingBallTools struct {
	panel    *editorApp
	loaded   bool
	loadErr  error
	data     floatingBallData
	lastPage floatingBallPage
	draft    ui.Field
	markdown bool
}

type floatingBallPanel struct {
	page      floatingBallPage
	query     ui.Field
	pinned    bool
	clipboard ui.Field
	transform string
	result    string
	message   string
	failed    bool
}

func (d *editorDesktop) loadFloatingBallTools() *floatingBallTools {
	state := &d.todoDesktop.ballTools
	if state.loaded {
		return state
	}
	state.loaded = true
	raw, err := os.ReadFile(filepath.Join(d.store.directory, "floating-ball.json"))
	if err == nil {
		err = json.Unmarshal(raw, &state.data)
		if err == nil {
			state.lastPage, state.markdown = state.data.LastPage, state.data.Markdown
			state.draft.SetText(state.data.Draft)
		} else {
			state.data = floatingBallData{}
		}
	}
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		state.loadErr = err
	}
	return state
}

func (d *editorDesktop) saveFloatingBallData(data floatingBallData) error {
	state := d.loadFloatingBallTools()
	if state.loadErr != nil {
		return state.loadErr
	}
	raw, err := json.MarshalIndent(data, "", "  ")
	if err != nil {
		return err
	}
	if err := writeFile(filepath.Join(d.store.directory, "floating-ball.json"), raw); err != nil {
		return err
	}
	state.data = data
	return nil
}

func (d *editorDesktop) toggleFloatingBallPanel() {
	if d.closeFloatingBallPanel() {
		return
	}
	window := d.todoXWindow(true)
	if window == nil || window.otherInteractionsBlocked() {
		return
	}
	if window.appSettings.open {
		window.closeSettings()
	}
	state := d.loadFloatingBallTools()
	page := d.preferences.FloatingBall.clickPage()
	if page == ballPageLast {
		page = state.lastPage
		if !slices.Contains(floatingBallPages[:], page) {
			page = ballPageTodo
		}
	}
	if window.todoPanel != nil {
		if page == ballPageTodo {
			window.toggleTodoXPanel()
			window.invalidator.Invalidate()
			return
		}
		window.closeDockedTodoXSettings()
	} else {
		window.openTodoXPanelAt(page)
	}
	state.panel = window
	window.selectFloatingBallPage(page)
	window.invalidator.Invalidate()
}

func (d *editorDesktop) closeFloatingBallPanel() bool {
	state := &d.todoDesktop.ballTools
	window := state.panel
	if window == nil {
		return false
	}
	state.panel = nil
	if window.windowClosed || window.todoPanel == nil || window.todoPanel.floating.page == "" {
		return false
	}
	window.closeTodoXPanel()
	window.invalidator.Invalidate()
	return true
}

func (m *editorApp) floatingBallPointer(event gfx.PointerEvent) gfx.EventResult {
	p := m.todoPanel
	if event.Kind != gfx.PointerDown || m.post == nil || p == nil || p.floating.page == "" || p.preferences != nil ||
		p.bounds.Width <= 0 || m.otherInteractionsBlocked() {
		return gfx.EventResult{}
	}
	r := p.bounds
	if event.X < r.X || event.X >= r.X+r.Width || event.Y < r.Y || event.Y >= r.Y+r.Height {
		// Keep the current input dispatch on its original layout.
		m.post(func() {
			if m.todoPanel == p {
				m.desktop.closeFloatingBallPanel()
			}
		})
	}
	return gfx.EventResult{}
}

func (m *editorApp) selectFloatingBallPage(page floatingBallPage) {
	p := &m.todoPanel.floating
	p.page, p.message, p.failed = page, "", false
	if p.transform == "" {
		p.transform = "格式化"
	}
	if page == ballPageTodo && m.todoXEnabled {
		if service := m.todoWorkbench(); service.current == nil && service.pending == nil && service.problem == nil {
			m.submitTodoX(nil, nil)
		}
	}
	state := m.desktop.loadFloatingBallTools()
	state.lastPage = page
	if state.data.LastPage != page {
		next := state.data
		next.LastPage = page
		if err := m.desktop.saveFloatingBallData(next); err != nil {
			p.feedback("", err)
		}
	}
}

func (m *editorApp) floatingBallTabs(c ui.C, p *todoXPanel, blocked bool) {
	ui.Row(c).FillWidth().Gap(3).Children(func() {
		for _, page := range floatingBallPages {
			label := floatingBallPageLabel(page)
			if page == ballPageTodo {
				label = uiText("待办")
			}
			button := ui.Button(c.Key(string(page)), label).Ghost().Grow(1).MinWidth(0).PadX(4).Height(27).FontSize(12).Disabled(blocked)
			if p.floating.page == page {
				button.Secondary()
			}
			if button.Clicked() && p.floating.page != page {
				c.After(func() { m.selectFloatingBallPage(page) })
			}
		}
	})
}

func (p *floatingBallPanel) feedback(message string, err error) {
	p.message, p.failed = message, err != nil
	if err != nil {
		p.message = err.Error()
	}
}

func (m *editorApp) floatingBallToolsView(c ui.C, p *floatingBallPanel) {
	switch p.page {
	case ballPageOpen:
		m.floatingBallOpenView(c, p)
	case ballPageNote:
		m.floatingBallNoteView(c, p)
	case ballPageClipboard:
		m.floatingBallClipboardView(c, p)
	}
	if p.message != "" {
		status := ui.Wrap(c.Part("status"), p.message).FillWidth().FontSize(12).Muted()
		if p.failed {
			status.Color(m.theme.Danger)
		}
	}
}

func floatingBallPathKey(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		path = strings.ToLower(path)
	}
	return path
}

func (d *editorDesktop) floatingBallRecent() []recentPath {
	stores := []*sessionStore{d.store}
	if d.ide != nil && d.ide.store != nil && d.ide.store != d.store {
		stores = append(stores, d.ide.store)
	}
	var items []recentPath
	for _, store := range stores {
		items = append(items, store.history...)
		for _, project := range store.recentProjects {
			items = append(items, recentPath{Path: project.Path, Directory: true})
		}
	}
	slices.SortStableFunc(items, func(left, right recentPath) int { return right.OpenedAt.Compare(left.OpenedAt) })
	return items
}

func filterFloatingBallPaths(items []recentPath, query string) []recentPath {
	var results []recentPath
	query = strings.ToLower(strings.TrimSpace(query))
	seen := make(map[string]bool)
	for _, item := range items {
		path := floatingBallPathKey(item.Path)
		if item.Path == "" || seen[path] || !strings.Contains(strings.ToLower(path), query) {
			continue
		}
		seen[path] = true
		results = append(results, item)
	}
	return results
}

func (m *editorApp) floatingBallOpenView(c ui.C, p *floatingBallPanel) {
	d := m.desktop
	state := d.loadFloatingBallTools()
	search := ui.TextField(c.Part("search"), &p.query, uiText("搜索文件或项目"), uiText("搜索文件或项目")).FillWidth().Height(32).AutoFocus()
	ui.Row(c.Part("actions")).FillWidth().Gap(4).Children(func() {
		floatingBallChoice(c.Part("recent"), "最近", !p.pinned, func() { p.pinned = false })
		floatingBallChoice(c.Part("pinned"), "已固定", p.pinned, func() { p.pinned = true })
		if ui.Button(c.Part("files"), uiText("打开文件")).Ghost().Height(26).FontSize(12).Clicked() {
			c.After(func() {
				paths, err := app.OpenFiles(app.OpenFileOptions{Title: uiText("打开文件")})
				m.openFloatingBallSelection(p, paths, err)
			})
		}
		if ui.Button(c.Part("folders"), uiText("打开项目")).Ghost().Height(26).FontSize(12).Clicked() {
			c.After(func() {
				paths, err := app.OpenDirectories(app.OpenDirectoryOptions{Title: uiText("选择项目文件夹")})
				m.openFloatingBallSelection(p, paths, err)
			})
		}
	})
	var items []recentPath
	if p.pinned {
		items = state.data.Pinned
	} else {
		items = append(d.floatingBallRecent(), state.data.Pinned...)
	}
	items = filterFloatingBallPaths(items, p.query.Text())
	if len(items) == 0 {
		ui.Text(c.Part("empty"), uiText("没有匹配项")).Muted()
		return
	}
	if search.Submitted() {
		c.After(func() { m.openFloatingBallPath(p, items[0].Path) })
	}
	ui.Scroll(c.Part("results")).FillWidth().Grow(1).MinHeight(0).Scrollbars().Children(func() {
		ui.Column(c.Part("files")).FillWidth().Gap(3).Children(func() {
			for _, item := range items {
				m.floatingBallPathRow(c.Key(item.Path), p, item)
			}
		})
	})
}

func floatingBallChoice(c ui.C, label string, selected bool, choose func()) {
	button := ui.Button(c, uiText(label)).Ghost().Height(26).FontSize(12)
	if selected {
		button.Secondary()
	}
	if button.Clicked() {
		c.After(choose)
	}
}

func (m *editorApp) openFloatingBallSelection(p *floatingBallPanel, paths []string, err error) {
	if errors.Is(err, app.ErrCanceled) {
		return
	}
	if err != nil {
		p.feedback("", err)
	} else if len(paths) != 0 {
		m.desktop.closeFloatingBallPanel()
		m.desktop.activate(paths)
	}
}

func (m *editorApp) openFloatingBallPath(p *floatingBallPanel, path string) {
	_, err := os.Stat(path)
	m.openFloatingBallSelection(p, []string{path}, err)
}

func (m *editorApp) floatingBallPathRow(c ui.C, p *floatingBallPanel, item recentPath) {
	d := m.desktop
	data := d.loadFloatingBallTools().data
	index := slices.IndexFunc(data.Pinned, func(pinned recentPath) bool {
		return floatingBallPathKey(pinned.Path) == floatingBallPathKey(item.Path)
	})
	ui.Row(c).FillWidth().Height(38).Gap(4).Items(ui.Center).Children(func() {
		floatingBallPathButton(c.Part("open"), item, m.theme, func() { m.openFloatingBallPath(p, item.Path) })
		label, icon := "固定", tiltedPinIcon
		if index >= 0 {
			label, icon = "取消固定", pinIcon
		}
		if ui.Button(c.Part("pin"), uiText(label)).Icon(icon).IconOnly().Ghost().Size(26, 26).Tooltip(uiText(label)).Clicked() {
			c.After(func() {
				data.Pinned = slices.Clone(data.Pinned)
				if index >= 0 {
					data.Pinned = slices.Delete(data.Pinned, index, index+1)
				} else {
					data.Pinned = append([]recentPath{item}, data.Pinned...)
				}
				p.feedback("", d.saveFloatingBallData(data))
			})
		}
		if p.pinned && index > 0 && ui.Button(c.Part("raise"), "↑").Ghost().Size(24, 26).Tooltip(uiText("上移")).Clicked() {
			c.After(func() {
				data.Pinned = slices.Clone(data.Pinned)
				data.Pinned[index-1], data.Pinned[index] = data.Pinned[index], data.Pinned[index-1]
				p.feedback("", d.saveFloatingBallData(data))
			})
		}
	})
}

func floatingBallPathButton(c ui.C, item recentPath, theme gfx.Theme, open func()) {
	name, icon := filepath.Base(item.Path), fileIcon
	if item.Directory {
		icon = folderIcon
	}
	row := ui.Row(c).Grow(1).MinWidth(0).FillHeight().PadX(5).Gap(7).Items(ui.Center).Radius(6).
		HitWith(ui.ID(c), name, gfx.HitOptions{Role: gfx.RoleButton, Cursor: gfx.PointerCursorHand}).Tooltip(item.Path).
		Hover(ui.Look{}.Background(theme.Hover)).Focus(ui.Look{}.Ring(1, theme.Ring))
	row.Children(func() {
		ui.Icon(c.Part("icon"), icon).Size(16, 16).Color(theme.Ring).Shrink(0)
		ui.Column(c.Part("name-path")).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Text(c.Part("name"), name).FillWidth().FontSize(13).Bold().Ellipsis()
			ui.Text(c.Part("path"), filepath.Dir(item.Path)).FillWidth().FontSize(11).Muted().Ellipsis()
		})
	})
	if row.Clicked() {
		c.After(open)
	}
}

func (m *editorApp) floatingBallNoteView(c ui.C, p *floatingBallPanel) {
	state := m.desktop.loadFloatingBallTools()
	ui.Row(c.Part("format")).FillWidth().Gap(4).Children(func() {
		floatingBallChoice(c.Part("plain"), "文本", !state.markdown, func() { state.markdown = false })
		floatingBallChoice(c.Part("markdown"), "Markdown", state.markdown, func() { state.markdown = true })
	})
	if ui.TextArea(c.Part("draft"), &state.draft, uiText("草稿内容"), uiText("输入或粘贴内容")).FillWidth().Grow(1).MinHeight(55).AutoFocus().Changed() {
		p.feedback("", nil)
	}
	value := state.draft.Text()
	ui.Row(c.Part("actions")).FillWidth().Gap(5).Children(func() {
		ui.Slot(c.Part("space")).Grow(1)
		if ui.Button(c.Part("save"), uiText("保存草稿")).Secondary().Height(29).
			Disabled(value == state.data.Draft && state.markdown == state.data.Markdown).Clicked() {
			c.After(func() {
				data := state.data
				data.Draft, data.Markdown = value, state.markdown
				p.feedback(uiText("已保存草稿"), m.desktop.saveFloatingBallData(data))
			})
		}
		if ui.Button(c.Part("edit"), uiText("在 EditorX 打开")).Height(29).Disabled(strings.TrimSpace(value) == "").Clicked() {
			c.After(func() {
				extension := ".txt"
				if state.markdown {
					extension = ".md"
				}
				m.desktop.closeFloatingBallPanel()
				tab := m.addTab(document{eol: "LF"}, m.untitledName(extension))
				tab.source.text.ReplaceRange(text.Range{}, value)
			})
		}
	})
}

const floatingBallTimestamp = "时间戳"

func (m *editorApp) floatingBallClipboardView(c ui.C, p *floatingBallPanel) {
	if ui.Select(c.Part("tool"), &p.transform, []string{"格式化", "压缩", floatingBallTimestamp}, func(mode string) string {
		if mode == floatingBallTimestamp {
			return uiText(mode)
		}
		return uiText("JSON " + mode)
	}).Label(uiText("转换方式")).FillWidth().Changed() {
		p.result = ""
		p.feedback("", nil)
	}
	if ui.Button(c.Part("paste"), uiText("粘贴剪贴板")).Ghost().Height(26).Clicked() {
		c.After(func() {
			value, err := app.ClipboardText()
			if err == nil {
				p.clipboard.SetText(value)
				p.result = ""
			}
			p.feedback("", err)
		})
	}
	if ui.TextArea(c.Part("input"), &p.clipboard, uiText("原文"), uiText("粘贴文本")).FillWidth().Height(75).AutoFocus().Changed() {
		p.result = ""
		p.feedback("", nil)
	}
	ui.Text(c.Part("result-label"), uiText("结果")).Muted().FontSize(11)
	ui.Scroll(c.Part("result-scroll")).FillWidth().Grow(1).MinHeight(34).Pad(6).Radius(7).
		Border(1, m.theme.Border).Scrollbars().Children(func() {
		ui.Wrap(c.Part("result"), p.result).FillWidth().FontSize(12)
	})
	ui.Row(c.Part("actions")).FillWidth().Gap(5).Children(func() {
		ui.Slot(c.Part("space")).Grow(1)
		if ui.Button(c.Part("convert"), uiText("转换")).Secondary().Height(29).Disabled(strings.TrimSpace(p.clipboard.Text()) == "").Clicked() {
			c.After(func() {
				result, err := transformFloatingBallText(p.clipboard.Text(), p.transform)
				p.result = result
				p.feedback("", err)
			})
		}
		if ui.Button(c.Part("copy"), uiText("复制结果")).Height(29).Disabled(p.result == "").Clicked() {
			c.After(func() { p.feedback(uiText("已复制结果"), app.SetClipboardText(p.result)) })
		}
	})
}

func transformFloatingBallText(source, mode string) (string, error) {
	if mode == floatingBallTimestamp {
		if _, err := strconv.ParseInt(strings.TrimSpace(source), 10, 64); err == nil {
			if value, ok := parseDocumentDate(source, time.Local); ok {
				return value.In(time.Local).Format("2006-01-02 15:04:05 MST"), nil
			}
		}
		return "", errors.New(uiText("请输入秒或毫秒时间戳"))
	}
	result, _, err := transformJSON(source, mode, 2)
	return result, err
}
