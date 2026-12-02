package editor

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/ui"
)

type ideExplorerTest struct {
	test           mavenTestCase
	project, class string
	key, search    string
	result         bool
}

type ideTestTreeRow struct {
	key, label      string
	depth, from, to int
	group           bool
}

type ideTestExplorer struct {
	projects                  []string
	project, selected         string
	query                     ui.Field
	matchedQuery              string
	job                       *ui.EffectState[[]mavenTestCase, int]
	discovered                []mavenTestCase
	results                   map[string]mavenTestCase
	detailKeys                []string
	entries                   []ideExplorerTest
	visible                   []ideExplorerTest
	rows                      []ideTestTreeRow
	collapsed                 map[string]bool
	list                      ui.ListState
	onlyFailed, dirty         bool
	treeDirty, discoveryDirty bool
	run                       *mavenRunTab
	problem                   string
}

func ideTestClass(test mavenTestCase) string {
	if test.external() && test.source != "" {
		if relative, err := filepath.Rel(test.module, test.source); err == nil {
			return relative
		}
	}
	return test.class
}

func ideTestKey(test mavenTestCase) string {
	tool, goal := test.tool, test.goal
	if tool == "" {
		tool = "Maven"
	}
	if tool == "Gradle" && goal == "" {
		goal = "test"
	}
	if test.integration {
		goal = "integration"
	}
	return strings.ToLower(test.module) + "\x00" + tool + "\x00" + goal + "\x00" + ideTestClass(test) + "\x00" + test.method + "\x00" + test.selector
}

func ideTestResultKey(test mavenTestCase) string {
	key := ideTestKey(test)
	if !test.external() && test.name != "" && test.name != test.method {
		key += "\x00" + test.name
	}
	return key
}

func discoverIDETests(ctx context.Context, project paletteProjectSource) []mavenTestCase {
	var paths []string
	if project.catalog != nil {
		if data, err := project.catalog.current(ctx); err == nil {
			paths = data.paths
		}
	}
	if paths == nil {
		paths = scanPaletteFiles(ctx, []string{project.root}).paths
	}
	type runner struct{ module, tool string }
	configs := make(map[string]runner)
	var tests []mavenTestCase
	for _, path := range paths {
		if ctx.Err() != nil || len(tests) >= 10000 {
			break
		}
		relative, err := filepath.Rel(project.root, path)
		if err != nil || !filepath.IsLocal(relative) {
			continue
		}
		parts := strings.Split(strings.ToLower(filepath.ToSlash(relative)), "/")
		excluded := false
		for _, part := range parts[:len(parts)-1] {
			if javaSourceDirectoryExcluded(part) || part == "venv" || part == "__pycache__" {
				excluded = true
				break
			}
		}
		if excluded {
			continue
		}
		name := parts[len(parts)-1]
		switch {
		case strings.HasSuffix(name, ".java") && strings.Contains("/"+strings.Join(parts, "/"), "/src/test/java/"):
			data, err := readTextAsset(path, 4<<20)
			if err == nil {
				if doc, err := decodeDocument(path, data); err == nil {
					found := mavenTestsInSource(ctx, project.root, path, doc.saved)
					for i := range found {
						found[i].reactor = ""
					}
					tests = append(tests, found...)
				}
			}
		case strings.HasSuffix(name, ".py") && (strings.HasPrefix(name, "test_") || strings.HasSuffix(name, "_test.py")):
			directory := filepath.Dir(path)
			key := idePytestTool + directory
			config, ok := configs[key]
			if !ok {
				config = runner{project.root, idePytestTool}
				for parent := directory; gitPathWithin(project.root, parent); parent = filepath.Dir(parent) {
					if hasTestProjectFile(parent, "pytest.ini", "pyproject.toml", "setup.cfg", "tox.ini") {
						config.module = parent
						break
					}
					if parent == filepath.Dir(parent) {
						break
					}
				}
				configs[key] = config
			}
			tests = append(tests, mavenTestCase{module: config.module, tool: config.tool, source: path, line: 1, class: filepath.Base(path), name: filepath.Base(path)})
		case isVitestFile(name):
			directory := filepath.Dir(path)
			key := ideVitestTool + directory
			config, ok := configs[key]
			if !ok {
				for parent := directory; gitPathWithin(project.root, parent); parent = filepath.Dir(parent) {
					if hasTestProjectFile(parent, "package.json") {
						if vitestEntry(parent, project.root) != "" ||
							hasTestProjectFile(parent, "vitest.config.ts", "vitest.config.js", "vitest.config.mts", "vitest.config.mjs") {
							config = runner{parent, ideVitestTool}
						}
						break
					}
					if parent == filepath.Dir(parent) {
						break
					}
				}
				configs[key] = config
			}
			if config.module != "" {
				tests = append(tests, mavenTestCase{module: config.module, tool: config.tool, source: path, line: 1, class: filepath.Base(path), name: filepath.Base(path)})
			}
		}
	}
	return tests
}

