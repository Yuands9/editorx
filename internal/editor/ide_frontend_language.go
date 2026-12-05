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
	"sync"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	frontendIdleTimeout     = 3 * time.Minute
	frontendLiveIdleTimeout = 25 * time.Second
)

type ideFrontendServers struct {
	ts, vue *ideLanguageServer
	modules string
	tsdk    string
}

type ideFrontendReply struct {
	ideLanguageResult
	servers     ideFrontendServers
	diagnostics []frontendDiagnostic
	check       *frontendDocumentProblems
}

type ideFrontendLanguage struct {
	root, status     string
	process          context.Context
	cancel           context.CancelFunc
	servers          ideFrontendServers
	request          *ui.EffectState[ideFrontendReply, int]
	install          *ui.EffectState[bool, int]
	tab              *editorTab
	revision         uint64
	caret            int
	used             time.Time
	menu             bool
	locations        []lspLocation
	list             ui.ListState
	scroll           float32
	diagnosticsOnly  bool
	typeRequest      bool
	typeCheck        *frontendDocumentProblems
	afterTypeRequest func()
	checkingTab      *editorTab
	checkDrafts      []frontendDiagnosticDraft
	lint             *ui.EffectState[[]frontendDiagnostic, int]
	lintCheck        *frontendDocumentProblems
	format           *frontendFormatJob
	problemList      ui.ListState
	problemScroll    float32
}

func (s *ideFrontendLanguage) stop() {
	if s.cancel != nil {
		s.cancel()
	}
	if s.typeCheck != nil {
		s.typeCheck.typeStarted = false
		s.typeCheck = nil
	}
	s.root, s.process, s.cancel, s.servers, s.request, s.tab = "", nil, nil, ideFrontendServers{}, nil, nil
	s.typeRequest, s.afterTypeRequest, s.diagnosticsOnly = false, nil, false
}

func frontendLanguageID(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".js", ".cjs", ".mjs":
		return "javascript"
	case ".jsx":
		return "javascriptreact"
	case ".ts", ".cts", ".mts":
		return "typescript"
	case ".tsx":
		return "typescriptreact"
	case ".vue":
		return "vue"
	default:
		return ""
	}
}

func (m *editorApp) frontendTab(tab *editorTab) bool {
	return tab != nil && tab.protection == nil && tab.doc.path != "" && frontendLanguageID(tab.doc.path) != "" &&
		tab.largeText == nil && tab.office == nil && !tab.readOnlyPreview() && len(tab.source.text.CommittedString()) <= 4<<20
}

func frontendToolsDirectory(data string) string {
	if override := os.Getenv("EDITORX_FRONTEND_TOOLS"); filepath.IsAbs(override) {
		return override
	}
	return filepath.Join(data, "frontend-tools")
}

func findFrontendModules(root, data string) (string, error) {
	directories := []string{filepath.Join(frontendToolsDirectory(data), "node_modules")}
	if shim, err := exec.LookPath(toolName("typescript-language-server.cmd")); err == nil {
		directories = append(directories, filepath.Join(filepath.Dir(shim), "node_modules"), filepath.Dir(filepath.Dir(shim)))
		if resolved, err := filepath.EvalSymlinks(shim); err == nil {
			directories = append(directories, filepath.Dir(filepath.Dir(filepath.Dir(resolved))))
		}
	}
	for directory, depth := root, 0; depth < 7; depth++ {
		directories = append(directories, filepath.Join(directory, "node_modules"))
		parent := filepath.Dir(directory)
		if parent == directory {
			break
		}
		directory = parent
	}
	for _, modules := range directories {
		if info, err := os.Stat(filepath.Join(modules, "typescript-language-server", "lib", "cli.mjs")); err == nil && info.Mode().IsRegular() {
			return modules, nil
		}
	}
	return "", errors.New(uiText("请在前端语言工具菜单安装 TypeScript 和 Vue 语言组件。"))
}

func frontendProjectHasVue(root, path string) bool {
	for folder := filepath.Dir(path); gitPathWithin(root, folder); folder = filepath.Dir(folder) {
		var manifest struct{ Dependencies, DevDependencies map[string]string }
		if data, err := readTextAsset(filepath.Join(folder, "package.json"), 1<<20); err == nil {
			if json.Unmarshal(data, &manifest) == nil && (manifest.Dependencies["vue"] != "" || manifest.DevDependencies["vue"] != "") {
				return true
			}
		}
		if parent := filepath.Dir(folder); parent == folder {
			break
		}
	}
	return false
}

