package editor

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text/find"
	"github.com/vivaui/viva/ui"
)

type projectContentMode uint8

const (
	contentInProject projectContentMode = iota
	contentInModule
	contentInDirectory
	contentInScope
)

const (
	contentOpenFiles = iota
	contentUnsavedFiles
	contentProjectFiles
	contentTestFiles
	contentNonTestFiles
)

type projectContentKey struct {
	mode                     projectContentMode
	target, query, mask      string
	scope                    int
	recursive, regexp        bool
	caseSensitive, wholeWord bool
}

type projectContentSearch struct {
	open, loading, modulesLoaded bool
	projects, modules            []string
	activePath                   string
	project, module              string
	mode                         projectContentMode
	scope                        int
	recursive, regexp            bool
	caseSensitive, wholeWord     bool
	query, mask, directory       ui.Field
	recentDirectories            []string
	directoryMenu, maskEnabled   bool
	list                         ui.ListState
	key                          projectContentKey
	result                       directorySearchResult
	problem                      string
	request                      *ui.EffectState[directorySearchResult, int]
	progress                     *atomic.Pointer[directorySearchResult]
	moduleRequest                *ui.EffectState[[]string, int]
	needsRefresh                 bool
	cache                        projectContentCache
	searchedSources              map[string]*projectContentSource
}

func (m *editorApp) openProjectContentSearch(useSelection bool) {
	s := m.ide.contentSearch
	if s == nil {
		s = &projectContentSearch{recursive: true}
		m.ide.contentSearch = s
	}
	s.open = true
	s.projects = nil
	for _, window := range m.projectContentWindows() {
		for _, project := range window.projectDirectories() {
			if !slices.ContainsFunc(s.projects, func(path string) bool { return strings.EqualFold(path, project) }) {
				s.projects = append(s.projects, project)
			}
		}
	}
	s.modules, s.moduleRequest, s.modulesLoaded = nil, nil, false
	s.key = projectContentKey{}
	if !slices.Contains(s.projects, s.project) {
		s.project = ""
	}
	if !useSelection {
		return
	}
	s.activePath = m.currentToolbarProject()
	if tab := m.active; tab != nil && historyEditableTab(tab) {
		if tab.doc.path != "" {
			s.activePath = tab.doc.path
			if s.directory.Text() == "" {
				s.directory.SetText(filepath.Dir(tab.doc.path))
			}
		}
		editor := tab.source.text
		if !editor.CompositionActive() {
			span := editor.Selection()
			selected := editor.CommittedString()[editor.ByteOffset(span.Start):editor.ByteOffset(span.End)]
			if selected != "" && len(selected) <= 1024 && !strings.ContainsAny(selected, "\r\n") {
				s.query.SetText(selected)
				s.regexp = false
			}
		}
	}
	if s.directory.Text() == "" && len(s.projects) > 0 {
		s.directory.SetText(s.projects[0])
	}
	if query := s.query.GetEditor(); query != nil {
		s.query.Select(0, query.RuneCount())
	}
}

func (m *editorApp) projectContentWindows() []*editorApp {
	windows := []*editorApp{m}
	if m.desktop != nil && m.desktop.store != nil {
		for _, window := range m.desktop.store.windows {
			if window != m && window.ide != nil && !window.windowClosed {
				windows = append(windows, window)
			}
		}
	}
	return windows
}

func (s *projectContentSearch) close() {
	s.open, s.loading, s.directoryMenu = false, false, false
	s.result, s.request, s.progress, s.moduleRequest = directorySearchResult{}, nil, nil, nil
	s.list = ui.ListState{}
	s.searchedSources = nil
}

func projectContentRoots(projects []string) []string {
	var roots []string
	for _, project := range projects {
		if slices.ContainsFunc(roots, func(root string) bool { return gitPathWithin(root, project) }) {
			continue
		}
		roots = slices.DeleteFunc(roots, func(root string) bool { return gitPathWithin(project, root) })
		roots = append(roots, project)
	}
	return roots
}