func hasTestProjectFile(directory string, names ...string) bool {
	for _, name := range names {
		if info, err := os.Stat(filepath.Join(directory, name)); err == nil && info.Mode().IsRegular() {
			return true
		}
	}
	return false
}

func affectsIDETestDiscovery(path string) bool {
	relative := strings.ToLower(filepath.ToSlash(filepath.Clean(path)))
	parts := strings.Split(relative, "/")
	for _, part := range parts {
		if javaSourceDirectoryExcluded(part) || part == "venv" || part == "__pycache__" || part == ".pytest_cache" {
			return false
		}
	}
	name := parts[len(parts)-1]
	switch name {
	case "pom.xml", "build.gradle", "build.gradle.kts", "settings.gradle", "settings.gradle.kts",
		"pytest.ini", "pyproject.toml", "setup.cfg", "tox.ini", "package.json",
		"vitest.config.ts", "vitest.config.js", "vitest.config.mts", "vitest.config.mjs":
		return true
	}
	if filepath.Ext(name) == "" {
		return true // Directory changes can add or remove a whole test tree.
	}
	return strings.HasSuffix(name, ".java") && strings.Contains("/"+relative, "/src/test/java/") ||
		strings.HasSuffix(name, ".py") && (strings.HasPrefix(name, "test_") || strings.HasSuffix(name, "_test.py")) ||
		isVitestFile(name)
}

func isVitestFile(name string) bool {
	switch filepath.Ext(name) {
	case ".js", ".jsx", ".mjs", ".cjs", ".ts", ".tsx", ".mts", ".cts":
		stem := strings.TrimSuffix(name, filepath.Ext(name))
		return strings.HasSuffix(stem, ".test") || strings.HasSuffix(stem, ".spec")
	}
	return false
}

func (m *editorApp) rememberIDETests(results mavenTestResults) {
	if len(results.cases) == 0 {
		return
	}
	state := &m.ide.tests
	if state.results == nil {
		state.results = make(map[string]mavenTestCase)
	}
	for _, test := range results.failures {
		state.results[ideTestResultKey(test)] = test
	}
	for _, test := range results.cases {
		key := ideTestResultKey(test)
		state.results[key] = test
		if test.failureDetail != "" {
			state.detailKeys = append(state.detailKeys, key)
		}
	}
	// Keep recent details within the window budget while retaining older test results.
	slices.Reverse(state.detailKeys)
	seen := make(map[string]bool, len(state.detailKeys))
	budget := testRunDetailLimit
	state.detailKeys = slices.DeleteFunc(state.detailKeys, func(key string) bool {
		test := state.results[key]
		if test.failureDetail == "" || seen[key] {
			return true
		}
		seen[key] = true
		if len(test.failureDetail) > budget {
			state.results[key] = test.withoutFailureDetail()
			return true
		}
		budget -= len(test.failureDetail)
		return false
	})
	slices.Reverse(state.detailKeys)
	state.dirty = true
}

func (m *editorApp) loadIDETestExplorer(c ui.C, state *ideTestExplorer) {
	projects := m.projectDirectories()
	if !slices.Equal(projects, state.projects) {
		state.projects, state.discovered, state.dirty = slices.Clone(projects), nil, true
		if state.project != "" && !slices.Contains(projects, state.project) {
			state.project = ""
		}
		for key, result := range state.results {
			if m.projectRoot(result.module) == "" {
				delete(state.results, key)
			}
		}
		m.refreshIDETestExplorer()
	}
	if state.job != nil {
		ui.Effect(c, state.job, 0)
		if tests, err, ready := state.job.Take(); ready {
			state.job, state.discovered, state.dirty = nil, tests, true
			state.problem = ""
			if err != nil && len(tests) == 0 {
				state.problem = err.Error()
			}
		}
	}
	if state.job == nil && state.discoveryDirty {
		m.refreshIDETestExplorer()
		if state.job != nil {
			ui.Effect(c, state.job, 0)
		}
	}
}

