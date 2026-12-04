package editor

import (
	"bytes"
	"context"
	"embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
)

//go:embed assets/terminal/index.html assets/compressed/xterm.css.gz assets/compressed/terminal.js.gz assets/compressed/addon-fit.js.gz assets/compressed/xterm.js.gz
var terminalAssets embed.FS

type localShell struct {
	id               int
	program          terminalShell
	directory, issue string
	view             *app.WebView
	process          *terminalProcess
	starting, exited bool
	stopProcess      chan struct{}
	viewReady        atomic.Bool
	readyTimeout     *time.Timer
	size             terminalSize
	wantFocus        bool
	shown            bool
	queuedInput      string
	mu               sync.Mutex
	pending          bytes.Buffer
}

const shellOutputLimit = 512 << 10
const shellInputLimit = 64 << 10

func (shell *localShell) appendOutput(data []byte) {
	shell.mu.Lock()
	defer shell.mu.Unlock()
	if excess := shell.pending.Len() + len(data) - shellOutputLimit; excess > 0 {
		shell.pending.Next(min(excess, shell.pending.Len()))
	}
	shell.pending.Write(data)
}

func (shell *localShell) flushOutput() {
	if !shell.viewReady.Load() || shell.view == nil {
		return
	}
	shell.mu.Lock()
	if shell.pending.Len() == 0 {
		shell.mu.Unlock()
		return
	}
	data := base64.StdEncoding.EncodeToString(shell.pending.Bytes())
	shell.pending.Reset()
	shell.mu.Unlock()
	shell.view.Eval(`window.vivaTerminal?.write("` + data + `")`)
}

func (m *editorApp) localShellDirectory(directory string) string {
	if directory == "" && m.ide != nil && (m.active == nil || m.active.doc.path == "") {
		directory = m.currentToolbarProject()
	}
	if directory == "" {
		directory = m.toolDirectory()
	}
	if directory == "" && m.dataDirectory != "" {
		directory = filepath.Dir(m.dataDirectory)
	}
	return directory
}

func (m *editorApp) openLocalShell(directory string) {
	directory = m.localShellDirectory(directory)
	if active := m.tools.terminal; active != nil && strings.EqualFold(active.directory, directory) {
		if active.exited || active.issue != "" {
			m.restartLocalShell(active)
		} else {
			m.selectLocalShell(active)
		}
		return
	}
	for _, shell := range m.tools.terminals {
		if strings.EqualFold(shell.directory, directory) && !shell.exited && shell.issue == "" {
			m.selectLocalShell(shell)
			return
		}
	}
	m.newLocalShell(directory, terminalShell{})
}

func (m *editorApp) newLocalShell(directory string, program terminalShell) *localShell {
	m.recordDiagnostic("terminal.open", nil)
	m.tools.nextTerminalID++
	shell := &localShell{id: m.tools.nextTerminalID, directory: m.localShellDirectory(directory), program: program}
	m.tools.terminals = append(m.tools.terminals, shell)
	m.selectLocalShell(shell)
	m.mountShell(shell)
	m.startShellProcess(shell)
	return shell
}

func (m *editorApp) selectLocalShell(shell *localShell) {
	if m.ide == nil {
		m.revealWorkbenchPanel(panelTerminal)
	} else {
		m.showIDETool(ideTerminal)
	}
	m.tools.terminal, m.tools.terminalOpen = shell, true
	shell.wantFocus = true
	m.invalidator.Invalidate()
}

func (m *editorApp) restartLocalShell(shell *localShell) {
	directory, program := shell.directory, shell.program
	m.closeLocalShell(shell)
	m.newLocalShell(directory, program)
}

func (m *editorApp) endLocalShell(shell *localShell) {
	m.closeLocalShell(shell)
	if m.tools.terminal != nil {
		m.invalidator.Invalidate()
		return
	}
	if m.ide != nil {
		m.hideIDETool(ideTerminal)
		if m.maximizedPanel == panelIDETool(ideTerminal) {
			m.maximizedPanel = panelNone
		}
	} else {
		m.tools.terminalOpen = false
		m.revealWorkbenchPanel(panelNone)
		m.focusActiveSource()
	}
	m.invalidator.Invalidate()
}

