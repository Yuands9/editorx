package editor

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

func (m *editorApp) requestJavaSource(action string) {
	if m.ide == nil {
		return
	}
	state := &m.ide.java
	if action == "debug" {
		m.attachLocalJava()
		return
	}
	navigation := action == "definition" || action == "control-click"
	if state.request != nil && !navigation {
		return
	}
	tab := m.active
	root := m.currentToolbarProject()
	var path, source string
	caret := 0
	if action != "routes" {
		mapper := action == "mapper-definition"
		if !(m.javaTab(tab) || mapper && m.mybatisXMLTab(tab)) || tab.source.text.CompositionActive() ||
			m.editorSplit != nil && !navigation {
			return
		}
		root, path, source = m.javaProject(tab), tab.doc.path, tab.source.text.CommittedString()
		if mapper && m.projectRoot(path) == "" {
			m.status = uiText("请先打开 Mapper XML 所属项目")
			return
		}
		caret = tab.source.text.ByteOffset(tab.source.text.Caret())
	}
	if root == "" {
		return
	}
	if state.warm != nil && editorPathsEqual(state.warmRoot, root) {
		var revision uint64
		if action != "routes" {
			revision = tab.source.text.TrackEdits()
		}
		state.afterWarm = func() {
			if action == "routes" || m.active == tab && tab.source.text.TrackEdits() == revision &&
				tab.source.text.ByteOffset(tab.source.text.Caret()) == caret {
				m.requestJavaSource(action)
			}
		}
		return
	}
	drafts, ok := m.javaDrafts(root)
	if !ok {
		state.status = uiText(javaDraftLimitMessage)
		return
	}
	if action != "routes" {
		state.tab, state.revision, state.caret = tab, tab.source.text.TrackEdits(), caret
	}
	previous, directory := state.index, ideIndexCacheDirectory(m.dataDirectory)
	if inspection := &state.inspection; inspection.index == previous && inspection.result.index != nil {
		previous = inspection.result.index
	}
	catalog := m.watchedProjectCatalog(root)
	if matchingProjectPath(m.projectDirectories(), root) == "" {
		directory = ""
	}
	workspace := m.projectRoot(path)
	data := m.dataDirectory
	state.root, state.status = root, uiText("正在更新原生源码索引…")
	state.request = ui.NewEffect[ideLanguageResult, int](func(ctx context.Context) (ideLanguageResult, error) {
		reply := ideLanguageResult{action: action}
		var namespace, method string
		if action == "mapper-definition" {
			namespace, method = mybatisMapperAt(source, caret)
			if method == "" {
				return reply, nil
			}
		}
		index, cache, err := prepareIDEJavaProjectIndex(ctx, directory, root, previous, drafts, nil, catalog)
		reply.cache = cache
		if err != nil {
			if navigation && ctx.Err() == nil {
				reply.action, reply.locations = javaNavigationInCurrentFile(ctx, path, source, caret, action)
				if reply.action == "definition" && len(reply.locations) != 0 {
					return reply, nil
				}
			}
			return reply, err
		}
		reply.index = index
		if action == "control-click" {
			reply.action = index.controlClickAction(path, source, caret)
		}
		if action == "mapper-definition" {
			reply.locations = index.mybatisMapperDefinition(namespace, method)
			return reply, nil
		}
		if action == "routes" {
			reply.routes = index.sourceRoutes()
			return reply, nil
		}
		if action == "completion" {
			reply.completions = index.completions(path, source, caret)
			return reply, nil
		}
		switch action {
		case "quick-fix", "parameters", "documentation", "super", "hierarchy":
			reply.assistance, reply.locations, err = index.javaDetails(ctx, path, source, caret, action, drafts)
			return reply, err
		}
		if action == "spring-injection" || action == "implementation" &&
			(strings.Contains(source, "Autowired") || strings.Contains(source, "Qualifier") ||
				strings.Contains(source, "@Resource") || strings.Contains(source, "@Inject")) {
			reply.locations = index.springInjectionLocations(ctx, path, source, caret)
			if action == "spring-injection" || len(reply.locations) != 0 {
				return reply, ctx.Err()
			}
		}
		if action == "implementation" {
			reply.locations, err = index.mybatisImplementations(ctx, path, source, caret, catalog)
			if err != nil || len(reply.locations) != 0 {
				return reply, err
			}
		}
		reply.locations, err = index.navigate(ctx, path, source, caret, reply.action, drafts)
		if err == nil && reply.action == "definition" && len(reply.locations) == 0 {
			if index.files[index.paths.key(path)] == nil {
				reply.action, reply.locations = javaNavigationInCurrentFile(ctx, path, source, caret, action)
			}
			if reply.action == "definition" && len(reply.locations) == 0 {
				if target := nearestMavenModule(path, workspace); target.directory != "" {
					prefs, _ := readIDEJavaSettings(data)
					reply.dependency = index.mavenJavaDefinition(ctx, target, prefs, path, source, caret)
				}
			}
		}
		return reply, err
	})
	m.invalidator.Invalidate()
}