func startFrontendServer(ctx context.Context, root, entry string, options map[string]any, bridge *ideLanguageServer, preferredNode string, extra ...string) (*ideLanguageServer, error) {
	node, err := lookupIDERuntime(toolName("node.exe"), preferredNode)
	if err != nil {
		return nil, errors.New(uiText("未找到 Node.js，无法启动前端语言服务。"))
	}
	args := append([]string{entry, "--stdio"}, extra...)
	command := exec.CommandContext(ctx, node, args...)
	command.Dir, command.WaitDelay = root, 2*time.Second
	configureCustomTool(command)
	input, err := command.StdinPipe()
	if err != nil {
		return nil, err
	}
	output, err := command.StdoutPipe()
	if err != nil {
		input.Close()
		return nil, err
	}
	logs := &ideBuildRun{}
	command.Stderr = logs
	if err := startEditorTool(command); err != nil {
		input.Close()
		output.Close()
		return nil, err
	}
	folders := []lspFolder{{lspFileURI(root), filepath.Base(root)}}
	server := &ideLanguageServer{
		rpc: newIDEProtocol(output, input, false), ready: make(chan struct{}),
		documents: make(map[string]lspDocument), exited: make(chan struct{}),
		documentLanguage: func(uri string) string { return frontendLanguageID(lspURIPath(uri)) },
	}
	server.rpc.handle = func(method string, payload json.RawMessage) any {
		switch method {
		case "workspace/workspaceFolders":
			return folders
		case "workspace/configuration":
			var request struct{ Items []json.RawMessage }
			_ = json.Unmarshal(payload, &request)
			return make([]any, len(request.Items))
		}
		return nil
	}
	if bridge != nil {
		server.rpc.event = func(method string, payload json.RawMessage) {
			var args []json.RawMessage
			if method != "tsserver/request" || json.Unmarshal(payload, &args) != nil {
				return
			}
			wrapped := len(args) == 1
			if wrapped {
				if json.Unmarshal(args[0], &args) != nil {
					return
				}
			}
			if len(args) != 3 {
				return
			}
			go func() {
				call, cancel := context.WithTimeout(ctx, 15*time.Second)
				defer cancel()
				var response struct{ Body json.RawMessage }
				_ = bridge.rpc.call(call, "workspace/executeCommand", map[string]any{
					"command":   "typescript.tsserverRequest",
					"arguments": []any{args[1], args[2], map[string]any{"executionTarget": 0, "expectsResult": true}},
				}, &response)
				payload := []any{args[0], response.Body}
				if wrapped {
					payload = []any{payload}
				}
				_ = server.rpc.notify("tsserver/response", payload)
			}()
		}
	}
	go func() {
		server.rpc.read()
		_ = input.Close()
		_ = waitEditorTool(command)
		close(server.exited)
	}()
	init, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	err = server.rpc.call(init, "initialize", map[string]any{
		"processId": os.Getpid(), "rootUri": lspFileURI(root), "workspaceFolders": folders, "initializationOptions": options,
		"capabilities": map[string]any{
			"workspace": map[string]bool{"workspaceFolders": true, "configuration": true},
			"textDocument": map[string]any{"completion": map[string]any{"completionItem": map[string]bool{"snippetSupport": false}},
				"definition": map[string]bool{"linkSupport": true}},
		},
	}, nil)
	if err == nil {
		err = server.rpc.notify("initialized", map[string]any{})
	}
	if err != nil {
		_ = command.Cancel()
		logs, _, _ := logs.snapshot(0, 1500)
		return nil, fmt.Errorf("%w %s", err, strings.TrimSpace(logs))
	}
	close(server.ready)
	return server, nil
}

func frontendTypeScriptSDK(root, path, modules string) string {
	if sdk := vsCodeTypeScriptSDK(root); root != "" && sdk != "" {
		return sdk
	}
	for directory := filepath.Dir(path); gitPathWithin(root, directory); directory = filepath.Dir(directory) {
		sdk := filepath.Join(directory, "node_modules", "typescript", "lib")
		if info, err := os.Stat(filepath.Join(sdk, "tsserver.js")); err == nil && info.Mode().IsRegular() {
			return sdk
		}
		if directory == root || filepath.Dir(directory) == directory {
			break
		}
	}
	if modules != "" {
		return filepath.Join(modules, "typescript", "lib")
	}
	return ""
}