func (m *editorApp) refreshIDETestExplorer() {
	state := &m.ide.tests
	state.discoveryDirty = false
	if len(state.projects) == 0 {
		state.job = nil
		return
	}
	projects := make([]paletteProjectSource, 0, len(state.projects))
	for _, root := range state.projects {
		if state.project == "" || root == state.project {
			projects = append(projects, paletteProjectSource{root: root, catalog: m.watchedProjectCatalog(root)})
		}
	}
	state.job = ui.NewEffect[[]mavenTestCase, int](func(ctx context.Context) ([]mavenTestCase, error) {
		ctx, cancel := context.WithTimeout(ctx, 12*time.Second)
		defer cancel()
		var tests []mavenTestCase
		for _, project := range projects {
			if ctx.Err() != nil {
				break
			}
			tests = append(tests, discoverIDETests(ctx, project)...)
		}
		return tests, ctx.Err()
	})
}

func (m *editorApp) updateIDETestEntries(state *ideTestExplorer) {
	entries := make(map[string]ideExplorerTest, len(state.discovered)+len(state.results))
	for _, test := range state.discovered {
		entries[ideTestKey(test)] = ideExplorerTest{test: test}
	}
	for key, result := range state.results {
		base := ideTestKey(result)
		discovered := entries[base]
		if result.source == "" && !result.external() {
			result.source, result.line = discovered.test.source, discovered.test.line
		}
		if key != base && !discovered.result {
			delete(entries, base)
		}
		entries[key] = ideExplorerTest{test: result, result: true}
	}
	clear(state.entries)
	state.entries = state.entries[:0]
	for key, entry := range entries {
		if root := m.projectRoot(entry.test.module); root != "" {
			entry.project, entry.class, entry.key = root, ideTestClass(entry.test), key
			entry.search = strings.ToLower(strings.Join([]string{filepath.Base(root), entry.class, entry.test.name,
				filepath.Base(entry.test.module), entry.test.source, entry.test.method, entry.test.selector}, " "))
			state.entries = append(state.entries, entry)
		}
	}
	slices.SortFunc(state.entries, func(a, b ideExplorerTest) int {
		av, bv := a.test, b.test
		for _, peer := range [][2]string{{a.project, b.project}, {av.module, bv.module}, {a.class, b.class},
			{av.method + av.selector, bv.method + bv.selector}, {av.name, bv.name}} {
			if order := strings.Compare(peer[0], peer[1]); order != 0 {
				return order
			}
		}
		return strings.Compare(a.key, b.key)
	})
	state.dirty = false
}

