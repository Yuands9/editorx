package editor

import (
	"context"
	"fmt"
	"github.com/vivaui/viva/keymap"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

type ideJavaState struct {
	assistance                *javaAssistance
	refactor                  *javaRefactorDialog
	refactorUndo              []javaRefactorUndoFile
	index                     *javaSourceIndex
	indexIdleAt               time.Time
	recent                    recentJavaProject
	inspection                ideJavaInspection
	looseDirectory, looseRoot string
	warmRoot                  string
	warm                      *ui.EffectState[ideJavaWarmResult, int]
	warmProgress              *javaIndexProgress
	cacheRoot                 string
	cacheJob                  *ui.EffectState[string, int]
	cacheNext                 *javaIndexCacheWrite
	afterWarm                 func()
	structureOpen             bool
	structure                 javaStructureState
	routeQuery                ui.Field
	routeMethod               string
	routeFilter               [2]string
	routeFilterReady          bool
	routeMatches              []int
	menu                      bool
	panel, status, root       string
	settings                  ideJavaSettings
	settingsRead              bool
	config                    *ideJavaConfig
	server                    *ideLanguageServer
	cancel                    context.CancelFunc
	request                   *ui.EffectState[ideLanguageResult, int]
	dependency                *ui.EffectState[javaDependency, int]
	tab                       *editorTab
	revision                  uint64
	caret                     int
	locations                 []lspLocation
	locationList              ui.ListState
	locationScroll            float32
	routeList                 ui.ListState
	routeScroll               float32
	routes                    []javaSourceRoute
	debug                     ideDebugState
	debugTools                *javaDebugToolsDialog
}

type javaDependency struct {
	location lspLocation
	name     string
	source   string
}

type ideLanguageResult struct {
	assistance  *javaAssistance
	index       *javaSourceIndex
	cache       *javaIndexCacheWrite
	dependency  javaDependency
	action      string
	server      *ideLanguageServer
	completions []lspCompletionItem
	locations   []lspLocation
	routes      []javaSourceRoute
	session     *ideDebugSession
}

func (state *ideJavaState) stop() {
	state.debug.stop()
	if cancel := state.cancel; cancel != nil {
		if server := state.server; server != nil {
			go func() { defer cancel(); server.shutdown() }()
		} else {
			cancel()
		}
	}
	state.server, state.cancel, state.request, state.dependency = nil, nil, nil, nil
	state.root, state.tab, state.index, state.recent = "", nil, nil, recentJavaProject{}
	state.indexIdleAt = time.Time{}
	state.structure = javaStructureState{}
	state.inspection = ideJavaInspection{}
	state.warmRoot, state.warm, state.warmProgress, state.afterWarm = "", nil, nil, nil
}

func (m *editorApp) javaTab(tab *editorTab) bool {
	return tab != nil && tab.protection == nil && tab.doc.path != "" && strings.EqualFold(filepath.Ext(tab.doc.path), ".java") &&
		tab.largeText == nil && tab.office == nil && !tab.readOnlyPreview() && len(tab.source.text.CommittedString()) <= 4<<20
}

func (m *editorApp) javaProject(tab *editorTab) string {
	if root := m.projectRoot(tab.doc.path); root != "" {
		return root
	}
	directory := filepath.Dir(tab.doc.path)
	state := &m.ide.java
	if directory == state.looseDirectory {
		return state.looseRoot
	}
	// A file opened directly can still have callers in sibling packages or modules.
	root := directory
	foundModule := false
	for dir := directory; filepath.Dir(dir) != dir; dir = filepath.Dir(dir) {
		parent := filepath.Dir(dir)
		if strings.EqualFold(filepath.Base(dir), "java") &&
			(strings.EqualFold(filepath.Base(parent), "main") || strings.EqualFold(filepath.Base(parent), "test")) &&
			strings.EqualFold(filepath.Base(filepath.Dir(parent)), "src") {
			module := filepath.Dir(filepath.Dir(parent))
			if filepath.Dir(module) != module && !foundModule {
				root = module
			}
		}
		if pom, err := readMavenPom(mavenPomPath(dir)); err == nil {
			if !foundModule || slices.ContainsFunc(pom.Modules, func(module string) bool {
				return strings.EqualFold(filepath.Join(dir, filepath.FromSlash(strings.TrimSpace(module))), root)
			}) {
				root, foundModule = dir, true
			}
		}
		if _, err := os.Stat(filepath.Join(dir, "settings.gradle")); err == nil {
			root = dir
			break
		}
		if _, err := os.Stat(filepath.Join(dir, "settings.gradle.kts")); err == nil {
			root = dir
			break
		}
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			break
		}
	}
	state.looseDirectory, state.looseRoot = directory, root
	return root
}