func (servers *ideFrontendServers) start(ctx context.Context, root, data, path string, interactive bool) error {
	tools := readIDERuntimeToolPaths(data, root)
	isVue := frontendLanguageID(path) == "vue"
	if servers.ts == nil {
		modules, err := findFrontendModules(root, data)
		if err != nil {
			return err
		}
		tsdk := firstRuntimePath(tools["TypeScript SDK"], frontendTypeScriptSDK(root, path, modules))
		fallback := filepath.Join(modules, "typescript", "lib")
		tsserver := map[string]string{
			"fallbackPath":    filepath.Join(fallback, "tsserver.js"),
			"useSyntaxServer": "never",
		}
		if tsdk != fallback {
			tsserver["path"] = filepath.Join(tsdk, "tsserver.js")
		}
		options := map[string]any{
			"hostInfo": applicationIDEName, "disableAutomaticTypingAcquisition": true,
			"maxTsServerMemory": 768, "tsserver": tsserver,
		}
		var vuePlugin string
		plugin := filepath.Join(modules, "@vue", "typescript-plugin")
		if isVue || frontendProjectHasVue(root, path) {
			if _, err := os.Stat(filepath.Join(plugin, "package.json")); err == nil {
				vuePlugin = plugin
				options["plugins"] = []map[string]any{{"name": "@vue/typescript-plugin", "location": plugin, "languages": []string{"vue"}}}
			}
		}
		if interactive {
			servers.ts, err = startFrontendServer(ctx, root, filepath.Join(modules, "typescript-language-server", "lib", "cli.mjs"), options, nil, tools["Node.js"])
		} else {
			servers.ts, err = startFrontendTypeServer(ctx, root, tsdk, vuePlugin, tools["Node.js"])
		}
		if err != nil {
			return err
		}
		servers.modules, servers.tsdk = modules, tsdk
	}
	if isVue && interactive && servers.vue == nil {
		entry := filepath.Join(servers.modules, "@vue", "language-server", "bin", "vue-language-server.js")
		if _, err := os.Stat(entry); err != nil {
			return errors.New(uiText("请在前端语言工具菜单安装 TypeScript 和 Vue 语言组件。"))
		}
		var err error
		servers.vue, err = startFrontendServer(ctx, root, entry, nil, servers.ts, tools["Node.js"], "--tsdk="+servers.tsdk)
		return err
	}
	return nil
}

func (m *editorApp) requestFrontend(action string) {
	tab, state := m.active, &m.ide.frontend
	if state.install != nil || !m.frontendTab(tab) || tab.source.text.CompositionActive() || m.editorSplit != nil {
		return
	}
	if state.request != nil {
		if state.typeRequest && action != "diagnostics" {
			revision, caret := tab.source.text.TrackEdits(), tab.source.text.Caret()
			state.afterTypeRequest = func() {
				if m.active == tab && tab.source.text.TrackEdits() == revision && tab.source.text.Caret() == caret {
					m.requestFrontend(action)
				}
			}
		}
		return
	}
	root := m.projectRoot(tab.doc.path)
	if root == "" {
		root = filepath.Dir(tab.doc.path)
	}
	if !strings.EqualFold(state.root, root) {
		state.stop()
	}
	if state.servers.ts != nil {
		select {
		case <-state.servers.ts.rpc.done:
			state.stop()
		default:
		}
	}
	var exiting <-chan struct{}
	if action != "diagnostics" && state.servers.ts != nil && state.servers.ts.rpc.tsserver {
		exiting = state.servers.ts.exited
		state.stop()
	}
	if state.cancel == nil {
		state.root = root
		state.process, state.cancel = context.WithCancel(context.Background())
		state.diagnosticsOnly = action == "diagnostics"
	} else if action != "diagnostics" {
		state.diagnosticsOnly = false
	}
	path, source := tab.doc.path, tab.source.text.CommittedString()
	var check *frontendDocumentProblems
	if action == "diagnostics" {
		check = tab.frontendProblems
	}
	uri := lspFileURI(path)
	caret, revision := tab.source.text.ByteOffset(tab.source.text.Caret()), tab.source.text.TrackEdits()
	docs := []lspDocument{{uri, source, revision}}
	remaining := (8 << 20) - len(source)
	for _, other := range m.tabs {
		if other == tab || other.pendingText != nil || len(docs) >= 64 || !m.frontendTab(other) || !gitPathWithin(root, other.doc.path) ||
			(action == "diagnostics" && !other.modified()) {
			continue
		}
		value := other.source.text.CommittedString()
		if len(value) <= remaining {
			docs = append(docs, lspDocument{lspFileURI(other.doc.path), value, other.source.text.TrackEdits()})
			remaining -= len(value)
		}
	}
	params := map[string]any{"textDocument": map[string]string{"uri": uri}, "position": lspPositionAt(source, caret)}
	if action == "references" {
		params["context"] = map[string]bool{"includeDeclaration": false}
	}
	state.tab, state.revision, state.caret, state.used = tab, revision, caret, time.Now()
	state.status = uiText("正在查询前端语言服务…")
	if state.servers.ts == nil {
		state.status = uiText("正在启动前端语言服务…")
	}
	servers, process, directory := state.servers, state.process, m.dataDirectory
	state.typeRequest = action == "diagnostics"
	state.typeCheck = check
	state.request = ui.NewEffect[ideFrontendReply, int](func(ctx context.Context) (ideFrontendReply, error) {
		reply := ideFrontendReply{ideLanguageResult: ideLanguageResult{action: action}, servers: servers, check: check}
		if exiting != nil {
			select {
			case <-exiting:
			case <-ctx.Done():
				return reply, ctx.Err()
			}
		}
		if err := reply.servers.start(process, root, directory, path, action != "diagnostics"); err != nil {
			return reply, err
		}
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if err := reply.servers.ts.syncFrontendTypeDocuments(ctx, root, docs); err != nil {
			return reply, err
		}
		if action == "diagnostics" {
			var err error
			reply.diagnostics, err = frontendTypeDiagnostics(ctx, reply.servers.ts, path)
			reply.diagnostics = setFrontendDiagnosticSpans(source, reply.diagnostics)
			return reply, err
		}
		if vue := reply.servers.vue; frontendLanguageID(path) == "vue" && vue != nil {
			var vueDocs []lspDocument
			for _, doc := range docs {
				if frontendLanguageID(lspURIPath(doc.uri)) == "vue" {
					vueDocs = append(vueDocs, doc)
				}
			}
			if err := vue.syncDocuments(vueDocs); err != nil {
				return reply, err
			}
			items, locations, err := vue.query(ctx, action, params)
			if err == nil && (len(items) > 0 || len(locations) > 0) {
				reply.completions, reply.locations = items, locations
				return reply, nil
			}
		}
		var err error
		reply.completions, reply.locations, err = reply.servers.ts.query(ctx, action, params)
		return reply, err
	})
	m.invalidator.Invalidate()
}

