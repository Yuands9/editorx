package editor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type idePythonDebug struct {
	state    ideDebugState
	open     bool
	launch   *ui.EffectState[*ideDebugSession, int]
	cancel   context.CancelFunc
	logs     *ideBuildRun
	output   ui.Field
	revision uint64
}

func (d *idePythonDebug) stop() {
	if d.cancel != nil {
		d.cancel()
	}
	d.cancel, d.launch = nil, nil
	d.state.stop()
}

func launchPythonDebugger(ctx, process context.Context, cancelProcess context.CancelFunc, directory, root, script string,
	breakpoints map[string][]int, logs *ideBuildRun, wake func()) (*ideDebugSession, error) {
	prefs, err := configuredPython(directory, root)
	if err != nil {
		return nil, err
	}
	python, prefix, err := prefs.interpreter(root)
	if err != nil {
		return nil, err
	}
	working := root
	if prefs.Directory != "" {
		working = prefs.Directory
		if !filepath.IsAbs(working) {
			working = filepath.Join(root, working)
		}
	}
	command := exec.CommandContext(process, python, append(slices.Clone(prefix), "-m", "debugpy.adapter")...)
	command.Dir, command.WaitDelay = working, 2*time.Second
	configureCustomTool(command)
	command.Stderr = logs
	private := filepath.Join(pythonToolDirectory(directory), "debugpy")
	if _, err := os.Stat(filepath.Join(private, "debugpy", "__init__.py")); err == nil {
		search := private
		if inherited := os.Getenv("PYTHONPATH"); inherited != "" {
			search += string(os.PathListSeparator) + inherited
		}
		command.Env = append(command.Environ(), "PYTHONPATH="+search)
	}
	in, err := command.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := command.StdoutPipe()
	if err != nil {
		_ = in.Close()
		return nil, err
	}
	if err := startEditorTool(command); err != nil {
		return nil, err
	}
	session := &ideDebugSession{rpc: newIDEProtocol(out, in, true), events: make(chan ideDebugEvent, 64), dispose: func() {
		_ = in.Close()
		cancelProcess()
	}}
	ready := make(chan struct{})
	var once sync.Once
	session.rpc.event = func(event string, payload json.RawMessage) {
		switch event {
		case "initialized":
			once.Do(func() { close(ready) })
		case "output":
			var result struct {
				Output   string
				Category string
			}
			if json.Unmarshal(payload, &result) == nil && (result.Category == "stdout" || result.Category == "stderr") {
				_, _ = logs.Write([]byte(result.Output))
			}
		case "stopped", "terminated", "exited", "continued":
			var result struct {
				ThreadID int `json:"threadId"`
			}
			_ = json.Unmarshal(payload, &result)
			select {
			case session.events <- ideDebugEvent{event, result.ThreadID}:
			default:
			}
		}
		if wake != nil {
			wake()
		}
	}
	go func() {
		session.rpc.read()
		_ = in.Close()
		_ = waitEditorTool(command)
		if wake != nil {
			wake()
		}
	}()
	complete := false
	defer func() {
		if !complete {
			session.close()
		}
	}()
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := session.rpc.call(ctx, "initialize", map[string]any{
		"adapterID": "debugpy", "clientID": "editorx", "pathFormat": "path", "linesStartAt1": true, "columnsStartAt1": true,
	}, nil); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return nil, err
		}
		message, _, _ := logs.snapshot(0, 1200)
		return nil, fmt.Errorf("%s: %w %s", uiText("Python 调试器启动失败，请检查开发组件"), err, strings.TrimSpace(message))
	}
	args := make([]string, 0)
	for _, arg := range strings.Split(prefs.Arguments, "\n") {
		if arg = strings.TrimSuffix(arg, "\r"); arg != "" {
			args = append(args, arg)
		}
	}
	started := make(chan error, 1)
	go func() {
		started <- session.rpc.call(ctx, "launch", map[string]any{
			"program": script, "cwd": working, "args": args, "python": append([]string{python}, prefix...),
			"console": "internalConsole", "redirectOutput": true, "justMyCode": true, "subProcess": false,
		}, nil)
	}()
	select {
	case <-ready:
	case err := <-started:
		if err != nil {
			return nil, err
		}
		return nil, errors.New(uiText("Python 调试器未进入初始化状态"))
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-session.rpc.done:
		return nil, session.rpc.failure
	}
	for path, lines := range breakpoints {
		if err := session.setBreakpoints(ctx, path, lines); err != nil {
			return nil, err
		}
	}
	if err := session.rpc.call(ctx, "setExceptionBreakpoints", map[string]any{"filters": []string{}}, nil); err != nil {
		return nil, err
	}
	if err := session.rpc.call(ctx, "configurationDone", map[string]any{}, nil); err != nil {
		return nil, err
	}
	select {
	case err := <-started:
		if err != nil {
			return nil, err
		}
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	complete = true
	return session, nil
}

func (m *editorApp) showPythonDebug() {
	m.ide.python.debug.open = true
	m.ide.dock.hasDebug, m.ide.dock.pythonDebug, m.ide.dock.frontendDebug = true, true, false
	m.showIDETool(ideDebug)
	m.invalidator.Invalidate()
}

