package editor

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
)

const pythonLanguageIdleTimeout = 45 * time.Second

type idePythonLanguage struct {
	menu, referencesOpen bool
	status, root         string
	process              context.Context
	cancel               context.CancelFunc
	server               *ideLanguageServer
	request              *ui.EffectState[ideLanguageResult, int]
	nodeDownload         *dictionaryProgress
	install              *ui.EffectState[bool, int]
	tab                  *editorTab
	revision             uint64
	caret                int
	used                 time.Time
	locations            []lspLocation
	list                 ui.ListState
	referenceScroll      float32
	debug                idePythonDebug
}

func (p *idePythonLanguage) stopLanguage() {
	p.releaseLanguage()
	p.referencesOpen, p.locations = false, nil
}

func (p *idePythonLanguage) releaseLanguage() {
	if p.cancel != nil {
		cancel, server := p.cancel, p.server
		if server == nil {
			cancel()
		} else {
			go func() { defer cancel(); server.shutdown() }()
		}
	}
	p.server, p.request, p.cancel, p.process = nil, nil, nil, nil
	p.nodeDownload = nil
	p.root, p.status, p.tab = "", "", nil
	p.used = time.Time{}
}

func (m *editorApp) pythonTab(t *editorTab) bool {
	if t == nil || t.protection != nil || t.doc.path == "" || t.largeText != nil || t.office != nil || t.readOnlyPreview() {
		return false
	}
	switch strings.ToLower(filepath.Ext(t.doc.path)) {
	case ".py", ".pyw", ".pyi":
		return len(t.source.text.CommittedString()) <= 4<<20
	}
	return false
}

func (m *editorApp) pythonProject(tab *editorTab) string {
	if root := m.projectRoot(tab.doc.path); root != "" {
		return root
	}
	directory := filepath.Dir(tab.doc.path)
	for parent := directory; ; parent = filepath.Dir(parent) {
		if hasProjectFile(parent, "pyrightconfig.json", "pyproject.toml", "setup.py", "setup.cfg", "requirements.txt", "Pipfile") {
			return parent
		}
		if filepath.Dir(parent) == parent {
			return directory
		}
	}
}

func configuredPython(data, root string) (idePythonSettings, error) {
	settings, err := readIDEPythonSettings(data)
	return settings[strings.ToLower(root)], err
}

func pythonToolDirectory(data string) string { return filepath.Join(data, "python-tools") }

func pythonLanguageEntry(data string) string {
	var paths = []string{filepath.Join(pythonToolDirectory(data), "node_modules", "pyright", "langserver.index.js")}
	if shim, err := exec.LookPath(toolName("pyright-langserver.cmd")); err == nil {
		paths = append(paths, filepath.Join(filepath.Dir(shim), "node_modules", "pyright", "langserver.index.js"))
		if resolved, err := filepath.EvalSymlinks(shim); err == nil && filepath.Base(resolved) == "langserver.index.js" {
			paths = append(paths, resolved)
		}
	}
	for _, entry := range paths {
		if info, err := os.Stat(entry); err == nil && info.Mode().IsRegular() && info.Size() > 0 {
			return entry
		}
	}
	return ""
}

func preparePythonLanguage(ctx context.Context, data, root string, desktop *editorDesktop, progress *dictionaryProgress) (node, entry string, err error) {
	node, entry = findPythonNode(data, root), pythonLanguageEntry(data)
	if node != "" && entry != "" {
		return node, entry, nil
	}
	if desktop != nil {
		if !desktop.pythonTools.TryLock() {
			return "", "", errors.New(uiText("正在另一个窗口安装 Python 开发组件"))
		}
		defer desktop.pythonTools.Unlock()
	}
	if node == "" {
		downloadCtx, cancel := context.WithTimeout(ctx, 3*time.Minute)
		node, err = downloadPythonNode(downloadCtx, data, progress)
		cancel()
		if err != nil {
			return "", "", err
		}
	}
	if entry == "" {
		installCtx, cancel := context.WithTimeout(ctx, time.Minute)
		err = installPyright(installCtx, data, node)
		cancel()
		if err != nil {
			return "", "", err
		}
		entry = pythonLanguageEntry(data)
		if entry == "" {
			return "", "", errors.New(uiText("未找到 Pyright，请从 Python 工具菜单安装开发组件"))
		}
	}
	return node, entry, nil
}