func (m *editorApp) updateFrontendLanguage(c ui.C) {
	state := &m.ide.frontend
	if state.cancel != nil {
		open := false
		for _, tab := range m.tabs {
			if m.frontendTab(tab) && gitPathWithin(state.root, tab.doc.path) {
				open = true
				break
			}
		}
		idle := frontendIdleTimeout
		if state.diagnosticsOnly {
			idle = frontendLiveIdleTimeout
		}
		if left := time.Until(state.used.Add(idle)); !open || state.request == nil && left <= 0 {
			state.stop()
		} else if canvas := c.Canvas(); state.request == nil && canvas != nil {
			canvas.RequestFrameIn(left)
		}
	}
	if setup := state.install; setup != nil {
		ui.Effect(c.Part("install"), setup, 0)
		if _, err, done := setup.Take(); done {
			state.install = nil
			state.status = uiText("前端语言组件已安装。")
			if err != nil {
				state.status = err.Error()
			} else if state.checkingTab != nil {
				state.checkingTab.frontendProblems = nil
			}
		}
	}
	if state.request == nil {
		return
	}
	ui.Effect(c.Part("request"), state.request, 0)
	reply, err, done := state.request.Take()
	if !done {
		return
	}
	state.request, state.servers, state.used = nil, reply.servers, time.Now()
	if reply.action == "diagnostics" {
		state.finishTypeDiagnostics(reply, err)
		state.typeCheck = nil
		state.status, state.typeRequest = uiText("前端语言服务就绪"), false
		if err != nil {
			state.status = err.Error()
		}
		if follow := state.afterTypeRequest; follow != nil {
			state.afterTypeRequest = nil
			follow()
		}
		return
	}
	if err != nil {
		state.status = err.Error()
		m.status = state.status
		return
	}
	state.status = uiText("前端语言服务就绪")
	tab := state.tab
	if tab == nil || m.active != tab || tab.source.text.TrackEdits() != state.revision ||
		tab.source.text.ByteOffset(tab.source.text.Caret()) != state.caret {
		return
	}
	if reply.action == "completion" {
		if len(reply.completions) != 0 {
			tab.source.showIDECompletion(reply.completions)
		} else {
			m.status = uiText("没有匹配的前端补全")
		}
		return
	}
	if reply.action == "definition" && len(reply.locations) == 1 {
		location := reply.locations[0]
		m.openIDELocation(location, lspURIPath(location.URI))
		return
	}
	if len(reply.locations) == 0 {
		m.status = uiText("没有找到前端代码位置")
		return
	}
	state.locations, state.list, state.scroll = reply.locations, ui.ListState{}, 0
	m.ide.dock.frontendUsages, m.ide.dock.pythonUsages = true, false
	m.showIDETool(ideUsages)
}