func (s *projectContentSearch) updateModules(c ui.C) {
	if s.mode == contentInModule && !s.modulesLoaded && s.moduleRequest == nil {
		projects := s.projects
		s.moduleRequest = ui.NewEffect[[]string, int](func(ctx context.Context) ([]string, error) {
			var modules []string
			seen := map[string]bool{}
			for _, project := range projects {
				targets, err := scanIDEBuildTargets(ctx, project, []string{project})
				if err != nil {
					return nil, err
				}
				for _, target := range targets {
					path := strings.ToLower(target.directory)
					if !seen[path] {
						modules = append(modules, target.directory)
						seen[path] = true
					}
				}
			}
			slices.SortFunc(modules, func(a, b string) int {
				return strings.Compare(strings.ToLower(a), strings.ToLower(b))
			})
			return modules, nil
		})
	}
	if s.moduleRequest == nil {
		return
	}
	ui.Effect(c, s.moduleRequest, 0)
	if modules, _, done := s.moduleRequest.Take(); done {
		s.modules, s.moduleRequest, s.modulesLoaded = modules, nil, true
		if len(modules) == 0 {
			s.module = ""
		}
		if !slices.Contains(modules, s.module) && len(modules) > 0 {
			s.module = modules[0]
			nearest := 0
			for _, module := range modules {
				if len(module) > nearest && gitPathWithin(module, s.activePath) {
					s.module, nearest = module, len(module)
				}
			}
		}
	}
}

func (s *projectContentSearch) currentKey() projectContentKey {
	key := projectContentKey{
		mode: s.mode, query: s.query.Text(), mask: s.mask.Text(), scope: s.scope,
		recursive: s.recursive, regexp: s.regexp, caseSensitive: s.caseSensitive, wholeWord: s.wholeWord,
	}
	if !s.maskEnabled {
		key.mask = ""
	}
	switch s.mode {
	case contentInProject:
		key.target = s.project
	case contentInModule:
		if s.modulesLoaded {
			key.target = s.module
		}
	case contentInDirectory:
		key.target = strings.TrimSpace(s.directory.Text())
	}
	return key
}

func (m *editorApp) updateProjectContentResults(c ui.C, s *projectContentSearch) {
	for _, source := range s.searchedSources {
		if source.readChanges(m.invalidator.Invalidate) {
			s.needsRefresh = true
		}
	}
	key := s.currentKey()
	if key != s.key || s.needsRefresh && !s.loading {
		s.key, s.needsRefresh = key, false
		m.startProjectContentSearch(s)
	}
	if s.request == nil {
		return
	}
	ui.Effect(c, s.request, 0)
	if update := s.progress.Swap(nil); update != nil {
		s.result = *update
	}
	if result, err, done := s.request.Take(); done {
		s.result = result
		s.request, s.progress, s.loading = nil, nil, false
		if s.needsRefresh {
			m.invalidator.Invalidate()
		}
		if err != nil {
			s.problem = err.Error()
		} else if s.key.mode == contentInDirectory {
			s.rememberDirectory(s.key.target)
		}
	}
}

func (s *projectContentSearch) rememberDirectory(path string) {
	path = filepath.Clean(path)
	s.recentDirectories = slices.DeleteFunc(s.recentDirectories, func(old string) bool { return editorPathsEqual(old, path) })
	s.recentDirectories = slices.Insert(s.recentDirectories, 0, path)
	s.recentDirectories = s.recentDirectories[:min(8, len(s.recentDirectories))]
}