func startPythonLanguageServer(ctx context.Context, data, root, node, entry string) (*ideLanguageServer, error) {
	command := exec.CommandContext(ctx, node, entry, "--stdio")
	command.Dir, command.WaitDelay = root, 2*time.Second
	configureCustomTool(command)
	prefs, err := configuredPython(data, root)
	if err != nil {
		return nil, err
	}
	python, launcher, _ := prefs.interpreter(root)
	if len(launcher) != 0 {
		probeCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
		probe := exec.CommandContext(probeCtx, python, append(launcher, "-c", "import sys; print(sys.executable)")...)
		probe.Dir = root
		configureCustomTool(probe)
		output, err := probe.Output()
		cancel()
		python = ""
		if err == nil {
			python = strings.TrimSpace(string(output))
		}
	}
	config := map[string]any{"python": map[string]any{
		"pythonPath": python, "analysis": map[string]any{"diagnosticMode": "openFilesOnly", "autoSearchPaths": true},
	}, "pyright": map[string]any{"disableLanguageServices": false}}
	input, err := command.StdinPipe()
	if err != nil {
		return nil, err
	}
	output, err := command.StdoutPipe()
	if err != nil {
		_ = input.Close()
		return nil, err
	}
	logs := &ideBuildRun{}
	command.Stderr = logs
	if err := startEditorTool(command); err != nil {
		return nil, err
	}
	server := &ideLanguageServer{language: "python", rpc: newIDEProtocol(output, input, false), ready: make(chan struct{}),
		documents: make(map[string]lspDocument), exited: make(chan struct{})}
	server.rpc.handle = func(method string, payload json.RawMessage) any {
		switch method {
		case "workspace/configuration":
			var request struct{ Items []struct{ Section string } }
			_ = json.Unmarshal(payload, &request)
			values := make([]any, len(request.Items))
			for i, item := range request.Items {
				var value any = config
				for _, key := range strings.Split(item.Section, ".") {
					if key == "" {
						continue
					}
					object, _ := value.(map[string]any)
					value = object[key]
				}
				values[i] = value
			}
			return values
		case "workspace/workspaceFolders":
			return []lspFolder{{lspFileURI(root), filepath.Base(root)}}
		}
		return nil
	}
	go func() {
		server.rpc.read()
		_ = input.Close()
		_ = waitEditorTool(command)
		close(server.exited)
	}()
	initCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if err := server.rpc.call(initCtx, "initialize", map[string]any{
		"processId": os.Getpid(), "rootUri": lspFileURI(root), "workspaceFolders": []lspFolder{{lspFileURI(root), filepath.Base(root)}},
		"capabilities": map[string]any{
			"workspace": map[string]bool{"configuration": true},
			"textDocument": map[string]any{"completion": map[string]any{"completionItem": map[string]bool{"snippetSupport": false}},
				"definition": map[string]bool{"linkSupport": true}},
		},
	}, nil); err != nil {
		_ = command.Cancel()
		log, _, _ := logs.snapshot(0, 2048)
		return nil, fmt.Errorf("%w %s", err, strings.TrimSpace(log))
	}
	if err := server.rpc.notify("initialized", map[string]any{}); err != nil {
		_ = command.Cancel()
		return nil, err
	}
	close(server.ready)
	return server, nil
}