func (m *editorApp) frontendIDEKey(event gfx.KeyEvent) bool {
	if !m.frontendTab(m.active) {
		return false
	}
	switch {
	case event.Key == gfx.KeyF9 && event.Modifiers == 0:
		m.toggleIDEBreakpoint(m.active, &m.ide.browser.state)
	case event.Key == gfx.KeyF5 && event.Modifiers == 0:
		if m.ide.browser.state.thread != 0 {
			m.runIDEDebugCommand(&m.ide.browser.state, "continue")
		} else {
			m.showBrowserDebug()
		}
	case event.Key == gfx.KeyF10 && event.Modifiers == 0 && m.ide.browser.state.thread != 0:
		m.runIDEDebugCommand(&m.ide.browser.state, "next")
	case event.Key == gfx.KeyF11 && event.Modifiers == 0 && m.ide.browser.state.thread != 0:
		m.runIDEDebugCommand(&m.ide.browser.state, "stepIn")
	case event.Key == gfx.KeyF12 && event.Modifiers == 0:
		m.requestFrontend("definition")
	case event.Key == gfx.KeyF12 && event.Modifiers == gfx.ModifierShift,
		event.Key == gfx.KeyF7 && event.Modifiers == gfx.ModifierAlt:
		m.requestFrontend("references")
	default:
		return false
	}
	return true
}

func (m *editorApp) frontendCodeMenu(c ui.C, items *ui.MenuItems) {
	s := &m.ide.frontend
	disabled := !m.frontendTab(m.active) || s.install != nil || s.request != nil && !s.typeRequest
	for _, item := range []struct{ label, action string }{
		{"代码补全", "completion"}, {"跳转到定义", "definition"}, {"查找用法", "references"},
	} {
		if items.Item(m.menuText(item.label)).Disabled(disabled).Clicked() {
			c.After(func() { m.requestFrontend(item.action) })
		}
	}
	items.Separator()
	canFormat := m.frontendTab(m.active) && m.active.savingText == nil && s.format == nil
	if items.Item(uiText("使用 Prettier 格式化")).Keys(ui.Alt|ui.Shift, "f").Disabled(!canFormat).Clicked() {
		c.After(m.requestFrontendFormat)
	}
	if items.Item(uiText("安装前端语言组件…")).Disabled(s.install != nil || s.request != nil).Clicked() {
		c.After(m.installFrontendTools)
	}
	if items.Item(uiText("停止前端语言服务")).Disabled(s.cancel == nil).Clicked() {
		c.After(s.stop)
	}
}

var frontendInstall sync.Mutex

func (m *editorApp) installFrontendTools() {
	state := &m.ide.frontend
	if state.install != nil || state.request != nil {
		return
	}
	data := m.dataDirectory
	if data == "" {
		return
	}
	state.stop()
	state.status = uiText("正在安装前端语言组件…")
	state.install = ui.NewEffect[bool, int](func(ctx context.Context) (bool, error) {
		if !frontendInstall.TryLock() {
			return false, errors.New(uiText("正在另一个窗口安装前端语言组件。"))
		}
		defer frontendInstall.Unlock()
		ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		node, err := exec.LookPath(toolName("node.exe"))
		if err != nil {
			return false, errors.New(uiText("未找到 Node.js，无法启动前端语言服务。"))
		}
		npm, err := npmCLIEntry(node)
		if err != nil {
			return false, err
		}
		tools := frontendToolsDirectory(data)
		if err := os.MkdirAll(tools, 0700); err != nil {
			return false, err
		}
		command := exec.CommandContext(ctx, node, npm, "install", "--prefix", tools,
			"--registry=https://registry.npmjs.org", "--ignore-scripts", "--no-fund", "--no-audit",
			"typescript@6.0.3", "typescript-language-server@6.1.0", "@vue/language-server@3.3.14", "@vue/typescript-plugin@3.3.14")
		command.Dir, command.WaitDelay = tools, 2*time.Second
		configureCustomTool(command)
		logs := &ideBuildRun{}
		command.Stdout, command.Stderr = logs, logs
		err = runEditorTool(command)
		if err != nil {
			log, _, _ := logs.snapshot(0, 1500)
			return false, fmt.Errorf("%w %s", err, strings.TrimSpace(log))
		}
		return true, nil
	})
	m.invalidator.Invalidate()
}