func (m *editorApp) closeLocalShell(shell *localShell) {
	if shell == nil {
		return
	}
	index := slices.Index(m.tools.terminals, shell)
	if index < 0 {
		return
	}
	m.tools.terminals = slices.Delete(m.tools.terminals, index, index+1)
	if m.tools.terminal == shell {
		m.tools.terminal = nil
		if len(m.tools.terminals) > 0 {
			m.tools.terminal = m.tools.terminals[min(index, len(m.tools.terminals)-1)]
			m.tools.terminal.wantFocus = true
		}
	}
	shell.viewReady.Store(false)
	shell.stopReadyTimeout()
	if shell.stopProcess != nil {
		close(shell.stopProcess)
		shell.stopProcess = nil
	}
	shell.process = nil
	if shell.view != nil {
		shell.view.Close()
		shell.view = nil
	}
}

func (m *editorApp) mountShell(shell *localShell) {
	if !m.webReady || shell.view != nil || shell.issue != "" || !slices.Contains(m.tools.terminals, shell) {
		return
	}
	const location = "terminal://local/index.html"
	view, err := m.webHost.Open(app.WebViewConfig{
		URL: location, Ephemeral: true, BridgeMainFrameOnly: true,
		Scheme:   &app.WebScheme{Name: "terminal", Serve: serveTerminalAsset},
		Navigate: func(nav app.WebNavigation) bool { return nav.URL == location },
		LetterShortcut: func(letter rune, modifiers gfx.Modifiers) func() {
			chord, _ := keymap.FromEvent(gfx.KeyEvent{Text: string(letter), Modifiers: modifiers})
			if chord == m.keyBindings.chord(shortcutTerminal) && !m.appSettings.open && !m.interactionBlocked() {
				return func() {
					if m.runEditorShortcut(shortcutTerminal) {
						m.invalidator.Invalidate()
					}
				}
			}
			return m.openLinkWebShortcut(letter, modifiers)
		},
		OnMessage: func(raw string) {
			m.handleShellMessage(shell, raw)
		},
	})
	if err != nil {
		m.shellViewFailed(shell, err)
		return
	}
	shell.view = view
}

func (m *editorApp) shellViewFailed(shell *localShell, err error) {
	m.recordDiagnostic("terminal.view", err)
	shell.issue = uiText("内置终端界面未能启动，可改用系统终端。")
	shell.viewReady.Store(false)
	shell.stopReadyTimeout()
	if shell.stopProcess != nil {
		close(shell.stopProcess)
		shell.stopProcess = nil
	}
	if shell.view != nil {
		shell.view.Close()
		shell.view = nil
	}
	shell.process = nil
	m.invalidator.Invalidate()
}

func (shell *localShell) setToggleShortcut(chord keymap.Chord) {
	if shell.view == nil || !shell.viewReady.Load() {
		return
	}
	key := strings.ReplaceAll(chord.Name(), "_", "")
	switch chord.Key {
	case gfx.KeyLeft, gfx.KeyRight, gfx.KeyUp, gfx.KeyDown:
		key = "arrow" + key
	}
	shell.view.Eval(fmt.Sprintf("window.vivaTerminal?.setToggleShortcut(%q, %q, %t, %t, %t, %t)", key, chord.Label(),
		chord.Modifiers&ui.Ctrl != 0, chord.Modifiers&ui.Alt != 0, chord.Modifiers&ui.Shift != 0, chord.Modifiers&gfx.ModifierMeta != 0))
}

func serveTerminalAsset(path string) (string, []byte, bool) {
	var mime string
	switch path {
	case "index.html":
		mime = "text/html; charset=utf-8"
	case "xterm.css":
		mime = "text/css; charset=utf-8"
	case "terminal.js", "xterm.js", "addon-fit.js":
		mime = "text/javascript; charset=utf-8"
	default:
		return "", nil, false
	}
	if path == "index.html" {
		data, err := terminalAssets.ReadFile("assets/terminal/" + path)
		return mime, data, err == nil
	}
	packed, err := terminalAssets.ReadFile("assets/compressed/" + path + ".gz")
	if err != nil {
		return "", nil, false
	}
	data, err := unpackEditorAsset(packed)
	return mime, data, err == nil
}