func (m *editorApp) buildIDETestTree(state *ideTestExplorer) {
	if state.dirty {
		m.updateIDETestEntries(state)
	}
	state.matchedQuery = strings.ToLower(strings.TrimSpace(state.query.Text()))
	terms := strings.Fields(state.matchedQuery)
	clear(state.visible)
	clear(state.rows)
	state.visible, state.rows = state.visible[:0], state.rows[:0]
	for _, entry := range state.entries {
		if state.project != "" && entry.project != state.project || state.onlyFailed && (!entry.result || entry.test.outcome != mavenTestFailed) {
			continue
		}
		if slices.ContainsFunc(terms, func(term string) bool { return !strings.Contains(entry.search, term) }) {
			continue
		}
		state.visible = append(state.visible, entry)
	}
	group := func(key, label string, depth, from, to int) bool {
		state.rows = append(state.rows, ideTestTreeRow{key, label, depth, from, to, true})
		return !state.collapsed[key]
	}
	for projectStart := 0; projectStart < len(state.visible); {
		project := state.visible[projectStart].project
		projectEnd := projectStart + 1
		for projectEnd < len(state.visible) && state.visible[projectEnd].project == project {
			projectEnd++
		}
		if group("project:"+project, filepath.Base(project), 0, projectStart, projectEnd) {
			for moduleStart := projectStart; moduleStart < projectEnd; {
				module := state.visible[moduleStart].test.module
				moduleEnd := moduleStart + 1
				for moduleEnd < projectEnd && state.visible[moduleEnd].test.module == module {
					moduleEnd++
				}
				moduleLabel, _ := filepath.Rel(project, module)
				if moduleLabel == "." {
					moduleLabel = filepath.Base(module)
				}
				if group("module:"+module, moduleLabel, 1, moduleStart, moduleEnd) {
					for classStart := moduleStart; classStart < moduleEnd; {
						class := state.visible[classStart].class
						classEnd := classStart + 1
						for classEnd < moduleEnd && state.visible[classEnd].class == class {
							classEnd++
						}
						if group("class:"+module+"\x00"+class, class, 2, classStart, classEnd) {
							for index := classStart; index < classEnd; index++ {
								entry := state.visible[index]
								if classEnd-classStart > 1 && !entry.result && entry.test.method == "" && entry.test.selector == "" {
									continue
								}
								label := entry.test.name
								if entry.result {
									status := [...]string{"通过", "失败", "跳过"}[entry.test.outcome]
									label = uiText(status) + " · " + label
								}
								state.rows = append(state.rows, ideTestTreeRow{entry.key, label, 3, index, index + 1, false})
							}
						}
						classStart = classEnd
					}
				}
				moduleStart = moduleEnd
			}
		}
		projectStart = projectEnd
	}
	state.treeDirty = false
}

func (m *editorApp) runExplorerTestRows(state *ideTestExplorer, row ideTestTreeRow) {
	var tests []mavenTestCase
	fileRuns := make(map[[3]string]bool)
	wholeGroups := row.group && !state.onlyFailed && state.matchedQuery == ""
	for _, entry := range state.visible[row.from:row.to] {
		test := entry.test
		task, _ := test.invocation()
		file := test.class
		if test.external() {
			file = test.source
		}
		key := [3]string{test.module, task.target.tool, file}
		if wholeGroups && fileRuns[key] {
			continue
		}
		if wholeGroups && (test.external() || !entry.result && test.method == "") {
			test.method, test.selector = "", ""
			fileRuns[key] = true
		}
		tests = append(tests, test)
	}
	if !row.group && len(tests) == 1 && tests[0].external() && tests[0].source == "" {
		return
	}
	runs := testInvocations(tests, false)
	if len(runs) == 0 {
		return
	}
	tasks := make([]mavenTask, 0, len(runs))
	for _, run := range runs {
		tasks = append(tasks, run.task)
	}
	state.run = m.runMavenInvocations(tasks, ideBuildOptions{testBatch: runs, testExplorer: true})
	if state.run != nil {
		m.showIDETool(ideTests)
	}
}

func (test mavenTestCase) mavenDebuggable() bool {
	task, _ := test.invocation()
	return task.target.tool == "Maven" && test.module != "" && test.class != "" && test.method != ""
}