func (m *editorApp) javaSettings() (ideJavaSettings, error) {
	state := &m.ide.java
	if !state.settingsRead {
		prefs, err := readIDEJavaSettings(m.dataDirectory)
		if err != nil {
			return prefs, err
		}
		state.settings, state.settingsRead = prefs, true
	}
	return state.settings, nil
}

func (m *editorApp) requestJava(action string) {
	m.requestJavaSource(action)
}

func (m *editorApp) updateIDEJava(c ui.C) {
	s := &m.ide.java
	if s.structure.path != "" && (m.active == nil || m.active.doc.path != s.structure.path) {
		s.structure = javaStructureState{}
	}
	m.updateJavaDebug(c.Part("debug"))
	if request := s.dependency; request != nil {
		ui.Effect(c.Part("dependency"), request, 0)
		if result, err, ready := request.Take(); ready {
			s.dependency = nil
			if err != nil || result.source == "" {
				s.status = uiText("无法打开 Java 依赖源码")
			} else {
				if uri, err := url.Parse(result.location.URI); err == nil {
					name := strings.TrimSuffix(filepath.Base(uri.Path), ".class") + ".java"
					result.name = name
					m.openJavaDependency(result)
				}
			}
		}
	}
	requestedRoot := m.javaSymbolRoot()
	var departing recentJavaProject
	if s.root != "" && m.workspaceToolbar.project != "" &&
		m.projectRoot(s.root) != "" && !editorPathsEqual(s.root, requestedRoot) && s.debug.session == nil && s.debug.starting == nil {
		if s.index != nil && (!m.javaTab(m.active) || s.index.sourceBytes <= javaRecentIndexLimit) {
			departing = recentJavaProject{index: s.index, until: time.Now().Add(javaIndexIdleTimeout)}
			if s.inspection.job == nil && s.inspection.catalog != nil && s.inspection.index == s.index && s.inspection.result.index != nil {
				departing.inspection = s.inspection
			}
		}
		recent := s.recent
		s.stop()
		s.status = ""
		s.recent = recent
	}
	if s.index == nil && s.recent.index != nil && editorPathsEqual(s.recent.index.root, requestedRoot) && time.Now().Before(s.recent.until) {
		s.root, s.index, s.inspection = requestedRoot, s.recent.index, s.recent.inspection
		s.recent = recentJavaProject{}
	}
	if departing.index != nil {
		s.recent = departing
	}
	m.updateJavaIndexWarm(c.Part("warm"))
	defer m.updateJavaIndexCache(c.Part("cache"))
	defer m.releaseIdleJavaIndex(c)
	if s.request == nil {
		return
	}
	ui.Effect(c, s.request, 0)
	reply, err, done := s.request.Take()
	if !done {
		return
	}
	s.request = nil
	s.server = reply.server
	if err != nil {
		if s.server == nil {
			s.stop()
		}
		s.status = err.Error()
		if reply.action == "callers" || reply.action == "definition" || reply.action == "control-click" {
			m.status = s.status
		}
		if reply.action == "debug" {
			s.debug.status = s.status
		}
		return
	}
	s.status = uiText("原生源码索引就绪")
	if reply.index != nil {
		s.index = reply.index
		s.status = fmt.Sprintf(uiText("原生索引 · %d 个 Java 文件"), len(s.index.files))
		if s.index.skipped > 0 {
			s.status += fmt.Sprintf(uiText(" · %d 个文件未能索引"), s.index.skipped)
		}
	}
	s.queueIndexCache(reply.cache)
	if reply.action == "routes" {
		s.panel = "routes"
		if reply.index != nil {
			s.routes = reply.routes
			s.routeFilterReady = false
		}
		m.showIDETool(ideEndpoints)
		return
	}
	if reply.session != nil {
		s.debug.session = reply.session
		s.debug.status = uiText("已附加 Java 进程，等待断点")
		return
	}
	tab := s.tab
	s.tab = nil
	if tab == nil || m.active != tab || tab.source.text.TrackEdits() != s.revision || tab.source.text.ByteOffset(tab.source.text.Caret()) != s.caret {
		return
	}
	if reply.action == "completion" {
		if len(reply.completions) == 0 {
			s.status = uiText("没有匹配的 Java 补全")
			return
		}
		tab.source.showIDECompletion(reply.completions)
		return
	}
	if reply.assistance != nil {
		reply.assistance.tab = tab
		s.assistance = reply.assistance
		return
	}
	if reply.dependency.source != "" {
		m.openJavaDependency(reply.dependency)
		return
	}
	if reply.action != "callers" && reply.action != "references" && len(reply.locations) == 0 {
		if reply.action == "mapper-definition" {
			s.status = uiText("没有找到 Mapper 语句对应的 Java 方法")
		} else if reply.action == "spring-injection" {
			s.status = uiText("没有找到 Spring 注入候选")
		} else {
			s.status = uiText("没有找到 Java 位置")
		}
		return
	}
	if reply.action != "references" && reply.action != "callers" && len(reply.locations) == 1 {
		m.openJavaLocation(reply.locations[0])
		return
	}
	s.panel, s.locations, s.locationList = "references", reply.locations, ui.ListState{}
	s.locationScroll = 0
	if reply.action == "references" {
		s.panel = "usages"
	}
	if reply.action == "callers" {
		s.panel = "callers"
		switch len(s.locations) {
		case 0:
			s.status = uiText("当前源码中未找到此方法的调用位置")
			m.status = s.status
		case 1:
			m.openJavaLocation(s.locations[0])
			return
		}
	}
	m.ide.dock.pythonUsages, m.ide.dock.frontendUsages = false, false
	m.showIDETool(ideUsages)
}