func (m *editorApp) startShellProcess(shell *localShell) {
	if m.post == nil || shell.starting || shell.process != nil || shell.exited || shell.issue != "" {
		return
	}
	shell.starting = true
	stop := make(chan struct{})
	shell.stopProcess = stop
	desktop := m.desktop
	if desktop != nil {
		desktop.buildWork.Add(1)
	}
	initialSize := terminalSize{cols: 100, rows: 25}
	directory, program := shell.directory, shell.program
	go func() {
		if desktop != nil {
			defer desktop.buildWork.Done()
		}
		process, err := startTerminalWithShell(directory, initialSize, program)
		m.post(func() {
			shell.starting = false
			if !slices.Contains(m.tools.terminals, shell) {
				return
			}
			m.recordDiagnostic("terminal.process.start", err)
			if shell.issue != "" {
				return
			}
			if err != nil {
				shell.issue = err.Error()
				shell.stopReadyTimeout()
			} else {
				shell.process = process
				shell.program = process.shell
				if shell.size != initialSize && shell.size.cols > 0 && shell.size.rows > 0 {
					process.enqueue(terminalInput{size: shell.size})
				}
				if shell.queuedInput != "" {
					process.enqueue(terminalInput{text: shell.queuedInput})
				}
			}
			shell.queuedInput = ""
			m.invalidator.Invalidate()
		})
		if err != nil {
			return
		}
		finished := make(chan struct{})
		process.run(func(data []byte) {
			shell.appendOutput(data)
			if shell.viewReady.Load() {
				m.invalidator.Invalidate()
			}
		}, func() {
			close(finished)
			m.post(func() {
				if shell.process == process {
					m.recordDiagnostic("terminal.process.exit", nil)
					shell.exited, shell.process = true, nil
					shell.appendOutput([]byte("\r\n" + fmt.Sprintf(uiText("[%s 已退出]"), process.shell.name) + "\r\n"))
					m.invalidator.Invalidate()
				}
			})
		})
		select {
		case <-finished:
		case <-stop:
			process.close()
			<-finished
		}
	}()
}

func (m *editorApp) handleShellMessage(shell *localShell, raw string) {
	if len(raw) > 256<<10 || !slices.Contains(m.tools.terminals, shell) {
		return
	}
	var message struct {
		Kind, Text string
		Cols, Rows int
	}
	if json.Unmarshal([]byte(raw), &message) != nil {
		return
	}
	switch message.Kind {
	case "ready", "resize":
		if message.Kind == "ready" {
			if shell.view == nil || shell.issue != "" {
				return
			}
			shell.stopReadyTimeout()
			m.recordDiagnostic("terminal.view.ready", nil)
			shell.viewReady.Store(true)
			shell.view.Eval(previewThemeJS(m.light))
			shell.view.Eval(previewLanguageJS(m.displayLanguage()))
			shell.setToggleShortcut(m.keyBindings.chord(shortcutTerminal))
			if m.ide != nil {
				shell.view.Eval("window.vivaTerminal?.setIDEToolWindow()")
			}
			shell.flushOutput()
			m.invalidator.Invalidate()
		}
		size := terminalSize{cols: message.Cols, rows: message.Rows}
		if size.cols > 0 && size.rows > 0 && size != shell.size {
			shell.size = size
			if shell.process != nil {
				shell.process.enqueue(terminalInput{size: size})
			}
		}
	case "input":
		if shell != m.tools.terminal || !m.tools.terminalOpen || m.interactionBlocked() || len(message.Text) > shellInputLimit {
			return
		}
		if shell.process == nil && shell.starting && len(shell.queuedInput)+len(message.Text) <= shellInputLimit {
			shell.queuedInput += message.Text
		} else if shell.process != nil && !shell.process.enqueue(terminalInput{text: message.Text}) {
			shell.appendOutput([]byte("\r\n[终端输入缓冲已满，请稍后再试]\r\n"))
			m.invalidator.Invalidate()
		}
	case "toggle":
		if m.tools.terminal == shell && m.tools.terminalOpen && message.Text != "" &&
			message.Text == m.keyBindings.chord(shortcutTerminal).Label() && m.runEditorShortcut(shortcutTerminal) {
			m.invalidator.Invalidate()
		}
	case "hide-tool-window":
		if m.ideToolVisible(ideTerminal) && m.tools.terminal == shell && !m.appSettings.open && !m.interactionBlocked() {
			m.hideIDETool(ideTerminal)
		}
	case "copy":
		if m.shellClipboardActive(shell) && message.Text != "" {
			if err := app.SetClipboardText(message.Text); err != nil {
				m.fail(err)
			}
		}
	case "paste":
		if !m.shellClipboardActive(shell) {
			return
		}
		if value, err := app.ClipboardText(); err == nil && len(value) <= shellInputLimit && shell.view != nil {
			data, _ := json.Marshal(value)
			shell.view.Eval("window.vivaTerminal?.paste(" + string(data) + ")")
		}
	}
}