func (m *editorApp) startProjectContentSearch(s *projectContentSearch) {
	s.result, s.request, s.progress, s.loading = directorySearchResult{}, nil, nil, false
	s.problem = ""
	s.searchedSources = nil
	s.list.Select(-1)
	key := s.key
	if key.query == "" {
		return
	}
	openOnly := key.mode == contentInScope && (key.scope == contentOpenFiles || key.scope == contentUnsavedFiles)
	var roots []string
	switch {
	case key.target != "":
		if !filepath.IsAbs(key.target) {
			s.problem = uiText("请输入绝对目录路径")
			return
		}
		roots = []string{filepath.Clean(key.target)}
	case key.mode == contentInModule || key.mode == contentInDirectory:
		return
	default:
		roots = projectContentRoots(s.projects)
	}
	if len(roots) == 0 && !openOnly {
		s.problem = uiText("没有打开的项目")
		return
	}
	options := searchOptions{CaseSensitive: key.caseSensitive, WholeWord: key.wholeWord}
	if key.regexp {
		options.mode = searchRegexp
	}
	query, err := options.compile(key.query)
	if err != nil {
		s.problem = err.Error()
		return
	}
	patterns, err := directoryPatterns(strings.ReplaceAll(key.mask, ",", ";"))
	if err != nil {
		s.problem = err.Error()
		return
	}
	exclude, _ := directoryPatterns(directorySearchDefaultExclude)
	scan := directoryScanOptions{withPreview: true, nonRecursive: key.mode == contentInDirectory && !key.recursive}
	var include []string
	for _, pattern := range patterns {
		if excluded, ok := strings.CutPrefix(pattern, "!"); ok {
			if excluded != "" {
				scan.excludeFiles = append(scan.excludeFiles, excluded)
			}
		} else {
			include = append(include, pattern)
		}
	}
	if key.mode == contentInScope {
		scan.scope = key.scope
	}
	if key.mode == contentInModule {
		scan.skipDirectories = map[string]bool{}
		for _, module := range s.modules {
			if module != key.target && gitPathWithin(key.target, module) {
				scan.skipDirectories[strings.ToLower(module)] = true
			}
		}
	}
	type openFile struct{ path, value string }
	var files []openFile
	buffers := map[string]string{}
	for _, window := range m.projectContentWindows() {
		for _, tab := range window.tabs {
			if tab.pendingText != nil || tab.doc.path == "" || !historyEditableTab(tab) {
				continue
			}
			if key.mode == contentInScope && key.scope == contentUnsavedFiles && !tab.modified() {
				continue
			}
			path := tab.doc.path
			pathKey := strings.ToLower(path)
			if _, exists := buffers[pathKey]; exists {
				continue
			}
			if !openOnly && !slices.ContainsFunc(roots, func(root string) bool { return gitPathWithin(root, path) }) {
				continue
			}
			if tab.format() == "JSON" {
				tab.updateResult()
			}
			value := tab.source.text.CommittedString()
			buffers[pathKey] = value
			if openOnly {
				files = append(files, openFile{path, value})
			}
		}
	}
	delay := 200 * time.Millisecond
	if !openOnly && m.watchFiles {
		scan.contentSources = s.cache.prepare(s.projects, roots, m.invalidator.Invalidate)
		s.searchedSources = scan.contentSources
		if len(scan.contentSources) == len(roots) {
			delay = 120 * time.Millisecond
			if !slices.ContainsFunc(roots, func(root string) bool {
				return !scan.contentSources[root].ready.Load()
			}) {
				delay = 45 * time.Millisecond
			}
		}
	}
	progress := &atomic.Pointer[directorySearchResult]{}
	s.progress, s.loading = progress, true
	invalidator := &m.invalidator
	s.request = ui.NewEffect[directorySearchResult, int](func(ctx context.Context) (directorySearchResult, error) {
		if openOnly {
			result := directorySearchResult{query: query}
			foldedQuery := foldedDirectoryQuery(query)
			for _, file := range files {
				if ctx.Err() != nil || len(result.hits) >= directorySearchLimit {
					result.partial = true
					break
				}
				if len(file.value) > directorySearchFileLimit {
					result.skipped++
				} else if projectContentFileInScope("", file.path, include, scan) {
					result.addFile(file.path, file.value, query, foldedQuery, true)
				}
			}
			return result, ctx.Err()
		}
		timer := time.NewTimer(delay)
		defer timer.Stop()
		select {
		case <-ctx.Done():
			return directorySearchResult{}, ctx.Err()
		case <-timer.C:
		}
		return searchDirectoryScopes(ctx, roots, query, include, exclude, buffers, scan, func(update directorySearchResult) {
			progress.Store(&update)
			invalidator.Invalidate()
		})
	})
}