func (p *editorPane) applyIDECompletion(s *editorCompletion, index int) bool {
	item := s.lspEdits[index]
	type offsetEdit struct {
		start, end int
		value      string
		main       bool
	}
	value := p.text.CommittedString()
	replacement := item.InsertText
	if replacement == "" {
		replacement = strings.TrimSpace(item.Label)
	}
	first, last := s.start, s.end
	if first < 0 || last < first {
		first, last = s.caret, s.caret
	}
	if item.TextEdit != nil {
		var ok bool
		first, ok = lspPositionOffset(value, item.TextEdit.Range.Start)
		if !ok {
			return false
		}
		last, ok = lspPositionOffset(value, item.TextEdit.Range.End)
		if !ok || last < first {
			return false
		}
		replacement = item.TextEdit.NewText
	}
	edits := []offsetEdit{{first, last, replacement, true}}
	for _, edit := range item.Additional {
		from, ok := lspPositionOffset(value, edit.Range.Start)
		to, valid := lspPositionOffset(value, edit.Range.End)
		if !ok || !valid || to < from {
			return false
		}
		edits = append(edits, offsetEdit{from, to, edit.NewText, false})
	}
	slices.SortStableFunc(edits, func(a, b offsetEdit) int { return a.start - b.start })
	start, end := edits[0].start, edits[0].start
	var output strings.Builder
	caret := 0
	for _, edit := range edits {
		if edit.start < end {
			return false
		}
		output.WriteString(value[end:edit.start])
		output.WriteString(edit.value)
		if edit.main {
			caret = start + output.Len()
		}
		end = edit.end
	}
	p.text.BreakUndoGroup()
	p.text.ReplaceRange(text.Range{Start: p.text.RuneIndex(start), End: p.text.RuneIndex(end)}, output.String())
	p.text.MoveTo(p.text.RuneIndex(caret), false)
	p.text.BreakUndoGroup()
	return true
}