func (m *editorApp) requestPython(action string) {
	tab, state := m.active, &m.ide.python
	if state.request != nil || !m.pythonTab(tab) || tab.source.text.CompositionActive() ||
		action == "completion" && m.editorSplit != nil {
		return
	}
	root := m.pythonProject(tab)
	if state.root != "" && !strings.EqualFold(state.root, root) {
		state.stopLanguage()
	}
	if state.server != nil {
		select {
		case <-state.server.rpc.done:
			state.stopLanguage()
		default:
		}
	}
	if state.cancel == nil {
		state.process, state.cancel = context.WithCancel(context.Background())
		state.root = root
	}
	source, caret, revision := tab.source.text.CommittedString(), tab.source.text.ByteOffset(tab.source.text.Caret()), tab.source.text.TrackEdits()
	path := tab.doc.path
	uri := lspFileURI(path)
	docs := []lspDocument{{uri, source, revision}}
	remaining := (8 << 20) - len(source)
	for _, other := range m.tabs {
		if other == tab || len(docs) >= 64 || !m.pythonTab(other) || !gitPathWithin(root, other.doc.path) || !other.modified() {
			continue
		}
		value := other.source.text.CommittedString()
		if len(value) <= remaining {
			docs = append(docs, lspDocument{lspFileURI(other.doc.path), value, other.source.text.TrackEdits()})
			remaining -= len(value)
		}
	}
	position := lspPositionAt(source, caret)
	params := map[string]any{"textDocument": map[string]string{"uri": uri}, "position": position}
	if action == "references" {
		params["context"] = map[string]bool{"includeDeclaration": false}
	}
	state.tab, state.revision, state.caret = tab, revision, caret
	state.status = uiText("正在查询 Python…")
	if state.server == nil {
		state.status = uiText("正在启动 Python 语言服务…")
		state.nodeDownload = &dictionaryProgress{invalidate: m.invalidator.Invalidate}
	}
	if action != "completion" {
		m.status = state.status
	}
	server, process, directory, desktop := state.server, state.process, m.dataDirectory, m.desktop
	progress := state.nodeDownload
	state.request = ui.NewEffect[ideLanguageResult, int](func(ctx context.Context) (ideLanguageResult, error) {
		reply := ideLanguageResult{action: action, server: server}
		if action == "control-click" {
			reply.action = "definition"
		}
		var err error
		if reply.server == nil {
			node, entry, err := preparePythonLanguage(ctx, directory, root, desktop, progress)
			if err != nil {
				return reply, err
			}
			reply.server, err = startPythonLanguageServer(process, directory, root, node, entry)
			if err != nil {
				return reply, err
			}
		}
		if err := reply.server.syncDocuments(docs); err != nil {
			return reply, err
		}
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		reply.completions, reply.locations, err = reply.server.query(ctx, reply.action, params)
		if err != nil || action != "control-click" {
			return reply, err
		}
		// A click on the declaration leads back to the places which call it.
		for _, location := range reply.locations {
			start, end := location.Range.Start, location.Range.End
			if start.Line == position.Line && end.Line == position.Line &&
				start.Character <= position.Character && position.Character < end.Character &&
				editorPathsEqual(path, lspURIPath(location.URI)) {
				if callers := pythonCallerLocations(ctx, reply.server, params); len(callers) > 0 {
					reply.action, reply.locations = "callers", callers
					return reply, nil
				}
				params["context"] = map[string]bool{"includeDeclaration": false}
				reply.action = "references"
				_, reply.locations, err = reply.server.query(ctx, reply.action, params)
				break
			}
		}
		return reply, err
	})
	m.invalidator.Invalidate()
}

func pythonCallerLocations(ctx context.Context, server *ideLanguageServer, position map[string]any) []lspLocation {
	var items []json.RawMessage
	if err := server.rpc.call(ctx, "textDocument/prepareCallHierarchy", position, &items); err != nil || len(items) == 0 {
		return nil
	}
	var item struct{ Kind int }
	if err := json.Unmarshal(items[0], &item); err != nil {
		return nil
	}
	switch item.Kind {
	case 6, 9, 12: // Method, constructor, function.
	default:
		return nil
	}
	var calls []struct {
		From       struct{ URI string }
		FromRanges []lspRange
	}
	if err := server.rpc.call(ctx, "callHierarchy/incomingCalls", map[string]json.RawMessage{"item": items[0]}, &calls); err != nil {
		return nil
	}
	var locations []lspLocation
	for _, call := range calls {
		for _, span := range call.FromRanges {
			locations = append(locations, lspLocation{URI: call.From.URI, Range: span})
			if len(locations) == 1000 {
				return locations
			}
		}
	}
	return locations
}