func (m *editorApp) shellClipboardActive(shell *localShell) bool {
	return shell == m.tools.terminal && m.tools.terminalOpen && !m.appSettings.open && !m.interactionBlocked() &&
		(m.maximizedPanel == panelNone || m.maximizedPanel == panelTerminal || m.maximizedPanel == panelIDETool(ideTerminal))
}

func (shell *localShell) stopReadyTimeout() {
	if shell.readyTimeout != nil {
		shell.readyTimeout.Stop()
		shell.readyTimeout = nil
	}
}

func (m *editorApp) waitForShellView(shell *localShell) {
	if m.post == nil || shell.readyTimeout != nil || shell.viewReady.Load() || shell.issue != "" {
		return
	}
	var timer *time.Timer
	timer = time.AfterFunc(20*time.Second, func() {
		m.post(func() {
			if shell.readyTimeout == timer && m.shellClipboardActive(shell) &&
				!shell.viewReady.Load() && shell.issue == "" {
				m.shellViewFailed(shell, context.DeadlineExceeded)
			}
		})
	})
	shell.readyTimeout = timer
}

func (m *editorApp) updateLocalShell() {
	shell := m.tools.terminal
	for _, session := range m.tools.terminals {
		if session != shell || !m.tools.terminalOpen || m.appSettings.open || m.interactionBlocked() {
			session.shown = false
			session.stopReadyTimeout()
		}
	}
	if shell != nil && m.tools.terminalOpen {
		if m.shellClipboardActive(shell) {
			m.waitForShellView(shell)
		}
		shell.flushOutput()
	}
}

func (m *editorApp) shellPanel(c ui.C, blocked bool) {
	shell := m.tools.terminal
	if shell == nil {
		return
	}
	if shell.issue != "" {
		ui.Wrap(c, shell.issue).Pad(10).FillWidth().Color(m.theme.Danger).FontSize(12)
		return
	}
	if shell.view == nil {
		ui.Text(c, uiText("正在准备本地终端…")).Pad(10).Muted().FontSize(12)
		return
	}
	if !blocked {
		ui.Slot(c).FillWidth().Grow(1).MinHeight(0).NativeView(shell.view.ID())
		if (shell.wantFocus || !shell.shown) && shell.viewReady.Load() {
			shell.wantFocus, shell.shown = false, true
			view := shell.view
			// The native host applies the view's visibility after this render.
			m.post(func() {
				if m.tools.terminalOpen && m.tools.terminal == shell && shell.view == view && !m.appSettings.open && !m.interactionBlocked() {
					view.Focus()
					view.Eval("window.vivaTerminal?.focus()")
				}
			})
		}
	}
}

