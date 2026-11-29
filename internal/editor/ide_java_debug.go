package editor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/ui"
)

type ideDebugEvent struct {
	kind   string
	thread int
}

type ideDebugSession struct {
	rpc       *ideProtocol
	conn      net.Conn
	events    chan ideDebugEvent
	closeOnce sync.Once
	dispose   func()
}

type ideDebugSource struct {
	Name string `json:"name"`
	Path string `json:"path"`
}
type ideDebugFrame struct {
	ID     int            `json:"id"`
	Name   string         `json:"name"`
	Source ideDebugSource `json:"source"`
	Line   int            `json:"line"`
}
type ideDebugVariable struct {
	Name  string `json:"name"`
	Value string `json:"value"`
	Type  string `json:"type"`
}
type ideDebugInspection struct {
	frames    []ideDebugFrame
	variables []ideDebugVariable
}

type ideDebugState struct {
	session     *ideDebugSession
	port        ui.Field
	targetPort  int
	breakpoints map[string][]int
	status      string
	thread      int
	resuming    int
	frames      []ideDebugFrame
	variables   []ideDebugVariable
	inspect     *ui.EffectState[ideDebugInspection, int]
	action      *ui.EffectState[bool, int]
}

func (s *ideDebugSession) close() {
	s.closeOnce.Do(func() {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
			defer cancel()
			if s.dispose != nil {
				timer := time.AfterFunc(1500*time.Millisecond, s.dispose)
				defer timer.Stop()
			}
			if s.conn != nil {
				_ = s.conn.SetWriteDeadline(time.Now().Add(time.Second))
			}
			_ = s.rpc.call(ctx, "disconnect", map[string]bool{"terminateDebuggee": s.dispose != nil}, nil)
			if s.conn != nil {
				_ = s.conn.Close()
			}
			if s.dispose != nil {
				s.dispose()
			}
		}()
	})
}

func (d *ideDebugState) stop() {
	if d.session != nil {
		d.session.close()
	}
	d.session, d.inspect, d.action = nil, nil, nil
	d.thread, d.resuming, d.frames, d.variables = 0, 0, nil, nil
}