func (m *editorApp) openJavaDependency(dependency javaDependency) {
	origin := m.currentLocation()
	tab := m.addTab(document{saved: dependency.source, eol: "LF"}, dependency.name)
	tab.linked, tab.source.readOnly, tab.source.view.Snapshot.ReadOnly = true, true, true
	_ = m.revealTextLine(tab, dependency.location.Range.Start.Line+1)
	offset, ok := lspPositionOffset(tab.source.text.CommittedString(), dependency.location.Range.Start)
	if ok {
		tab.source.text.MoveTo(tab.source.text.RuneIndex(offset), false)
	}
	next := m.currentLocation()
	if origin.tabID != 0 && next.tabID != 0 && next != origin {
		if ok {
			next.symbol = navigationSymbolAt(tab, offset)
		}
		m.navigation.addJump(origin, next)
		m.navigation.last = next
	}
}

func (m *editorApp) openJavaLocation(location lspLocation) {
	path := lspURIPath(location.URI)
	if path == "" {
		state := &m.ide.java
		if server := state.server; server != nil && strings.HasPrefix(location.URI, "jdt://") {
			state.dependency = ui.NewEffect[javaDependency, int](func(ctx context.Context) (javaDependency, error) {
				ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
				defer cancel()
				result := javaDependency{location: location}
				err := server.rpc.call(ctx, "java/classFileContents", map[string]any{"textDocument": map[string]string{"uri": location.URI}}, &result.source)
				return result, err
			})
			m.invalidator.Invalidate()
		} else {
			state.status = uiText("无法打开 Java 依赖源码")
		}
		return
	}
	m.openIDELocation(location, path)
}

func (m *editorApp) openIDELocation(location lspLocation, path string) {
	if path == "" {
		return
	}
	origin := m.currentLocation()
	m.loadTextFile(path, "", func(tab *editorTab) {
		if tab == nil || tab.protection != nil || tab.largeText != nil || tab.office != nil || tab.readOnlyPreview() {
			return
		}
		_ = m.revealTextLine(tab, location.Range.Start.Line+1)
		value := tab.source.text.CommittedString()
		offset, ok := lspPositionOffset(value, location.Range.Start)
		if ok {
			tab.source.text.MoveTo(tab.source.text.RuneIndex(offset), false)
			m.focusNavigationSource(tab).view.Code.Reveal(offset)
		}
		next := m.currentLocation()
		if origin.tabID != 0 && next.tabID != 0 && next != origin {
			if ok && m.ide != nil && (m.javaTab(tab) || m.pythonTab(tab) || m.frontendTab(tab) || m.mybatisXMLTab(tab)) {
				next.symbol = navigationSymbolAt(tab, offset)
			}
			m.navigation.addJump(origin, next)
			m.navigation.last = next
		}
	})
}

func sourceSymbolRune(r rune) bool {
	return completionWord(r) || r == '$' || unicode.IsMark(r)
}

func navigationSymbolAt(tab *editorTab, offset int) navigationSymbol {
	editor := tab.source.text
	value := editor.CommittedString()
	span := text.Span{Start: offset, End: offset}
	if strings.EqualFold(filepath.Ext(tab.doc.path), ".xml") {
		_, id := mybatisStatementAt(value[offset:])
		span.Start, span.End = offset+id.Start, offset+id.End
	} else {
		for _, r := range value[offset:] {
			if !sourceSymbolRune(r) {
				break
			}
			span.End += utf8.RuneLen(r)
		}
	}
	if span.Start == span.End {
		return navigationSymbol{}
	}
	return navigationSymbol{name: strings.Clone(value[span.Start:span.End]), span: span, revision: editor.TrackEdits()}
}