func (m *editorApp) startPythonDebug() {
	m.showPythonDebug()
	p := &m.ide.python.debug
	if p.state.session != nil {
		m.runIDEDebugCommand(&p.state, "continue")
		return
	}
	if p.launch != nil {
		return
	}
	root, script := m.pythonContext()
	if script == "" {
		p.state.status = uiText("请先打开并保存 Python 脚本")
		return
	}
	if m.active.modified() {
		p.state.status = uiText("请先保存要调试的脚本")
		return
	}
	directory := m.dataDirectory
	points := make(map[string][]int, len(p.state.breakpoints))
	for path, lines := range p.state.breakpoints {
		if gitPathWithin(root, path) {
			points[path] = slices.Clone(lines)
		}
	}
	process, cancelProcess := context.WithCancel(context.Background())
	logs := &ideBuildRun{}
	p.cancel, p.logs, p.revision = cancelProcess, logs, 0
	p.output.ReadOnly = true
	p.output.SetText("")
	p.state.status = uiText("正在启动 Python 调试…")
	p.launch = ui.NewEffect[*ideDebugSession, int](func(ctx context.Context) (*ideDebugSession, error) {
		session, err := launchPythonDebugger(ctx, process, cancelProcess, directory, root, script, points, logs, m.invalidator.Invalidate)
		if err != nil {
			cancelProcess()
		}
		return session, err
	})
}

func (m *editorApp) updatePythonDebug(c ui.C) {
	p := &m.ide.python.debug
	if p.launch != nil {
		ui.Effect(c.Part("launch"), p.launch, 0)
		if s, err, done := p.launch.Take(); done {
			p.launch, p.cancel, p.state.session = nil, nil, s
			p.state.status = uiText("程序运行中")
			if err != nil {
				p.state.status = err.Error()
			}
		}
	}
	m.updateIDEDebug(c.Part("session"), &p.state)
	if p.open && p.logs != nil {
		if value, revision, _ := p.logs.snapshot(p.revision, ideBuildDisplayLimit); revision != p.revision {
			p.output.SetText(value)
			p.revision = revision
		}
	}
}

func (m *editorApp) idePythonKey(event gfx.KeyEvent) bool {
	p := &m.ide.python.debug
	if !m.pythonTab(m.active) && (p.state.session == nil || m.javaTab(m.active)) {
		return false
	}
	switch {
	case event.Key == gfx.KeyF12 && event.Modifiers == 0:
		m.requestPython("definition")
	case event.Key == gfx.KeyF12 && event.Modifiers == gfx.ModifierShift,
		event.Key == gfx.KeyF7 && event.Modifiers == gfx.ModifierAlt:
		m.requestPython("references")
	case event.Key == gfx.KeyF9 && event.Modifiers == 0 && m.pythonTab(m.active):
		m.toggleIDEBreakpoint(m.active, &p.state)
	case event.Key == gfx.KeyF5 && event.Modifiers == 0:
		m.startPythonDebug()
	case event.Key == gfx.KeyF10 && event.Modifiers == 0 && p.state.session != nil:
		m.runIDEDebugCommand(&p.state, "next")
	case event.Key == gfx.KeyF11 && event.Modifiers == 0 && p.state.session != nil:
		m.runIDEDebugCommand(&p.state, "stepIn")
	default:
		return false
	}
	return true
}

func (m *editorApp) pythonDebugPanel(c ui.C, blocked bool) {
	d := &m.ide.python.debug
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).MarginX(8).Pad(8).Gap(5).
		Background(m.theme.Background).Border(1, m.theme.Border).Radius(9).Children(func() {
		ui.Row(c.Part("actions")).FillWidth().Gap(5).Items(ui.Center).Children(func() {
			ui.Text(c, uiText("Python 调试")).Bold().FontSize(13).Shrink(0)
			if d.state.session == nil && d.launch == nil {
				_, script := m.pythonContext()
				if ui.Button(c.Part("launch"), uiText("调试当前脚本")).Icon(runTaskIcon).Secondary().Height(28).
					Disabled(blocked || script == "").Clicked() {
					c.After(m.startPythonDebug)
				}
			} else {
				for _, item := range []struct{ label, command string }{{"继续", "continue"}, {"单步跳过", "next"}, {"单步进入", "stepIn"}, {"跳出", "stepOut"}} {
					if ui.Button(c.Key(item.command), uiText(item.label)).Secondary().Height(28).
						Disabled(blocked || d.state.thread == 0 || d.state.action != nil).Clicked() {
						c.After(func() { m.runIDEDebugCommand(&d.state, item.command) })
					}
				}
				if ui.Button(c.Part("stop"), uiText("停止调试")).Outline().Height(28).Disabled(blocked).Clicked() {
					c.After(func() { d.stop(); d.state.status = uiText("调试会话已结束") })
				}
			}
			ui.Slot(c).Grow(1)
			if ui.Button(c.Part("break"), uiText("切换断点")).Ghost().Height(28).Tooltip("F9").Disabled(blocked || !m.pythonTab(m.active)).Clicked() {
				c.After(func() { m.toggleIDEBreakpoint(m.active, &d.state) })
			}
			if ui.Button(c.Part("close"), uiText("隐藏调试面板")).Icon(closeIcon).IconOnly().Ghost().Size(28, 28).Disabled(blocked).Clicked() {
				c.After(m.hideIDETools)
			}
		})
		if d.state.status != "" {
			ui.Text(c, strings.SplitN(d.state.status, "\n", 2)[0]).Muted().FontSize(12).Ellipsis()
		}
		m.ideDebugDetails(c.Part("details"), &d.state, &d.output)
	})
}