func (m *editorApp) projectContentSearchDialog(c ui.C) {
	if m.ide == nil || m.ide.contentSearch == nil || !m.ide.contentSearch.open {
		return
	}
	s := m.ide.contentSearch
	dismissed := ui.ModalWith(c, &s.open, uiText("搜索项目内容"), ui.ModalSpec{Width: min(1000, c.Bounds().Width-36)}, func() {
		ui.Column(c).FillWidth().Gap(8).Children(func() {
			m.projectContentSearchFields(c.Part("inputs"), s)
			m.projectContentScopeControls(c.Part("scope"), s)
			m.updateProjectContentResults(c.Part("search"), s)
			m.projectContentMatches(c.Part("matches"), s)
		})
	}, func() {
		if ui.Button(c.Part("panel"), uiText("在查找面板中打开")).Icon(searchIcon).Height(30).
			Disabled(!m.canPublishProjectContent(s)).Tooltip(uiText("在查找面板中打开") + " · Ctrl+Enter").Clicked() {
			c.After(func() { m.publishProjectContent(s) })
		}
	})
	if dismissed {
		s.close()
	}
}

func (m *editorApp) projectContentSearchFields(c ui.C, s *projectContentSearch) {
	ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
		query := ui.TextField(c.Part("query"), &s.query, uiText("项目查找内容"), uiText("搜索文件内容")).
			Icon(searchIcon).Grow(1).Height(34).OnKey(func(event gfx.KeyEvent) gfx.EventResult {
			return m.projectContentSearchKey(s, event)
		})
		if s.query.Text() != "" && query.Action(closeIcon, uiText("清空搜索")).ActionClicked() {
			s.query.SetText("")
		}
		if ideSearchOption(c.Part("case"), "Aa", "区分大小写", s.caseSensitive, false) {
			s.caseSensitive = !s.caseSensitive
		}
		if ideSearchOption(c.Part("word"), "W", "全词匹配", s.wholeWord, false) {
			s.wholeWord = !s.wholeWord
		}
		if ideSearchOption(c.Part("regex"), ".*", "正则表达式", s.regexp, false) {
			s.regexp = !s.regexp
		}
		ui.Checkbox(c.Part("use-mask"), &s.maskEnabled, uiText("文件掩码")).FontSize(12)
		ui.TextField(c.Part("mask"), &s.mask, uiText("文件掩码"), "*.java, !*Test.java").
			Tooltip(uiText("用逗号分隔文件名规则，前置 ! 可排除文件")).Disabled(!s.maskEnabled).Width(153).MinWidth(60).Shrink(1).Height(34)
	})
}