func (m *editorApp) controlClickSource(tab *editorTab, offset int, pastLine bool) bool {
	if m.ide == nil || m.active != tab || tab.source.text.CompositionActive() {
		return false
	}
	editor := tab.source.text
	value := editor.CommittedString()
	if offset < 0 || offset > len(value) {
		return false
	}
	if pastLine && m.openGitBlameCommit(tab, strings.Count(value[:offset], "\n")) {
		return true
	}
	next, _ := utf8.DecodeRuneInString(value[offset:])
	prior, priorSize := utf8.DecodeLastRuneInString(value[:offset])
	blank := pastLine || (!sourceSymbolRune(prior) && (offset == len(value) || unicode.IsSpace(next)))
	python := m.pythonTab(tab)
	nav := &m.navigation
	if nav.index > 0 && nav.index < len(nav.points) {
		point := nav.points[nav.index]
		if symbol := point.symbol; point.tabID == tab.id && symbol.name != "" {
			if blank {
				m.navigateLocation(-1)
				return true
			}
			if edits, _, ok := editor.EditsSince(symbol.revision, nil); ok && !python {
				span := symbol.span
				for _, edit := range edits {
					if edit.Start+edit.Removed <= span.Start {
						delta := edit.Inserted - edit.Removed
						span.Start += delta
						span.End += delta
					} else if edit.Start < span.End {
						span = text.Span{}
						break
					}
				}
				if span.Start <= offset && offset <= span.End && span.End <= len(value) && value[span.Start:span.End] == symbol.name {
					m.navigateLocation(-1)
					return true
				}
			}
		}
	}
	mapper, frontend, java := m.mybatisXMLTab(tab), m.frontendTab(tab), m.javaTab(tab)
	if !python && !mapper && !frontend && !java || m.editorSplit != nil && !java && !python {
		return false
	}
	if pastLine {
		return false
	}
	if mapper {
		if _, method := mybatisMapperAt(value, offset); method == "" {
			return false
		}
		editor.MoveTo(editor.RuneIndex(offset), false)
		m.focusNavigationSource(tab)
		m.requestJavaSource("mapper-definition")
		return true
	}
	if !sourceSymbolRune(next) && !sourceSymbolRune(prior) {
		return false
	}
	if python && m.ide.python.request != nil {
		return true
	}
	if !sourceSymbolRune(next) {
		offset -= priorSize
	}
	editor.MoveTo(editor.RuneIndex(offset), false)
	m.focusNavigationSource(tab)
	switch {
	case frontend:
		m.requestFrontend("definition")
	case python:
		m.requestPython("control-click")
	default:
		m.requestJava("control-click")
	}
	return true
}

func (m *editorApp) ideJavaKey(event gfx.KeyEvent) bool {
	if event.Key == gfx.KeyF12 && event.Modifiers == 0 && m.mybatisXMLTab(m.active) {
		m.requestJavaSource("mapper-definition")
		return true
	}
	if !m.javaTab(m.active) && m.ide.java.debug.session == nil {
		return false
	}
	switch {
	case event.Key == gfx.KeyF12 && event.Modifiers == 0:
		m.requestJava("definition")
	case event.Key == gfx.KeyF12 && event.Modifiers == gfx.ModifierShift,
		event.Key == gfx.KeyF7 && event.Modifiers == gfx.ModifierAlt:
		m.requestJava("references")
	default:
		return false
	}
	return true
}