func (m *editorApp) ideTestExplorerPanel(c ui.C, blocked bool) {
	state := &m.ide.tests
	m.loadIDETestExplorer(c, state)
	if state.dirty || state.treeDirty || strings.ToLower(strings.TrimSpace(state.query.Text())) != state.matchedQuery {
		m.buildIDETestTree(state)
	}
	busy := state.run != nil && state.run.run != nil
	index := slices.IndexFunc(state.rows, func(row ideTestTreeRow) bool { return row.key == state.selected })
	ui.Column(c).Fill().MinHeight(0).Pad(6).Gap(5).Children(func() {
		m.coverageToolbar(c.Part("coverage"), blocked)
		ui.TextField(c.Part("query"), &state.query, uiText("筛选测试"), uiText("按名称或路径筛选")).FillWidth().Height(28).Disabled(blocked)
		selectionCurrent := strings.ToLower(strings.TrimSpace(state.query.Text())) == state.matchedQuery
		ui.Row(c.Part("actions")).FillWidth().Gap(4).Items(ui.Center).Children(func() {
			if len(state.projects) > 1 {
				projects := append([]string{""}, state.projects...)
				before := state.project
				ui.Select(c.Part("project"), &state.project, projects, func(path string) string {
					if path == "" {
						return uiText("全部项目")
					}
					return filepath.Base(path)
				}).Label(uiText("测试项目")).Width(132).Height(27).Disabled(blocked)
				if state.project != before {
					state.treeDirty = true
					m.refreshIDETestExplorer()
				}
			}
			if ui.Button(c.Part("discover"), uiText("刷新测试")).Icon(refreshIcon).IconOnly().Ghost().Size(27, 27).
				Disabled(blocked || state.job != nil || len(state.projects) == 0).Clicked() {
				m.refreshIDETestExplorer()
			}
			filter := ui.Button(c.Part("failed"), uiText("只看失败")).Ghost().Height(27).Disabled(blocked)
			if state.onlyFailed {
				filter.Secondary()
			}
			if filter.Clicked() {
				state.onlyFailed, state.treeDirty = !state.onlyFailed, true
			}
			if ui.Button(c.Part("run"), uiText("运行所选测试")).Icon(runTaskIcon).Secondary().Height(27).
				Disabled(blocked || busy || index < 0 || !selectionCurrent || state.treeDirty).Clicked() {
				row := state.rows[index]
				c.After(func() { m.runExplorerTestRows(state, row) })
			}
			if index >= 0 && !state.rows[index].group {
				entry := state.visible[state.rows[index].from]
				test := entry.test
				stale := blocked || !selectionCurrent || state.treeDirty
				if test.mavenDebuggable() && ui.Button(c.Part("debug"), uiText("调试此测试")).Ghost().Height(27).
					Disabled(stale || busy).Clicked() {
					c.After(func() { m.debugMavenTest(test) })
				}
				if ui.Button(c.Part("source"), uiText("打开测试源码")).Ghost().Height(27).
					Disabled(stale || !test.hasSource()).Clicked() {
					c.After(func() { m.openIDETestSource(test) })
				}
				if entry.result && test.outcome == mavenTestFailed {
					m.testFailureButton(c.Part("details"), test, stale)
				}
			}
			if busy && ui.Button(c.Part("stop"), uiText("停止测试")).Ghost().Height(27).Disabled(blocked).Clicked() {
				c.After(state.run.cancelTask)
			}
			if state.run != nil && ui.Button(c.Part("output"), uiText("查看测试输出")).Ghost().Height(27).Disabled(blocked).Clicked() {
				c.After(func() { m.showMavenRun(state.run) })
			}
		})
		switch {
		case state.problem != "":
			ui.Text(c, state.problem).Muted().Ellipsis()
		case state.job != nil:
			ui.Text(c, uiText("正在发现项目测试…")).Muted()
		case state.run != nil && (busy || state.run.failed && len(state.run.tests.cases) == 0):
			ui.Text(c, state.run.status).Muted().Ellipsis()
		case len(state.rows) == 0:
			ui.Text(c, uiText("没有匹配的测试")).Muted()
		default:
			ui.Text(c, fmt.Sprintf(uiText("%d 项测试"), len(state.visible))).Muted().FontSize(11)
		}
		ui.List(c.Part("test-tree"), &state.list, len(state.rows), func(row ui.ListRow) {
			item := state.rows[row.Index]
			row.Element.Height(25).PadLeft(float32(item.depth * 14)).Items(ui.Center).Children(func() {
				if item.group {
					icon := chevronDownIcon
					if state.collapsed[item.key] {
						icon = chevronRightIcon
					}
					if ui.Button(row.C.Part("expand"), item.label).Icon(icon).IconOnly().Ghost().Size(23, 23).Disabled(blocked).Clicked() {
						if state.collapsed == nil {
							state.collapsed = make(map[string]bool)
						}
						state.collapsed[item.key] = !state.collapsed[item.key]
						state.treeDirty = true
					}
				}
				button := ui.Button(row.C.Part("select"), item.label).FillWidth().Ghost().Justify(ui.Start).Height(24).Disabled(blocked)
				if state.selected == item.key {
					button.Secondary()
				}
				if button.Clicked() {
					state.selected = item.key
				}
			})
		}).Fill().MinHeight(0).Scrollbars()
	})
}