func (m *editorApp) projectContentScopeControls(c ui.C, s *projectContentSearch) {
	ui.Row(c).FillWidth().Gap(5).Items(ui.Center).Children(func() {
		for mode, name := range [...]string{"项目", "模块", "目录", "范围"} {
			button := ui.Button(c.KeyInt(mode), uiText(name)).Ghost().Height(29).PadX(10)
			if s.mode == projectContentMode(mode) {
				button.Secondary()
			}
			if button.Clicked() {
				s.mode = projectContentMode(mode)
			}
		}
		s.updateModules(c.Part("modules"))
		ui.Slot(c.Part("separator")).Width(1).Height(20).Background(m.workbenchEdge()).MarginX(4)
		label := func(path string) string {
			if path == "" {
				return uiText("所有已打开项目")
			}
			if relative := m.gitRepositoryLabel(path); relative != filepath.Base(path) {
				return relative
			}
			return filepath.Base(path) + " · " + filepath.Dir(path)
		}
		switch s.mode {
		case contentInProject:
			choices := append([]string{""}, s.projects...)
			ui.Select(c.Part("project"), &s.project, choices, label).Label(uiText("搜索项目")).Width(372).MinWidth(0).Shrink(1).Height(30)
		case contentInModule:
			if len(s.modules) > 0 {
				ui.Combobox(c.Part("module"), &s.module, s.modules, filepath.Base, uiText("搜索模块")).Describe(func(i int) ui.ComboboxOption {
					path := s.modules[i]
					return ui.ComboboxOption{Label: filepath.Base(path), Detail: filepath.Dir(path), Search: path}
				}).Width(372).MinWidth(0).Shrink(1).Height(30)
			} else if s.modulesLoaded {
				ui.Text(c, uiText("已打开项目中没有识别到模块")).Muted().FontSize(12)
			} else {
				ui.Text(c, uiText("正在读取模块…")).Muted().FontSize(12)
			}
		case contentInDirectory:
			ui.TextField(c.Part("directory"), &s.directory, uiText("搜索目录"), uiText("目录路径")).Width(430).MinWidth(64).Shrink(1).Height(30)
			history := ui.Button(c.Part("history"), "").Icon(chevronDownIcon).Label(uiText("最近搜索目录")).
				Tooltip(uiText("最近搜索目录")).Ghost().Width(28).Height(29).Disabled(len(s.recentDirectories) == 0)
			if history.Clicked() {
				s.directoryMenu = !s.directoryMenu
			}
			ui.Menu(c, history, &s.directoryMenu, func(menu *ui.MenuItems) {
				menu.WidthRange(260, 560)
				for _, path := range s.recentDirectories {
					if menu.Item(filepath.Base(path)).Description(path).Checked(editorPathsEqual(path, s.directory.Text())).Clicked() {
						s.directory.SetText(path)
					}
				}
			})
			if ui.Button(c.Part("browse"), uiText("选择目录…")).Outline().Height(29).Clicked() {
				c.After(func() {
					paths, err := app.OpenDirectories(app.OpenDirectoryOptions{Title: uiText("搜索目录")})
					if err == nil && len(paths) > 0 {
						s.directory.SetText(paths[0])
						s.rememberDirectory(paths[0])
					}
				})
			}
			ui.Checkbox(c.Part("recursive"), &s.recursive, uiText("包含子目录")).FontSize(12)
		case contentInScope:
			ui.Select(c.Part("preset"), &s.scope, []int{contentProjectFiles, contentOpenFiles, contentUnsavedFiles, contentTestFiles, contentNonTestFiles}, projectContentScopeName).
				Label(uiText("自定义范围")).Width(372).MinWidth(0).Shrink(1).Height(30)
		}
	})
}

func projectContentScopeName(scope int) string {
	switch scope {
	case contentUnsavedFiles:
		return uiText("有未保存修改的文件")
	case contentProjectFiles:
		return uiText("项目文件")
	case contentTestFiles:
		return uiText("项目测试文件")
	case contentNonTestFiles:
		return uiText("排除测试的项目文件")
	}
	return uiText("仅已打开的文件")
}