func (m *editorApp) shellActions(c ui.C, blocked bool) {
	shell := m.tools.terminal
	if shell == nil {
		ui.Slot(c).Grow(1)
	} else {
		name := shell.program.name
		if name == "" {
			name = uiText("终端")
		}
		caption := name + " · " + shell.directory
		ui.Text(c, caption).Grow(1).MinWidth(0).Ellipsis().Muted().FontSize(11)
	}
	label := uiText("新建终端")
	if ui.Button(c.Part("new"), label).Icon(plusIcon).IconOnly().Ghost().Size(28, 28).Tooltip(label).Disabled(blocked).Clicked() {
		c.After(func() { m.newLocalShell("", terminalShell{}) })
	}
	if shell == nil {
		return
	}
	m.shellActionButtons(c, shell, blocked)
}

func (m *editorApp) shellActionButtons(c ui.C, shell *localShell, blocked bool) {
	copyLabel := uiText("复制终端选区")
	if ui.Button(c.Part("copy"), copyLabel).Icon(copyIcon).IconOnly().Ghost().Size(28, 28).
		Tooltip(copyLabel).Disabled(blocked || shell.view == nil || !shell.viewReady.Load()).Clicked() {
		c.After(func() {
			if shell.view != nil && m.shellClipboardActive(shell) {
				shell.view.Eval("window.vivaTerminal?.copySelection()")
			}
		})
	}
	label := uiText("终端操作")
	menu := ui.Button(c.Part("more"), label).Icon(chevronDownIcon).IconOnly().Ghost().Size(28, 28).Tooltip(label).Disabled(blocked)
	if menu.Clicked() {
		m.tools.terminalMenu = !m.tools.terminalMenu
	}
	ui.Menu(c.Part("actions-menu"), menu, &m.tools.terminalMenu, func(items *ui.MenuItems) {
		if items.Item(uiText("复制终端会话")).Icon(copyIcon).Clicked() {
			c.After(func() { m.newLocalShell(shell.directory, shell.program) })
		}
		if items.Item(uiText("重启终端")).Icon(refreshIcon).Clicked() {
			c.After(func() { m.restartLocalShell(shell) })
		}
		if items.Item(uiText("在系统终端打开")).Icon(externalLinkIcon).Clicked() {
			c.After(func() {
				err := openSystemTerminal(shell.directory)
				m.recordDiagnostic("terminal.system.open", err)
				if err != nil {
					m.fail(err)
				}
			})
		}
	})
	if shell.exited || shell.issue != "" {
		label := uiText("重启终端")
		if ui.Button(c.Part("restart"), label).Icon(refreshIcon).Ghost().Height(28).Disabled(blocked).Clicked() {
			c.After(func() { m.restartLocalShell(shell) })
		}
	}
	label = uiText("结束终端")
	if ui.Button(c.Part("stop"), label).Icon(aiStopIcon).IconOnly().Ghost().Size(28, 28).Tooltip(label).Disabled(blocked).Clicked() {
		c.After(func() { m.endLocalShell(shell) })
	}
}

func (m *editorApp) shellTabs(c ui.C, blocked bool) {
	if len(m.tools.terminals) < 2 {
		return
	}
	ui.Scroll(c).Sideways().FillWidth().Height(33).PadX(8).Scrollbars().ScrollbarSize(4).Children(func() {
		width := float32(len(m.tools.terminals) * 130)
		ui.Row(c.Part("tabs")).MinWidth(width).Height(28).Gap(4).Children(func() {
			for _, shell := range m.tools.terminals {
				place := c.KeyInt(shell.id)
				label := fmt.Sprintf(uiText("终端 %d"), shell.id)
				if folder := filepath.Base(shell.directory); folder != "." && folder != "" {
					label += " · " + folder
				}
				if shell.exited || shell.issue != "" {
					label += " · " + uiText("已结束")
				}
				button := ui.Button(place, label).Ghost().Width(126).Height(27).Ellipsis().
					Tooltip(shell.directory).Disabled(blocked)
				if m.tools.terminal == shell {
					button.Secondary()
				}
				if button.Clicked() {
					c.After(func() { m.selectLocalShell(shell) })
				}
			}
		})
	})
}