func javaNavigationInCurrentFile(ctx context.Context, path, source string, caret int, action string) (string, []lspLocation) {
	file := parseJavaSource(path, source)
	paths := projectPathModeFor(filepath.Dir(path))
	index := &javaSourceIndex{
		paths: paths,
		files: map[string]*javaSourceFile{paths.key(path): file},
		types: make(map[string][]*javaSourceType),
	}
	for _, typ := range file.types {
		index.types[typ.fullName] = append(index.types[typ.fullName], typ)
	}
	if action == "control-click" {
		action = index.controlClickAction(path, source, caret)
	}
	locations, _ := index.navigate(ctx, path, source, caret, action, map[string]string{paths.key(path): source})
	return action, locations
}

const javaDraftLimitMessage = "未保存的 Java 内容超过 16 MiB，请保存部分文件后重试"

func (m *editorApp) javaDrafts(root string) (map[string]string, bool) {
	drafts := make(map[string]string)
	remaining := 16 << 20
	paths := projectPathModeFor(root)
	rootKey := paths.key(root)
	for _, other := range m.tabs {
		if !m.javaTab(other) || !gitPathWithin(rootKey, paths.key(other.doc.path)) {
			continue
		}
		if !other.modified() && (other.diskChange == nil || !other.diskChange.changed && !other.diskChange.missing) {
			continue
		}
		value := other.source.text.CommittedString()
		if len(value) > remaining {
			return nil, false
		}
		drafts[paths.key(other.doc.path)] = value
		remaining -= len(value)
	}
	return drafts, true
}