func (m *editorApp) projectContentMatches(c ui.C, s *projectContentSearch) {
	hits := s.result.hits
	message := fmt.Sprintf(uiText("%d 个匹配 · %d 个文件"), len(hits), s.result.matchedFiles)
	switch {
	case s.problem != "":
		message = s.problem
	case s.loading:
		message += " · " + uiText("正在搜索…")
	case s.key.query == "":
		message = uiText("输入查找内容")
	case s.result.query == nil && s.mode == contentInModule:
		message = uiText("请选择模块")
	case len(hits) == 0:
		message = uiText("没有找到匹配内容")
	}
	if s.result.partial {
		message += " · " + uiText("结果不完整")
	}
	if s.result.skipped > 0 {
		message += fmt.Sprintf(uiText(" · 跳过 %d 个文件"), s.result.skipped)
	}
	ui.Text(c.Part("status"), message).Muted().FontSize(12).FillWidth().Ellipsis()

	rows := s.result.rows
	contextLines := 3
	if c.Bounds().Height < 500 {
		contextLines = 1
	} else if c.Bounds().Height < 620 {
		contextLines = 2
	}
	previewHeight := float32(48 + 2*contextLines*18)
	listHeight := max(58, min(355, c.Bounds().Height-previewHeight-270))
	s.list.Label = func(index int) string { return projectContentHitLocation(hits[rows[index]]) }
	ui.List(c.Part("list"), &s.list, len(rows), func(row ui.ListRow) {
		hit := hits[rows[row.Index]]
		if row.Selected() {
			row.Element.Radius(5).Background(m.theme.Selection)
		}
		row.Element.Height(29).PadX(9).Gap(10).Items(ui.Center).Tooltip(hit.path).Children(func() {
			m.projectContentExcerpt(row.C, hit, 29)
			ui.Text(row.C, projectContentHitLocation(hit)).Muted().FontSize(12).MaxWidth(260).Ellipsis()
		})
	}).FillWidth().Height(listHeight).MinHeight(0).Radius(6).Background(m.theme.Background)
	if len(rows) > 0 && s.list.Selected() < 0 {
		s.list.Select(0)
		s.list.ScrollTo(0, ui.ListStart)
		m.invalidator.Invalidate()
	}
	if index, ok := s.list.Submitted(); ok {
		c.After(func() { m.openProjectContentHit(s, index) })
	}
	ui.Column(c.Part("preview")).FillWidth().Height(previewHeight).MinHeight(0).PadX(8).PadY(3).Clip().Radius(6).Background(m.theme.Background).Children(func() {
		if index := s.list.Selected(); index >= 0 && index < len(rows) {
			m.projectContentPreview(c, hits[rows[index]], contextLines)
		}
	})
}

func projectContentHitLocation(hit directorySearchHit) string {
	return fmt.Sprintf("%s:%d:%d", filepath.Join(filepath.Base(filepath.Dir(hit.path)), filepath.Base(hit.path)), hit.line, hit.column)
}

func (m *editorApp) projectContentExcerpt(c ui.C, hit directorySearchHit, height float32) {
	if hit.preview == nil {
		ui.Text(c, hit.excerpt).Grow(1).MinWidth(0).Ellipsis()
		return
	}
	ui.Slot(c).Grow(1).MinWidth(0).Height(height).Clip().Draw(func(d *ui.DrawContext) {
		line, bounds, style := hit.preview.line, d.Rect, gfx.TextStyle{Size: 13, Mono: true}
		if len(line.marks) > 0 {
			prefix := strings.ReplaceAll(line.excerpt[:line.marks[0].Start], "\t", "    ")
			if width := d.Canvas.TextWidthStyle(prefix, style); width > bounds.Width*0.65 {
				bounds.X -= width - bounds.Width*0.35
			}
		}
		searchResultExcerpt(d, line, bounds, style, m.resultColors())
	})
}

func (m *editorApp) projectContentPreview(c ui.C, hit directorySearchHit, contextLines int) {
	ui.Text(c.Part("path"), filepath.Base(hit.path)+"  ·  "+filepath.Dir(hit.path)).Muted().FontSize(11).Height(20).FillWidth().Ellipsis()
	contextLine := func(number int, value string) {
		ui.Text(c, fmt.Sprintf("%4d  %s", number, strings.ReplaceAll(value, "\t", "    "))).FontSize(12).Height(18).Mono().FillWidth().Ellipsis()
	}
	before := hit.preview.before
	for i := max(0, len(before)-contextLines); i < len(before); i++ {
		contextLine(hit.line-len(before)+i, before[i])
	}
	ui.Row(c.Part("line")).FillWidth().Height(21).Items(ui.Center).Gap(10).Background(m.theme.Muted).Children(func() {
		ui.Text(c, fmt.Sprintf("%4d", hit.line)).FontSize(12).Muted().Mono().PadLeft(1)
		m.projectContentExcerpt(c, hit, 21)
	})
	for i, value := range hit.preview.after[:min(len(hit.preview.after), contextLines)] {
		contextLine(hit.line+1+i, value)
	}
}