func attachJavaDebugger(ctx context.Context, server *ideLanguageServer, port int, breakpoints map[string][]int, wake func()) (*ideDebugSession, error) {
	if port < 1 || port > 65535 {
		return nil, errors.New(uiText("请输入有效的本地调试端口"))
	}
	var adapterPort int
	err := server.rpc.call(ctx, "workspace/executeCommand", map[string]any{
		"command": "vscode.java.startDebugSession", "arguments": []any{},
	}, &adapterPort)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", uiText("无法启动 Java 调试适配器，请核对调试 JAR"), err)
	}
	if adapterPort < 1 || adapterPort > 65535 {
		return nil, errors.New(uiText("Java 调试适配器返回了无效端口"))
	}
	dial := net.Dialer{Timeout: 4 * time.Second}
	conn, err := dial.DialContext(ctx, "tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(adapterPort)))
	if err != nil {
		return nil, err
	}
	session := &ideDebugSession{rpc: newIDEProtocol(conn, conn, true), conn: conn, events: make(chan ideDebugEvent, 64)}
	ready := make(chan struct{})
	var once sync.Once
	session.rpc.event = func(event string, body json.RawMessage) {
		switch event {
		case "initialized":
			once.Do(func() { close(ready) })
		case "stopped", "terminated", "exited", "continued":
			var payload struct {
				ThreadID int `json:"threadId"`
			}
			_ = json.Unmarshal(body, &payload)
			select {
			case session.events <- ideDebugEvent{event, payload.ThreadID}:
			default:
			}
			if wake != nil {
				wake()
			}
		}
	}
	go func() {
		session.rpc.read()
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
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if err := session.rpc.call(ctx, "initialize", map[string]any{
		"adapterID": "java", "clientID": "editorx", "pathFormat": "path", "linesStartAt1": true, "columnsStartAt1": true,
	}, nil); err != nil {
		return nil, err
	}
	attached := make(chan error, 1)
	go func() {
		attached <- session.rpc.call(ctx, "attach", map[string]any{
			"hostName": "127.0.0.1", "port": port, "timeout": 6000,
		}, nil)
	}()
	response, attachedReceived := false, false
	for !response {
		select {
		case err := <-attached:
			if err != nil {
				return nil, err
			}
			response, attachedReceived = true, true
		case <-ready:
			response = true
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-session.rpc.done:
			return nil, session.rpc.failure
		}
	}
	for path, lines := range breakpoints {
		if err := session.setBreakpoints(ctx, path, lines); err != nil {
			return nil, err
		}
	}
	if err := session.rpc.call(ctx, "configurationDone", map[string]any{}, nil); err != nil {
		return nil, err
	}
	if !attachedReceived {
		select {
		case err := <-attached:
			if err != nil {
				return nil, err
			}
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	complete = true
	return session, nil
}

func (s *ideDebugSession) setBreakpoints(ctx context.Context, path string, lines []int) error {
	points := make([]map[string]int, 0, len(lines))
	for _, line := range lines {
		points = append(points, map[string]int{"line": line})
	}
	return s.rpc.call(ctx, "setBreakpoints", map[string]any{
		"source": ideDebugSource{filepath.Base(path), path}, "breakpoints": points, "sourceModified": false,
	}, nil)
}

func (s *ideDebugSession) inspect(ctx context.Context, thread int) (ideDebugInspection, error) {
	var result ideDebugInspection
	var stack struct {
		Frames []ideDebugFrame `json:"stackFrames"`
	}
	err := s.rpc.call(ctx, "stackTrace", map[string]int{"threadId": thread, "startFrame": 0, "levels": 24}, &stack)
	if err != nil {
		return result, err
	}
	result.frames = stack.Frames
	if len(stack.Frames) == 0 {
		return result, nil
	}
	var scopes struct {
		Scopes []struct {
			Reference int  `json:"variablesReference"`
			Expensive bool `json:"expensive"`
		} `json:"scopes"`
	}
	if err := s.rpc.call(ctx, "scopes", map[string]int{"frameId": stack.Frames[0].ID}, &scopes); err != nil {
		return result, err
	}
	for _, scope := range scopes.Scopes {
		if scope.Expensive || scope.Reference == 0 {
			continue
		}
		var res struct {
			Variables []ideDebugVariable `json:"variables"`
		}
		if err := s.rpc.call(ctx, "variables", map[string]int{"variablesReference": scope.Reference}, &res); err != nil {
			return result, err
		}
		for _, variable := range res.Variables {
			if variable.Value == "" && (variable.Name == "special variables" || variable.Name == "function variables") {
				continue
			}
			result.variables = append(result.variables, variable)
			if len(result.variables) == 100 {
				return result, nil
			}
		}
	}
	return result, nil
}

func breakpointFilePath(points map[string][]int, path string) string {
	if _, exists := points[path]; !exists {
		for stored := range points {
			if strings.EqualFold(stored, path) {
				return stored
			}
		}
	}
	return path
}

func cloneIDEBreakpoints(points map[string][]int) map[string][]int {
	var result map[string][]int
	for path, lines := range points {
		if len(lines) > 0 {
			if result == nil {
				result = make(map[string][]int)
			}
			result[path] = slices.Clone(lines)
		}
	}
	return result
}

func (m *editorApp) toggleJavaBreakpoint() {
	tab := m.active
	if !m.javaTab(tab) {
		return
	}
	m.toggleIDEBreakpoint(tab, &m.ide.java.debug)
}

func (m *editorApp) toggleIDEBreakpoint(tab *editorTab, d *ideDebugState) {
	line := lspPositionAt(tab.source.text.CommittedString(), tab.source.text.ByteOffset(tab.source.text.Caret())).Line + 1
	path := breakpointFilePath(d.breakpoints, tab.doc.path)
	if d.breakpoints == nil {
		d.breakpoints = make(map[string][]int)
	}
	lines := d.breakpoints[path]
	index, exists := slices.BinarySearch(lines, line)
	if exists {
		lines = slices.Delete(lines, index, index+1)
		d.status = fmt.Sprintf(uiText("已移除第 %d 行断点"), line)
	} else {
		lines = slices.Insert(lines, index, line)
		d.status = fmt.Sprintf(uiText("已添加第 %d 行断点"), line)
	}
	d.breakpoints[path] = lines
	if session := d.session; session != nil && d.action == nil {
		again := slices.Clone(lines)
		d.action = ui.NewEffect[bool, int](func(ctx context.Context) (bool, error) {
			ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
			defer cancel()
			return false, session.setBreakpoints(ctx, path, again)
		})
	}
	m.invalidator.Invalidate()
}

func (m *editorApp) addIDEBreakpointMarkers(tab *editorTab) {
	d, label := &m.ide.java.debug, "Java 断点"
	if m.pythonTab(tab) {
		d, label = &m.ide.python.debug.state, "Python 断点"
	} else if m.frontendTab(tab) {
		d, label = &m.ide.browser.state, "浏览器断点"
	}
	lines := d.breakpoints[breakpointFilePath(d.breakpoints, tab.doc.path)]
	if len(lines) == 0 {
		return
	}
	snapshot := &tab.source.view.Snapshot
	for _, line := range lines {
		i, found := slices.BinarySearchFunc(snapshot.GutterMarkers, line-1, func(marker components.CodeEditorGutterMarker, target int) int { return marker.Line - target })
		marker := components.CodeEditorGutterMarker{Line: line - 1, Color: m.theme.Danger, Label: uiText(label)}
		if found {
			snapshot.GutterMarkers[i] = marker
		} else {
			snapshot.GutterMarkers = slices.Insert(snapshot.GutterMarkers, i, marker)
		}
	}
}

func (m *editorApp) showJavaDebug() {
	m.ide.java.panel = "debug"
	m.ide.dock.hasDebug, m.ide.dock.pythonDebug, m.ide.dock.frontendDebug = true, false, false
	m.showIDETool(ideDebug)
	if m.ide.java.debug.port.Text() == "" {
		m.ide.java.debug.port.SetText("5005")
	}
	m.invalidator.Invalidate()
}

func (m *editorApp) continueOrShowDebug() {
	m.showJavaDebug()
	if m.ide.java.debug.session != nil {
		m.javaDebugCommand("continue")
	}
}

func (m *editorApp) javaDebugCommand(command string) {
	m.runIDEDebugCommand(&m.ide.java.debug, command)
}

func (m *editorApp) runIDEDebugCommand(d *ideDebugState, command string) {
	session, thread := d.session, d.thread
	if session == nil || thread == 0 || d.action != nil {
		return
	}
	d.thread, d.resuming = 0, thread
	d.frames, d.variables, d.inspect = nil, nil, nil
	d.status = uiText("程序运行中")
	d.action = ui.NewEffect[bool, int](func(ctx context.Context) (bool, error) {
		ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
		defer cancel()
		return true, session.rpc.call(ctx, command, map[string]int{"threadId": thread}, nil)
	})
	m.invalidator.Invalidate()
}

func (m *editorApp) updateJavaDebug(c ui.C) {
	m.updateIDEDebug(c, &m.ide.java.debug)
}

func (m *editorApp) updateIDEDebug(c ui.C, d *ideDebugState) {
	s := d.session
	if s == nil {
		return
	}
	if d.action != nil {
		ui.Effect(c.Part("action"), d.action, 0)
		if _, err, done := d.action.Take(); done {
			d.action = nil
			if err != nil {
				if d.thread == 0 {
					d.thread = d.resuming
				}
				d.status = err.Error()
			}
			d.resuming = 0
		}
	}
	for {
		var event ideDebugEvent
		select {
		case event = <-s.events:
		default:
		}
		if event.kind == "" {
			break
		}
		switch event.kind {
		case "terminated", "exited":
			d.stop()
			d.status = uiText("调试会话已结束")
			return
		case "stopped":
			thread := event.thread
			d.thread = thread
			d.status = uiText("已在断点暂停")
			d.inspect = ui.NewEffect[ideDebugInspection, int](func(ctx context.Context) (ideDebugInspection, error) {
				ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
				defer cancel()
				return s.inspect(ctx, thread)
			})
		}
	}
	select {
	case <-s.rpc.done:
		d.stop()
		d.status = uiText("调试连接已关闭")
		return
	default:
	}
	if d.inspect != nil {
		ui.Effect(c.Part("inspect"), d.inspect, 0)
		if result, err, done := d.inspect.Take(); done {
			d.inspect = nil
			d.frames, d.variables = result.frames, result.variables
			if err != nil {
				d.status = err.Error()
			}
			if len(d.frames) > 0 {
				m.openIDEDebugFrame(d.frames[0])
			}
		}
	}
}

func (m *editorApp) openIDEDebugFrame(frame ideDebugFrame) {
	path := frame.Source.Path
	if strings.HasPrefix(path, "file:") {
		path = lspURIPath(path)
	}
	if filepath.IsAbs(path) && frame.Line > 0 {
		m.openIDELocation(lspLocation{Range: lspRange{Start: lspPosition{Line: frame.Line - 1}}}, path)
	}
}

func (m *editorApp) javaDebugPanel(c ui.C, blocked bool) {
	state := &m.ide.java
	d := &state.debug
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).MarginX(8).Pad(8).Gap(5).
		Background(m.theme.Background).Radius(9).Children(func() {
		ui.Row(c.Part("debug-actions")).FillWidth().Gap(5).Items(ui.Center).DrawOver(func(draw *ui.DrawContext) {
			if d.session != nil {
				draw.Canvas.RequestFrameIn(80 * time.Millisecond)
			}
		}).Children(func() {
			ui.Text(c, uiText("Java 调试")).Bold().FontSize(13).Shrink(0)
			if d.session == nil {
				ui.TextField(c.Part("port"), &d.port, uiText("本机 JDWP 端口"), "5005").Width(90).Height(29).Disabled(blocked || state.request != nil)
				if ui.Button(c.Part("copy-jvm"), uiText("复制 JVM 参数")).Ghost().Height(28).Disabled(blocked).Clicked() {
					c.After(func() {
						port, err := strconv.Atoi(strings.TrimSpace(d.port.Text()))
						if err != nil || port < 1 || port > 65535 {
							d.status = uiText("请输入有效的本地调试端口")
							return
						}
						if err := app.SetClipboardText(fmt.Sprintf("-agentlib:jdwp=transport=dt_socket,server=y,suspend=y,address=127.0.0.1:%d", port)); err != nil {
							d.status = err.Error()
						} else {
							d.status = uiText("JVM 调试参数已复制")
						}
					})
				}
				if ui.Button(c.Part("attach"), uiText("附加本机 JVM")).Secondary().Height(28).
					Disabled(blocked || state.request != nil || !m.javaTab(m.active)).Clicked() {
					c.After(func() {
						port, err := strconv.Atoi(strings.TrimSpace(d.port.Text()))
						if err != nil || port < 1 || port > 65535 {
							d.status = uiText("请输入有效的本地调试端口")
							return
						}
						d.targetPort = port
						d.status = uiText("正在连接 Java 调试器…")
						m.requestJava("debug")
					})
				}
			} else {
				for _, item := range []struct{ label, command string }{{"继续", "continue"}, {"单步跳过", "next"}, {"单步进入", "stepIn"}, {"跳出", "stepOut"}} {
					if ui.Button(c.Key(item.command), uiText(item.label)).Secondary().Height(28).
						Disabled(blocked || d.thread == 0 || d.action != nil).Clicked() {
						c.After(func() { m.javaDebugCommand(item.command) })
					}
				}
				if ui.Button(c.Part("stop"), uiText("断开调试")).Outline().Height(28).Disabled(blocked).Clicked() {
					c.After(func() { d.stop(); d.status = uiText("Java 调试连接已关闭") })
				}
			}
			ui.Slot(c).Grow(1)
			if ui.Button(c.Part("break"), uiText("切换断点")).Ghost().Height(28).Tooltip("F9").Disabled(blocked || !m.javaTab(m.active)).Clicked() {
				c.After(m.toggleJavaBreakpoint)
			}
			if ui.Button(c.Part("close"), uiText("隐藏调试面板")).Icon(closeIcon).IconOnly().Ghost().Size(28, 28).Disabled(blocked).Clicked() {
				c.After(m.hideIDETools)
			}
		})
		status := d.status
		if state.request != nil {
			status = state.status
		}
		if status != "" {
			ui.Text(c, strings.SplitN(status, "\n", 2)[0]).FontSize(12).Muted().Ellipsis()
		}
		if d.session == nil && state.request == nil {
			ui.Wrap(c, uiText("先在本机以 JDWP 模式启动 JVM，再附加端口。F9 设置断点，F5 继续。")).FontSize(12).Muted()
		}
		m.ideDebugDetails(c.Part("details"), d, nil)
	})
}

func (m *editorApp) ideDebugDetails(c ui.C, d *ideDebugState, output *ui.Field) {
	ui.Row(c).FillWidth().Grow(1).MinHeight(0).Gap(10).Children(func() {
		ui.Column(c.Part("stack")).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, uiText("调用栈")).Bold().FontSize(12)
			ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).Scrollbars().Children(func() {
				for _, frame := range d.frames {
					name := frame.Source.Name
					if name == "" && frame.Source.Path != "" {
						name = filepath.Base(frame.Source.Path)
					}
					if ui.Button(c.KeyInt(frame.ID), fmt.Sprintf("%s · %s:%d", frame.Name, name, frame.Line)).Ghost().FillWidth().Height(23).Clicked() {
						c.After(func() { m.openIDEDebugFrame(frame) })
					}
				}
			})
		})
		ui.Column(c.Part("variables")).Grow(1).MinWidth(0).Children(func() {
			ui.Text(c, uiText("局部变量")).Bold().FontSize(12)
			ui.Scroll(c).FillWidth().Grow(1).MinHeight(0).Scrollbars().Children(func() {
				for _, variable := range d.variables {
					ui.Text(c, variable.Name+" = "+variable.Value).FontSize(12).Ellipsis()
				}
			})
		})
		if output != nil {
			ui.Column(c.Part("output")).Grow(1).MinWidth(0).Children(func() {
				ui.Text(c, uiText("调试输出")).Bold().FontSize(12)
				ui.TextArea(c.Part("text"), output, uiText("调试输出"), "").FillWidth().Grow(1).MinHeight(0)
			})
		}
	})
}