func (m *editorApp) updatePythonLanguage(c ui.C) {
	state := &m.ide.python
	if state.root != "" && m.workspaceToolbar.project != "" && m.projectRoot(state.root) != "" &&
		!strings.EqualFold(state.root, m.currentToolbarProject()) {
		state.stopLanguage()
	}
	if setup := state.install; setup != nil {
		ui.Effect(c.Part("install"), setup, 0)
		if _, err, done := setup.Take(); done {
			state.install = nil
			state.status = uiText("Python 开发组件已安装")
			if err != nil {
				state.status = err.Error()
			}
		}
	}
	if state.root != "" {
		hasPythonTab := false
		for _, tab := range m.tabs {
			if m.pythonTab(tab) && gitPathWithin(state.root, tab.doc.path) {
				hasPythonTab = true
				break
			}
		}
		if !hasPythonTab {
			state.releaseLanguage()
		}
	}
	if state.request == nil {
		if state.server != nil {
			remaining := time.Until(state.used.Add(pythonLanguageIdleTimeout))
			if remaining <= 0 {
				state.releaseLanguage()
			} else if canvas := c.Canvas(); canvas != nil {
				canvas.RequestFrameIn(remaining)
			}
		}
		return
	}
	ui.Effect(c.Part("request"), state.request, 0)
	reply, err, done := state.request.Take()
	if !done {
		if progress := state.nodeDownload; progress != nil {
			total, received := progress.total.Load(), progress.received.Load()
			if total > 0 {
				status := uiText("正在启动 Python 语言服务…")
				if received < total {
					status = fmt.Sprintf(uiText("正在下载 Node.js · %.1f / %.1f MiB"), float64(received)/(1<<20), float64(total)/(1<<20))
				}
				if m.status == state.status {
					m.status = status
				}
				state.status = status
			}
		}
		return
	}
	state.request, state.server = nil, reply.server
	state.nodeDownload = nil
	state.used = time.Now()
	if canvas := c.Canvas(); state.server != nil && canvas != nil {
		canvas.RequestFrameIn(pythonLanguageIdleTimeout)
	}
	if err != nil {
		if state.server == nil {
			state.stopLanguage()
		}
		state.status = err.Error()
		m.status = state.status
		return
	}
	if m.status == state.status {
		m.status = ""
	}
	state.status = uiText("Python 语言服务就绪")
	tab := state.tab
	state.tab = nil
	if tab == nil || m.active != tab || state.revision != tab.source.text.TrackEdits() ||
		state.caret != tab.source.text.ByteOffset(tab.source.text.Caret()) {
		return
	}
	if reply.action == "completion" {
		if len(reply.completions) > 0 {
			tab.source.showIDECompletion(reply.completions)
		} else {
			state.status = uiText("没有匹配的 Python 补全")
		}
		return
	}
	if reply.action == "definition" && len(reply.locations) == 0 {
		state.status = uiText("未找到 Python 定义")
		m.status = state.status
		return
	}
	if (reply.action == "definition" || reply.action == "callers") && len(reply.locations) == 1 {
		location := reply.locations[0]
		m.openIDELocation(location, lspURIPath(location.URI))
		return
	}
	state.referencesOpen, state.locations, state.list = true, reply.locations, ui.ListState{}
	state.referenceScroll = 0
	m.ide.dock.pythonUsages, m.ide.dock.frontendUsages = true, false
	m.showIDETool(ideUsages)
}

func (m *editorApp) installPythonTools(root string) {
	state := &m.ide.python
	if state.install != nil {
		return
	}
	state.status = uiText("正在安装 Python 开发组件…")
	data, desktop := m.dataDirectory, m.desktop
	state.install = ui.NewEffect[bool, int](func(ctx context.Context) (bool, error) {
		if desktop != nil {
			if !desktop.pythonTools.TryLock() {
				return false, errors.New(uiText("正在另一个窗口安装 Python 开发组件"))
			}
			defer desktop.pythonTools.Unlock()
		}
		ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		prefs, err := configuredPython(data, root)
		if err != nil {
			return false, err
		}
		python, launcher, err := prefs.interpreter(root)
		if err != nil {
			return false, err
		}
		node := findPythonNode(data, root)
		if node == "" {
			node, err = downloadPythonNode(ctx, data, &dictionaryProgress{})
			if err != nil {
				return false, err
			}
		}
		if err := installPyright(ctx, data, node); err != nil {
			return false, err
		}
		tools := pythonToolDirectory(data)
		target := filepath.Join(tools, "debugpy")
		args := append(launcher, "-m", "pip", "install", "--disable-pip-version-check", "--target", target, "debugpy==1.8.20")
		if uv, err := exec.LookPath(toolName("uv.exe")); err == nil && len(launcher) == 0 {
			python, args = uv, []string{"pip", "install", "--target", target, "--python", python, "debugpy==1.8.20"}
		}
		if err := runPythonToolInstaller(exec.CommandContext(ctx, python, args...), tools); err != nil {
			return false, err
		}
		return true, nil
	})
	m.invalidator.Invalidate()
}

func installPyright(ctx context.Context, data, node string) error {
	npm, err := npmCLIEntry(node)
	if err != nil {
		return err
	}
	tools := pythonToolDirectory(data)
	if err := os.MkdirAll(tools, 0700); err != nil {
		return err
	}
	command := exec.CommandContext(ctx, node, npm, "install", "--prefix", tools, "--registry=https://registry.npmjs.org",
		"--cache", filepath.Join(tools, "npm-cache"), "--ignore-scripts", "--no-fund", "--no-audit", "pyright@1.1.408")
	return runPythonToolInstaller(command, tools)
}

func runPythonToolInstaller(command *exec.Cmd, tools string) error {
	command.Dir, command.WaitDelay = tools, 2*time.Second
	configureCustomTool(command)
	logs := &ideBuildRun{}
	command.Stdout, command.Stderr = logs, logs
	if err := runEditorTool(command); err != nil {
		log, _, _ := logs.snapshot(0, 1500)
		return fmt.Errorf("%w %s", err, strings.TrimSpace(log))
	}
	return nil
}