func (m *editorApp) projectContentSearchKey(s *projectContentSearch, event gfx.KeyEvent) gfx.EventResult {
	editor := s.query.GetEditor()
	if event.Release || editor != nil && editor.CompositionActive() || s.currentKey() != s.key {
		return gfx.EventResult{}
	}
	if event.Key == gfx.KeyEnter && event.Modifiers == ui.Ctrl && m.canPublishProjectContent(s) {
		m.publishProjectContent(s)
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	if event.Modifiers != 0 || len(s.result.rows) == 0 {
		return gfx.EventResult{}
	}
	selected := s.list.Selected()
	switch event.Key {
	case gfx.KeyUp:
		selected--
	case gfx.KeyDown:
		selected++
	case gfx.KeyPageUp, gfx.KeyPageDown:
		first, last := s.list.Visible()
		page := max(1, last-first)
		if event.Key == gfx.KeyPageUp {
			page = -page
		}
		selected += page
	case gfx.KeyEnter:
		m.openProjectContentHit(s, selected)
		return gfx.EventResult{Handled: true, Repaint: true}
	default:
		return gfx.EventResult{}
	}
	selected = max(0, min(selected, len(s.result.rows)-1))
	s.list.Select(selected)
	s.list.ScrollIntoView(selected)
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (m *editorApp) openProjectContentHit(s *projectContentSearch, index int) {
	if index < 0 || index >= len(s.result.rows) || s.currentKey() != s.key {
		return
	}
	hit, query := s.result.hits[s.result.rows[index]], s.result.query
	unsavedOnly := s.mode == contentInScope && s.scope == contentUnsavedFiles
	s.close()
	m.openProjectContentMatch(hit, query, unsavedOnly)
}

func (m *editorApp) openProjectContentMatch(hit directorySearchHit, query *find.Query, unsavedOnly bool) {
	for _, window := range m.projectContentWindows() {
		if tab := window.tabAtPath(hit.path); tab != nil && historyEditableTab(tab) && (!unsavedOnly || tab.modified()) {
			if window != m && window.nativeWindow != nil {
				window.nativeWindow.Show()
			}
			window.openDirectoryMatch(hit, query)
			window.invalidator.Invalidate()
			return
		}
	}
	m.openDirectoryMatch(hit, query)
}

func (m *editorApp) canPublishProjectContent(s *projectContentSearch) bool {
	directory := m.directorySearch
	return len(s.result.hits) > 0 && !s.loading && s.currentKey() == s.key &&
		(directory == nil || directory.request == nil && directory.planRequest == nil && directory.replaceJob == nil && !directory.replacing)
}

func (m *editorApp) publishProjectContent(s *projectContentSearch) {
	if !m.canPublishProjectContent(s) {
		return
	}
	result := s.result
	// The panel uses its own list and does not need the dialog's context previews.
	result.hits = slices.Clone(result.hits)
	result.rows = nil
	for i := range result.hits {
		result.hits[i].preview = nil
	}
	scope := s.key.target
	if s.mode == contentInScope {
		scope = projectContentScopeName(s.scope)
	} else if scope == "" {
		scope = uiText("所有已打开项目")
	}
	if m.directorySearch == nil {
		m.directorySearch = &directorySearchState{}
		m.directorySearch.include.SetText("*")
		m.directorySearch.exclude.SetText(directorySearchDefaultExclude)
	}
	directory := m.directorySearch
	directory.result, directory.problem, directory.plan = result, s.problem, nil
	directory.panelOpen, directory.projectContentScope = true, scope
	directory.projectContentUnsavedOnly = s.mode == contentInScope && s.scope == contentUnsavedFiles
	directory.list.Select(0)
	directory.list.ScrollTo(0, ui.ListStart)
	directory.scroll = 0
	s.close()
	m.ide.dock.findInDocuments = false
	m.results.open = false
	m.showIDETool(ideFind)
}