func (m *editorApp) javaRoutePanel(c ui.C, blocked bool) {
	state := &m.ide.java
	query := strings.TrimSpace(state.routeQuery.Text())
	filter := [2]string{query, state.routeMethod}
	if !state.routeFilterReady || state.routeFilter != filter {
		state.routeFilterReady, state.routeFilter = true, filter
		state.routeMatches = state.routeMatches[:0]
		state.routeScroll = 0
		state.routeList.ScrollTo(0, ui.ListStart)
		if query != "" || state.routeMethod != "" {
			matcher := parseJavaRouteQuery(query)
			for index, route := range state.routes {
				if javaRouteHasMethod(route, state.routeMethod) && matcher.matches(route) {
					state.routeMatches = append(state.routeMatches, index)
				}
			}
		}
	}
	filtered := query != "" || state.routeMethod != ""
	count := len(state.routes)
	if filtered {
		count = len(state.routeMatches)
	}
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Pad(7).Gap(5).Children(func() {
		ui.Row(c.Part("search")).FillWidth().Gap(4).Items(ui.Center).Children(func() {
			ui.TextField(c.Part("query"), &state.routeQuery, uiText("按 URL 查接口"), uiText("搜索 URL 或方法名")).
				Grow(1).MinWidth(0).Height(30).Disabled(blocked)
			if query != "" && ui.Button(c.Part("clear"), uiText("清空搜索")).Icon(closeIcon).IconOnly().Ghost().
				Size(24, 26).Disabled(blocked).Clicked() {
				state.routeQuery.SetText("")
			}
			if ui.Button(c.Part("refresh"), uiText("刷新接口索引")).Icon(refreshIcon).IconOnly().Ghost().
				Size(26, 28).Disabled(blocked || state.request != nil).Clicked() {
				c.After(func() { m.requestJava("routes") })
			}
		})
		ui.Row(c.Part("filter")).FillWidth().Gap(5).Items(ui.Center).Children(func() {
			ui.Select(c.Part("method"), &state.routeMethod, javaRouteMethods, func(method string) string {
				if method == "" {
					return uiText("全部方法")
				}
				return method
			}).Label(uiText("HTTP 方法")).Width(110).Height(26).Disabled(blocked)
			ui.Slot(c).Grow(1)
			ui.Text(c, fmt.Sprintf(uiText("%d 条接口"), count)).Muted().FontSize(11)
		})
		if count == 0 {
			label := "暂无接口"
			switch {
			case state.request != nil && len(state.routes) == 0:
				label = "正在读取接口…"
			case filtered && len(state.routes) != 0:
				label = "未找到匹配的接口"
			}
			ui.Text(c.Part("empty"), uiText(label)).Muted().FontSize(12).Pad(8)
			return
		}
		area := ui.List(c.Part("routes"), &state.routeList, count, func(row ui.ListRow) {
			index := row.Index
			if filtered {
				index = state.routeMatches[index]
			}
			m.javaRouteRow(row.C, state.routes[index], blocked)
		}).FillWidth().Grow(1).MinHeight(0).Scrollbars()
		preserveIDEToolScroll(area, &state.routeScroll, nil)
	})
}

func (m *editorApp) javaRouteRow(c ui.C, route javaSourceRoute, blocked bool) {
	label := route.verb + " " + route.path + "  ·  " + route.owner
	entry := ui.Row(c).FillWidth().MinHeight(42).PadX(6).PadY(5).Gap(8).Items(ui.Center).Radius(6).
		HitWith(ui.ID(c), label, gfx.HitOptions{Role: gfx.RoleButton, Disabled: blocked}).
		Hover(ui.Look{}.Background(m.theme.Hover)).Focus(ui.Look{}.Background(m.theme.Hover))
	entry.Children(func() {
		ink := m.theme.Ring
		switch route.verb {
		case "GET":
			ink = m.theme.Success
		case "PUT", "PATCH":
			ink = m.diagnosticInk(true)
		case "DELETE":
			ink = m.diagnosticInk(false)
		case "ANY":
			ink = m.theme.MutedForeground
		}
		badge := ink
		badge.Alpha = 0.13
		ui.Row(c).Size(48, 20).Shrink(0).Center().Radius(5).Background(badge).Children(func() {
			ui.Text(c, route.verb).Color(ink).Bold().FontSize(10)
		})
		ui.Column(c).Grow(1).MinWidth(0).Gap(2).Children(func() {
			ui.Wrap(c, route.path).FontSize(12).Mono().FillWidth().MaxLines(2)
			ui.Text(c, shortJavaRouteOwner(route.owner)).FontSize(11).Muted().FillWidth().Ellipsis()
		})
	})
	if entry.Clicked() {
		c.After(func() { m.openJavaLocation(route.location) })
	}
	if !blocked {
		ui.ContextMenu(c, entry, func(menu *ui.MenuItems) {
			if menu.Item(uiText("生成 .http 请求")).Icon(fileIcon).Clicked() {
				c.After(func() { m.openJavaRouteRequest(route) })
			}
			if menu.Item(uiText("复制接口路径")).Icon(copyIcon).Clicked() {
				c.After(func() {
					if err := app.SetClipboardText(route.path); err != nil {
						m.fail(err)
					}
				})
			}
		})
	}
}

func shortJavaRouteOwner(owner string) string {
	if method := strings.LastIndexByte(owner, '.'); method >= 0 {
		if pkg := strings.LastIndexByte(owner[:method], '.'); pkg >= 0 {
			return owner[pkg+1:]
		}
	}
	return owner
}