func (m *editorApp) javaCodeMenu(c ui.C, menu *ui.MenuItems) {
	s := &m.ide.java
	enabled := m.javaTab(m.active) && s.request == nil
	for _, action := range []struct{ label, kind string }{
		{"Java 补全", "completion"}, {"跳转到 Java 定义", "definition"}, {"查找 Java 引用", "references"}, {"跳转到 Java 实现", "implementation"}, {"跳到 Spring 注入实现", "spring-injection"},
		{"快速修复", "quick-fix"}, {"方法参数", "parameters"}, {"快速文档", "documentation"}, {"跳到父方法", "super"}, {"调用层次", "hierarchy"},
	} {
		item := menu.Item(uiText(action.label)).Disabled(!enabled)
		if action.kind == "implementation" {
			item = m.shortcutMenu(item, shortcutJavaImplementation)
		}
		if item.Clicked() {
			c.After(func() { m.requestJava(action.kind) })
		}
	}
	if menu.Item(uiText("整理 Java 导入")).Keys(keymap.Primary|ui.Alt, "o").Disabled(!enabled).Clicked() {
		c.After(m.optimizeJavaImports)
	}
	menu.Sub(uiText("Java 重构"), func(items *ui.MenuItems) {
		for _, action := range []struct {
			title, kind, key string
			modifiers        gfx.Modifiers
		}{{"重命名 Java 方法", "rename", "f6", ui.Shift}, {"提取 Java 方法", "extract", "m", keymap.Primary | ui.Alt}, {"更改方法签名", "signature", "f6", keymap.Primary}} {
			if items.Item(uiText(action.title)).Keys(action.modifiers, action.key).Clicked() {
				c.After(func() { m.openJavaRefactor(action.kind) })
			}
		}
		if items.Item(uiText("撤销上次 Java 重构")).Disabled(len(s.refactorUndo) == 0).Clicked() {
			c.After(m.undoJavaRefactor)
		}
	}).Disabled(!enabled)
	if test, ok := m.mavenReactorTestAtCaret(); ok {
		if menu.Item(uiText("运行当前测试及其模块依赖")).Icon(runTaskIcon).Disabled(!enabled).Clicked() {
			c.After(func() { m.runJavaTest(test) })
		}
	}
	menu.Separator()
	if m.shortcutMenu(menu.Item(uiText("搜索 Java 类和方法")).Disabled(m.javaSymbolRoot() == ""), shortcutJavaSymbols).Clicked() {
		c.After(m.openJavaSymbols)
	}
	if m.shortcutMenu(menu.Item(uiText("当前 Java 文件结构")).Disabled(!m.javaTab(m.active) || m.editorSplit != nil), shortcutOutline).Clicked() {
		c.After(m.toggleJavaStructure)
	}
	if menu.Item(uiText("按 URL 查接口")).Disabled(s.request != nil || m.currentToolbarProject() == "").Clicked() {
		c.After(func() { m.requestJava("routes") })
	}
	if menu.Item(uiText("JDK 设置")).Clicked() {
		c.After(m.openIDEJavaSettings)
	}
	if s.request != nil {
		if menu.Item(uiText("取消索引查询")).Clicked() {
			c.After(func() { s.stop(); s.status = uiText("索引查询已取消") })
		}
	}
	if s.status != "" {
		menu.Separator()
		menu.Label(strings.SplitN(s.status, "\n", 2)[0])
	}
}

func (m *editorApp) ideJavaPanel(c ui.C, blocked bool) {
	s := &m.ide.java
	title := fmt.Sprintf(uiText("Java 位置（%d）"), len(s.locations))
	if s.panel == "usages" {
		title = fmt.Sprintf(uiText("使用位置（%d）"), len(s.locations))
		if len(s.locations) == 0 {
			title = uiText("当前源码中未找到使用位置")
		}
	}
	if s.panel == "callers" {
		title = fmt.Sprintf(uiText("方法调用位置（%d）"), len(s.locations))
		if len(s.locations) == 0 {
			title = uiText("当前源码中未找到此方法的调用位置")
		}
	}
	m.ideLocationPanel(c, title, &s.locationList, &s.locationScroll, s.locations, blocked,
		m.hideIDETools, m.openJavaLocation)
}

func (m *editorApp) ideLocationPanel(c ui.C, title string, list *ui.ListState, offset *float32, locations []lspLocation, blocked bool, close func(), open func(lspLocation)) {
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).MarginX(8).Pad(8).Gap(4).
		Background(m.theme.Background).Radius(9).Children(func() {
		ui.Row(c.Part("header")).FillWidth().Height(28).Items(ui.Center).Children(func() {
			ui.Text(c, title).Bold().Grow(1)
			if ui.Button(c.Part("dismiss"), uiText("关闭导航结果")).Icon(closeIcon).IconOnly().Ghost().Size(28, 28).Disabled(blocked).Clicked() {
				close()
			}
		})
		area := ui.List(c.Part("locations"), list, len(locations), func(row ui.ListRow) {
			location := locations[row.Index]
			path := lspURIPath(location.URI)
			if root := m.currentToolbarProject(); path != "" && root != "" {
				if rel, err := filepath.Rel(root, path); err == nil && !strings.HasPrefix(rel, "..") {
					path = rel
				}
			}
			if path == "" {
				path = location.URI
			}
			label := fmt.Sprintf("%s:%d", path, location.Range.Start.Line+1)
			if ui.Button(row.C.Part("file"), label).Ghost().FillWidth().Height(26).PadX(12).Justify(ui.Start).FontSize(12).
				Ellipsis().Tooltip(label).Disabled(blocked).Clicked() {
				row.C.After(func() { open(location) })
			}
		}).FillWidth().Grow(1).MinHeight(0).Scrollbars()
		preserveIDEToolScroll(area, offset, nil)
	})
}
