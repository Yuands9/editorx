package editor

import (
	"cmp"
	"context"
	"fmt"
	"io/fs"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const paletteFileLimit = 20000
const paletteResultLimit = 100

type navigationItem struct {
	workflow                             string
	pluginID, pluginCommand              string
	label, detail, path, search, project string
	folder, draft                        string
	lowerLabel                           string
	javaRank                             int
	tabID                                int
	groupID                              int
	lastActivated                        uint64
	unsaved                              bool
	action                               editorShortcut
	disabled                             bool
	javaLocation                         lspLocation
	javaMethod                           bool
}

type paletteFiles struct {
	paths   []string
	partial bool
}

type paletteProjectSource struct {
	root, repositories string
	catalog            *projectFileCatalog
	version            uint64
}

type paletteProjectResult struct {
	source  paletteProjectSource
	items   []navigationItem
	partial bool
}

type navigationPalette struct {
	open, commands, focus, all bool
	openTabs, dirtyOnly        bool
	tabProject                 string
	tabGroup                   int
	tabProjects                []string
	tabGroupIDs                []int
	tabGroupNames              map[int]string
	tabSelection               map[int]bool
	tabMoveGroup               int
	closeSavedTargets          []*editorTab
	query                      ui.Field
	items, matches             []navigationItem
	lastQuery                  string
	matchJob                   *ui.EffectState[[]navigationItem, int]
	matchSelected              navigationItem
	dirty                      bool
	list                       ui.ListState
	scan                       *ui.EffectState[struct{}, int]
	updates                    chan paletteProjectResult
	projectFiles               map[string]paletteProjectResult
	currentProject             string
	currentOnly                bool
	partial                    bool
	baseItems                  int
	projects                   []paletteProjectSource
	java                       *javaSymbolSearch
	symbols                    []navigationItem
	javaProjects               map[string]*javaSymbolSearch
	javaPending                bool
}

func (m *editorApp) addNavigationCommands(state *navigationPalette) {
	state.items = append(state.items, navigationItem{label: uiText("插件中心"), search: "插件中心 plugin market", pluginID: "center"})
	state.items = append(state.items, navigationItem{label: uiText("打开 Ctool"), search: "ctool 加密 解密 哈希 编码 格式化", pluginID: builtinCtoolID})
	if m.drawingPluginEnabled() {
		state.items = append(state.items, navigationItem{label: uiText("打开 Excalidraw 白板"), search: "excalidraw 白板 绘图", pluginID: builtinDrawingID})
	}
	enabled := m.pluginSelectionAvailable(m.active)
	for _, item := range m.enabledPluginCommands() {
		item.disabled = !enabled
		state.items = append(state.items, item)
	}
	for _, action := range workflowActions {
		label := m.menuText(action.label)
		state.items = append(state.items, navigationItem{label: label, search: strings.ToLower(label + " " + action.label + " " + action.id), workflow: action.id, disabled: !m.workflowEnabled(action.id)})
	}
	for action := shortcutNewFile; action < editorShortcutCount; action++ {
		if action == shortcutSearchNewline {
			continue
		}
		spec := editorShortcutSpecs[action]
		label := m.menuText(spec.label)
		state.items = append(state.items, navigationItem{label: label, detail: m.keyBindings.chord(action).Label(),
			search: strings.ToLower(label + " " + spec.label + " " + spec.id), action: action, disabled: !m.navigationCommandEnabled(action)})
	}
}

func (tab *editorTab) draftSummary() string {
	if tab.doc.path != "" || tab.protection != nil || tab.source.text == nil || tab.picture != nil || tab.office != nil || tab.preview != nil {
		return ""
	}
	value := tab.source.text.CommittedString()
	end := min(len(value), 4096)
	for end > 0 && end < len(value) && !utf8.RuneStart(value[end]) {
		end--
	}
	line, _, _ := strings.Cut(strings.TrimSpace(value[:end]), "\n")
	return strings.Join(strings.Fields(line), " ")
}

func draftExcerpt(line, query string) string {
	chars := []rune(line)
	const width = 56
	if len(chars) <= width && query == "" {
		return line
	}
	start := 0
	lower := strings.ToLower(line)
	if at := strings.Index(lower, query); at > 0 {
		start = max(0, utf8.RuneCountInString(lower[:at])-12)
	}
	result := string(chars[start:min(len(chars), start+width)])
	if start > 0 {
		result = "…" + result
	}
	if start+width < len(chars) {
		result += "…"
	}
	return result
}

// Start at the parent folder and only expand paths that still collide.
func distinguishOpenTabs(items []navigationItem) {
	groups := make(map[string][]int)
	for i, item := range items {
		if item.path != "" {
			name := strings.ToLower(item.label)
			groups[name] = append(groups[name], i)
		}
	}
	for _, group := range groups {
		if len(group) < 2 {
			continue
		}
		parents := make(map[int]string, len(group))
		for _, i := range group {
			parents[i] = filepath.Dir(items[i].path)
		}
		for len(parents) > 0 {
			counts := make(map[string]int, len(parents))
			for i, dir := range parents {
				parent := filepath.Dir(dir)
				if parent == dir {
					items[i].folder = filepath.Join(dir, items[i].folder)
					delete(parents, i)
					continue
				}
				items[i].folder = filepath.Join(filepath.Base(dir), items[i].folder)
				counts[strings.ToLower(items[i].folder)]++
				parents[i] = parent
			}
			for i := range parents {
				if counts[strings.ToLower(items[i].folder)] == 1 {
					delete(parents, i)
				}
			}
		}
	}
}

func (m *editorApp) openTabPalette() {
	state := &navigationPalette{open: true, openTabs: true, focus: true, dirty: true}
	m.palette, m.fileMenu = state, false
	m.collectTabPaletteItems(state)
}

func (m *editorApp) collectTabPaletteItems(state *navigationPalette) {
	state.items = state.items[:0]
	state.tabProjects, state.tabGroupIDs = []string{""}, []int{0}
	state.tabGroupNames = make(map[int]string)
	for _, tab := range m.tabs {
		var details []string
		if tab == m.active {
			details = append(details, uiText("当前"))
		}
		dirty := tab.modified()
		if dirty {
			details = append(details, uiText("未保存"))
		}
		if tab.isPinned() {
			details = append(details, uiText("已固定"))
		}
		var groupID int
		if tab.group != nil {
			details = append(details, tab.group.Name)
			groupID = tab.group.ID
			if !slices.Contains(state.tabGroupIDs, groupID) {
				state.tabGroupIDs = append(state.tabGroupIDs, groupID)
				state.tabGroupNames[groupID] = tab.group.Name
			}
		}
		draft := tab.draftSummary()
		if tab.doc.path != "" {
			details = append(details, tab.doc.path)
		} else if draft != "" {
			details = append(details, draft)
		} else {
			details = append(details, tab.format())
		}
		label, detail := tab.tabTitle(), strings.Join(details, " · ")
		project := m.projectRoot(tab.doc.path)
		if project != "" && !slices.Contains(state.tabProjects, project) {
			state.tabProjects = append(state.tabProjects, project)
		}
		state.items = append(state.items, navigationItem{tabID: tab.id, label: label, detail: detail,
			path: tab.doc.path, project: project, groupID: groupID, lastActivated: tab.lastActivated,
			draft: draft, unsaved: dirty, search: strings.ToLower(label + " " + detail)})
	}
	distinguishOpenTabs(state.items)
	if !slices.Contains(state.tabProjects, state.tabProject) {
		state.tabProject = ""
	}
	if !slices.Contains(state.tabGroupIDs, state.tabGroup) {
		state.tabGroup = 0
	}
	if !slices.Contains(state.tabGroupIDs, state.tabMoveGroup) {
		state.tabMoveGroup = 0
	}
	for id := range state.tabSelection {
		if !slices.ContainsFunc(m.tabs, func(tab *editorTab) bool { return tab.id == id }) {
			delete(state.tabSelection, id)
		}
	}
	state.dirty = true
}

func (m *editorApp) openNavigationPalette(commands bool) {
	state := &navigationPalette{open: true, commands: commands, focus: true, dirty: true}
	m.palette = state
	m.fileMenu = false
	if commands {
		m.addNavigationCommands(state)
		return
	}
	for _, tab := range m.tabs {
		draft := tab.draftSummary()
		detail := tab.doc.path
		if detail == "" {
			detail = draft
		}
		state.items = append(state.items, navigationItem{label: tab.tabTitle(), detail: uiText("已打开") + " · " + detail,
			path: tab.doc.path, draft: draft, project: m.projectRoot(tab.doc.path), tabID: tab.id, search: strings.ToLower(tab.tabTitle() + " " + detail)})
	}
	distinguishOpenTabs(state.items)
	if m.store != nil {
		for _, recent := range m.store.history {
			if !recent.Directory {
				state.addPath(recent.Path, "最近 · ")
			}
		}
	}
	for index := range state.items {
		if item := &state.items[index]; item.project == "" {
			item.project = m.projectRoot(item.path)
		}
	}
	state.baseItems = len(state.items)
	m.updatePaletteProjectSources(state)
}

func (m *editorApp) updatePaletteProjectSources(state *navigationPalette) {
	roots := m.projectDirectories()
	current := m.currentToolbarProject()
	projects := make([]paletteProjectSource, 0, len(roots))
	for _, root := range roots {
		repositories := m.tools.repositories.byProject[root]
		project := paletteProjectSource{root: root, repositories: strings.Join(repositories, "\x00"), catalog: m.watchedProjectCatalog(root)}
		if project.catalog != nil {
			project.version = project.catalog.version.Load()
		}
		if strings.EqualFold(root, current) {
			projects = append([]paletteProjectSource{project}, projects...)
		} else {
			projects = append(projects, project)
		}
	}
	if slices.Equal(projects, state.projects) && state.currentProject == current {
		return
	}
	var changed []paletteProjectSource
	for _, project := range projects {
		if state.projectFiles[project.root].source == project {
			continue
		}
		cached := m.paletteProjects[project.root]
		if project.catalog != nil && cached.source == project {
			if state.projectFiles == nil {
				state.projectFiles = make(map[string]paletteProjectResult)
			}
			state.projectFiles[project.root] = cached
			continue
		}
		changed = append(changed, project)
	}
	state.projects, state.currentProject = projects, current
	if len(projects) < 2 {
		state.currentOnly = false
	}
	for root := range state.projectFiles {
		if !slices.ContainsFunc(projects, func(project paletteProjectSource) bool { return project.root == root }) {
			delete(state.projectFiles, root)
		}
	}
	state.rebuildProjectItems()
	state.scan, state.updates = nil, nil
	if len(changed) == 0 {
		return
	}
	updates := make(chan paletteProjectResult, len(changed))
	state.updates = updates
	state.scan = ui.NewEffect[struct{}, int](func(ctx context.Context) (struct{}, error) {
		var workers sync.WaitGroup
		jobs := make(chan paletteProjectSource, len(changed))
		for _, project := range changed {
			jobs <- project
		}
		close(jobs)
		for range min(4, len(changed)) {
			workers.Go(func() {
				for project := range jobs {
					if ctx.Err() != nil {
						return
					}
					files := readPaletteProject(ctx, project)
					updates <- paletteProjectResult{source: project, items: preparePaletteItems(ctx, project.root, files.paths), partial: files.partial}
					m.invalidator.Invalidate()
				}
			})
		}
		workers.Wait()
		return struct{}{}, ctx.Err()
	})
}

func readPaletteProject(ctx context.Context, project paletteProjectSource) paletteFiles {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	var files paletteFiles
	if project.catalog != nil {
		if snapshot, err := project.catalog.current(ctx); err == nil {
			files = paletteFiles{paths: snapshot.paths, partial: snapshot.partial}
		}
	}
	if files.paths == nil && !files.partial {
		files = scanPaletteFiles(ctx, []string{project.root})
	}

	repos := strings.Split(project.repositories, "\x00")
	if project.repositories == "" {
		if root := nearestGitWorktree(project.root); root != "" {
			repos = []string{root}
		} else {
			return files
		}
	}
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil || len(files.paths) == 0 {
		return files
	}
	ignoreContext, stop := context.WithTimeout(ctx, 900*time.Millisecond)
	defer stop()
	ignored := make(map[string]bool)
	for _, repo := range repos {
		excluded, err := runGitCommand(ignoreContext, git, repo, "ls-files", "--others", "--ignored", "--exclude-standard", "-z")
		if err != nil {
			continue
		}
		for path := range strings.SplitSeq(excluded, "\x00") {
			if path != "" {
				ignored[strings.ToLower(filepath.Join(repo, filepath.FromSlash(path)))] = true
			}
		}
	}
	if len(ignored) != 0 {
		files.paths = slices.DeleteFunc(slices.Clone(files.paths), func(path string) bool {
			return ignored[strings.ToLower(path)]
		})
	}
	return files
}

func preparePaletteItems(ctx context.Context, root string, paths []string) []navigationItem {
	name := filepath.Base(root)
	rootPrefix := root
	if !strings.HasSuffix(rootPrefix, string(filepath.Separator)) {
		rootPrefix += string(filepath.Separator)
	}
	items := make([]navigationItem, 0, len(paths))
	for index, path := range paths {
		if index%256 == 0 && ctx.Err() != nil {
			return nil
		}
		file := filepath.Base(path)
		detail := path
		if relative, withinProject := strings.CutPrefix(path, rootPrefix); withinProject {
			detail = name + " · " + relative
		} else if relative, err := filepath.Rel(root, path); err == nil {
			detail = name + " · " + relative
		}
		items = append(items, navigationItem{label: file, detail: detail, path: path,
			project: root, lowerLabel: strings.ToLower(file), search: strings.ToLower(file + " " + path)})
	}
	return items
}

func (state *navigationPalette) rebuildProjectItems() {
	previousLength := len(state.items)
	state.items = state.items[:state.baseItems]
	state.dirty = true
	for _, project := range state.projects {
		state.items = append(state.items, state.projectFiles[project.root].items...)
	}
	if len(state.items) < previousLength {
		clear(state.items[len(state.items):previousLength])
	}
}

func (m *editorApp) navigationCommandEnabled(action editorShortcut) bool {
	tab := m.active
	switch action {
	case shortcutNamingFormat, shortcutCalculateSelection, shortcutInsertDate, shortcutConvertDate:
		return m.documentToolPane() != nil
	case shortcutRenameProjectEntry:
		return m.projectEntryToRename(gfx.ID{}) != nil
	case shortcutJavaSymbols:
		return m.javaSymbolRoot() != ""
	case shortcutJavaImplementation:
		return m.ide != nil && m.javaTab(tab)
	case shortcutGitOperations:
		return m.ide != nil && m.currentToolbarProject() != ""
	case shortcutGitFetch, shortcutGitUpdate:
		state := &m.workspaceToolbar.git
		repo := state.repository(state.root)
		gitAction := gitPull
		if action == shortcutGitFetch {
			gitAction = gitFetch
		}
		return m.ide != nil && m.tools.git.request == nil && repo.canSync(gitAction)
	case shortcutGitPush, shortcutGitNewBranch:
		state := &m.workspaceToolbar.git
		repo := state.repository(state.root)
		return m.ide != nil && repo.head != "" && m.tools.git.request == nil &&
			(action == shortcutGitNewBranch && repo.operation == "" || action == shortcutGitPush && !repo.detached && len(repo.remotes) > 0)
	case shortcutNewWindow:
		return m.newWindow != nil && m.modeEnabled(false)
	case shortcutReopenTab:
		return len(m.closedTabs) > 0
	case shortcutSaveAll:
		return slices.ContainsFunc(m.tabs, func(t *editorTab) bool { return t.modified() })
	case shortcutRecentFiles:
		return m.store != nil
	case shortcutDirectorySearch, shortcutDirectoryReplace, shortcutNewFile, shortcutOpenFile, shortcutOpenLink, shortcutOpenProject, shortcutQuickOpen, shortcutCommandPalette,
		shortcutFiles, shortcutGit, shortcutGitCommit, shortcutTerminal, shortcutOpenSettings:
		return true
	}
	if tab == nil {
		return false
	}
	switch action {
	case shortcutFindSelection:
		return tab.largeText == nil && tab.canFind()
	case shortcutFind, shortcutFindNext, shortcutFindPrevious, shortcutGotoLine:
		return tab.canFind()
	case shortcutReplace:
		return tab.canReplace()
	case shortcutSave, shortcutSaveAs:
		return tab.canSaveDocument()
	case shortcutSelectNext, shortcutSelectAllMatches, shortcutSplitSelection, shortcutCaretAbove, shortcutCaretBelow,
		shortcutColumnUp, shortcutColumnDown, shortcutColumnLeft, shortcutColumnRight:
		return (editableTextSource(tab) || tab.protection != nil && tab.protection.pane != nil) && tab.largeText == nil
	case shortcutDuplicateLine, shortcutDuplicateLineAbove, shortcutDeleteLine, shortcutMoveLineUp, shortcutMoveLineDown:
		return m.editorSplit != nil || editableTextSource(tab) || tab.protection != nil && tab.protection.pane != nil || tab.largeText != nil && tab.largeText.editing != nil
	case shortcutComplete:
		return m.editorSplit != nil || editableTextSource(tab)
	case shortcutRevealProjectFile:
		return tab.doc.path != "" && m.projectRoot(tab.doc.path) != ""
	case shortcutOutline:
		return tab.format() == "Markdown" || m.ide != nil && m.javaTab(tab)
	}
	return true
}

func scanPaletteFiles(ctx context.Context, roots []string) paletteFiles {
	result := paletteFiles{}
	visited := 0
	for _, root := range roots {
		err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
			if ctx.Err() != nil || visited >= paletteFileLimit {
				result.partial = true
				return fs.SkipAll
			}
			visited++
			if err != nil {
				result.partial = true
				return nil
			}
			if entry.IsDir() {
				if path != root {
					switch entry.Name() {
					case ".git", ".hg", ".svn", "node_modules", ".dev":
						return fs.SkipDir
					}
				}
				return nil
			}
			if entry.Type().IsRegular() {
				result.paths = append(result.paths, path)
			}
			return nil
		})
		if err != nil {
			result.partial = true
		}
		if ctx.Err() != nil || visited >= paletteFileLimit {
			break
		}
	}
	return result
}

func (state *navigationPalette) addPath(path, prefix string) {
	for _, item := range state.items {
		if strings.EqualFold(item.path, path) {
			return
		}
	}
	state.items = append(state.items, navigationItem{label: filepath.Base(path), detail: prefix + path, path: path,
		search: strings.ToLower(filepath.Base(path) + " " + path)})
}

// Subsequence matching supports abbreviated filenames; contiguous basename matches win.
func paletteMatch(item navigationItem, query string) int {
	if query == "" {
		return 0
	}
	label := item.lowerLabel
	if label == "" {
		label = strings.ToLower(item.label)
	}
	if label == query {
		return 0
	}
	if strings.HasPrefix(label, query) {
		return 1
	}
	if strings.Contains(label, query) {
		return 2
	}
	if strings.Contains(item.search, query) {
		return 3
	}
	remaining := item.search
	for _, character := range query {
		index := strings.IndexRune(remaining, character)
		if index < 0 {
			return -1
		}
		remaining = remaining[index+len(string(character)):]
	}
	return 4
}

func (state *navigationPalette) beginFilter() (string, navigationItem, bool) {
	query := strings.ToLower(strings.TrimSpace(state.query.Text()))
	if !state.dirty && query == state.lastQuery {
		return query, navigationItem{}, false
	}
	if query != state.lastQuery {
		state.closeSavedTargets = nil
	}
	var selected navigationItem
	if index := state.list.Selected(); query == state.lastQuery && index >= 0 && index < len(state.matches) {
		selected = state.matches[index]
	}
	state.lastQuery, state.dirty, state.partial = query, false, false
	for _, project := range state.projects {
		if !state.currentOnly || strings.EqualFold(project.root, state.currentProject) {
			state.partial = state.partial || state.projectFiles[project.root].partial
		}
	}
	return query, selected, true
}

func (state *navigationPalette) setMatches(matches []navigationItem, selected navigationItem) {
	state.matches = matches
	index := max(0, slices.Index(matches, selected))
	state.list.Select(index)
	state.list.ScrollIntoView(index)
}

func rankPaletteItems(ctx context.Context, destination []navigationItem, files [][]navigationItem, symbols []navigationItem, query, project string) []navigationItem {
	// Use the best rank for each path. An open tab can have a display name
	// different from the project file with the same path.
	type match struct {
		item navigationItem
		key  string
	}
	var buckets [5][]match
	seen := make(map[string]int)
	add := func(item navigationItem, rank int) {
		if rank < 0 || len(buckets[rank]) == paletteResultLimit {
			return
		}
		key := ""
		if item.path != "" {
			key = strings.ToLower(item.path)
			if current, found := seen[key]; found && current <= rank {
				return
			}
			seen[key] = rank
		}
		buckets[rank] = append(buckets[rank], match{item, key})
	}
filesLoop:
	for _, items := range files {
		for index, item := range items {
			if query == "" && len(buckets[0]) == paletteResultLimit {
				break filesLoop
			}
			if index%256 == 0 && ctx.Err() != nil {
				return nil
			}
			if project != "" && (item.path != "" && !strings.EqualFold(item.project, project) || item.path == "" && item.tabID != 0) {
				continue
			}
			add(item, paletteMatch(item, query))
		}
	}
	for _, item := range symbols {
		if project == "" || strings.EqualFold(item.project, project) {
			add(item, item.javaRank)
		}
	}
	for rank, bucket := range buckets {
		for _, candidate := range bucket {
			if candidate.key == "" || seen[candidate.key] == rank {
				destination = append(destination, candidate.item)
				if len(destination) == paletteResultLimit {
					return destination
				}
			}
		}
	}
	return destination
}

func (state *navigationPalette) filter() {
	query, selected, changed := state.beginFilter()
	if !changed {
		return
	}
	if state.openTabs {
		// Keep distinct tabs and do not truncate to the project search limit.
		var buckets [5][]navigationItem
		for _, item := range state.items {
			if state.dirtyOnly && !item.unsaved || state.tabProject != "" && item.project != state.tabProject ||
				state.tabGroup != 0 && item.groupID != state.tabGroup {
				continue
			}
			if rank := paletteMatch(item, query); rank >= 0 {
				buckets[rank] = append(buckets[rank], item)
			}
		}
		results := state.matches[:0]
		for _, bucket := range buckets {
			slices.SortStableFunc(bucket, func(a, b navigationItem) int { return cmp.Compare(b.lastActivated, a.lastActivated) })
			results = append(results, bucket...)
		}
		state.setMatches(results, selected)
		return
	}
	project := ""
	if state.currentOnly {
		project = state.currentProject
	}
	state.setMatches(rankPaletteItems(context.Background(), state.matches[:0], [][]navigationItem{state.items}, state.symbols, query, project), selected)
}

func (state *navigationPalette) updateFilter(c ui.C) {
	// Opening the palette and short lists stay immediate. The costly typed
	// searches use the immutable project slices with the latest input only.
	const backgroundFilterLimit = 50000
	if state.openTabs || len(state.items) < backgroundFilterLimit || strings.TrimSpace(state.query.Text()) == "" {
		if state.matchJob != nil {
			state.matchJob, state.dirty = nil, true
		}
		state.filter()
		return
	}
	if query, selected, changed := state.beginFilter(); changed {
		groups := make([][]navigationItem, 0, len(state.projects)+1)
		groups = append(groups, slices.Clone(state.items[:state.baseItems]))
		project := ""
		if state.currentOnly {
			project = state.currentProject
		}
		for _, source := range state.projects {
			if project == "" || strings.EqualFold(source.root, project) {
				groups = append(groups, state.projectFiles[source.root].items)
			}
		}
		symbols := slices.Clone(state.symbols)
		state.matchSelected = selected
		state.matchJob = ui.NewEffect[[]navigationItem, int](func(ctx context.Context) ([]navigationItem, error) {
			return rankPaletteItems(ctx, nil, groups, symbols, query, project), ctx.Err()
		})
	}
	if state.matchJob == nil {
		return
	}
	ui.Effect(c, state.matchJob, 0)
	if matches, err, ready := state.matchJob.Take(); ready {
		state.matchJob = nil
		if err == nil {
			state.setMatches(matches, state.matchSelected)
		}
	}
}

func (m *editorApp) chooseNavigationItem(index int) {
	state := m.palette
	if state == nil || index < 0 || index >= len(state.matches) {
		return
	}
	if (state.java == nil || state.all) && (state.dirty || state.matchJob != nil ||
		strings.ToLower(strings.TrimSpace(state.query.Text())) != state.lastQuery) {
		return
	}
	item := state.matches[index]
	if item.disabled {
		return
	}
	m.palette = nil
	if item.pluginID != "" {
		m.runPluginCommand(item.pluginID, item.pluginCommand)
		return
	}
	if item.javaLocation.URI != "" {
		m.openJavaLocation(item.javaLocation)
		return
	}
	if item.workflow != "" || item.action != shortcutNone {
		if item.workflow != "" {
			m.runWorkflow(item.workflow)
			return
		}
		m.runEditorShortcut(item.action)
		return
	}
	for _, tab := range m.tabs {
		if tab.id == item.tabID {
			m.activate(tab)
			return
		}
	}
	if !state.openTabs {
		m.load(item.path)
	}
}

func (m *editorApp) navigationPaletteDialog(c ui.C) {
	state := m.palette
	if state == nil {
		return
	}
	if state.all || state.java == nil && !state.commands && !state.openTabs {
		m.updatePaletteProjectSources(state)
	}
	if state.all {
		m.updateGlobalJavaSymbols(c, state)
	} else if state.java != nil && m.updateJavaSymbolSearch(c.Part("java-symbols"), state.java, strings.TrimSpace(state.query.Text()), true) {
		state.matches = state.java.matches
		state.list.Select(0)
		state.list.ScrollIntoView(0)
	}
	if state.scan != nil {
		ui.Effect(c.Part("project-scan"), state.scan, 0)
		_, _, done := state.scan.Take()
		changed := false
		for len(state.updates) != 0 {
			result := <-state.updates
			if state.projectFiles == nil {
				state.projectFiles = make(map[string]paletteProjectResult)
			}
			state.projectFiles[result.source.root] = result
			if result.source.catalog != nil && !result.partial {
				if m.paletteProjects == nil {
					m.paletteProjects = make(map[string]paletteProjectResult)
				}
				m.paletteProjects[result.source.root] = result
			}
			changed = true
		}
		if changed {
			state.rebuildProjectItems()
		}
		if done {
			state.scan, state.updates = nil, nil
		}
	}
	if state.java == nil || state.all {
		state.updateFilter(c)
	}
	title, placeholder := uiText("快速打开文件"), uiText("输入文件名或路径片段")
	if state.openTabs {
		title, placeholder = uiText("已打开文件"), uiText("搜索文件名、路径、分组或草稿首行")
	} else if state.all {
		title, placeholder = uiText("全局搜索"), uiText("搜索文件、Java 符号或命令")
	} else if state.commands {
		title, placeholder = uiText("命令面板"), uiText("搜索命令，例如：保存、替换、settings")
	} else if state.java != nil {
		title, placeholder = uiText("搜索 Java 类和方法"), uiText("输入类名、方法名或 类名#方法名")
	}
	dismissed := ui.ModalWith(c, &state.open, m.menuText(title), ui.ModalSpec{Width: min(640, c.Bounds().Width-32)}, func() {
		input := ui.TextField(c.Part("query"), &state.query, m.menuText(title+"搜索"), m.menuText(placeholder)).FillWidth().Height(34).OnKey(func(event gfx.KeyEvent) gfx.EventResult {
			if event.Release || event.Modifiers != 0 {
				return gfx.EventResult{}
			}
			if _, composing := state.query.GetEditor().Composition(); composing {
				return gfx.EventResult{}
			}
			switch event.Key {
			case gfx.KeyUp, gfx.KeyDown:
				if len(state.matches) > 0 {
					direction := 1
					if event.Key == gfx.KeyUp {
						direction = -1
					}
					index := (max(0, state.list.Selected()) + direction + len(state.matches)) % len(state.matches)
					state.list.Select(index)
					state.list.ScrollIntoView(index)
				}
				return gfx.EventResult{Handled: true, Repaint: true}
			}
			return gfx.EventResult{}
		})
		if state.focus {
			input.AutoFocus()
			state.focus = false
		}
		if input.Submitted() {
			c.After(func() { m.chooseNavigationItem(state.list.Selected()) })
		}
		if state.openTabs {
			m.tabPaletteActions(c.Part("manage-tabs"), state)
		}
		if len(state.projects) > 1 {
			label := uiText("全部项目")
			if state.currentOnly {
				label = uiText("当前项目") + " · " + filepath.Base(state.currentProject)
			}
			if ui.Button(c.Part("scope"), label).Ghost().Height(25).Clicked() {
				state.currentOnly = !state.currentOnly
				state.focus, state.dirty = true, true
			}
		}
		if state.openTabs && len(state.matches) == 0 {
			ui.Text(c.Part("empty"), uiText("没有匹配项")).Muted().FontSize(12)
		}
		state.list.Label = func(index int) string { return state.matches[index].label }
		rows := len(state.matches)
		if state.openTabs {
			rows = max(3, rows)
		}
		top := 244
		if state.openTabs {
			top += 64
		}
		rows = min(max(1, rows), 8, max(2, int(c.Bounds().Height-float32(top))/44))
		ui.List(c.Part("results"), &state.list, len(state.matches), func(row ui.ListRow) {
			item := state.matches[row.Index]
			box := row.Element.Height(44).PadX(8).Gap(8).Items(ui.Center).Radius(6)
			if state.openTabs {
				box.Tooltip(item.detail)
			}
			if row.Selected() {
				box.Background(m.theme.Selection)
			}
			box.Children(func() {
				if state.openTabs {
					checked := state.tabSelection[item.tabID]
					if ui.Checkbox(row.C.Part("select-tab"), &checked, "").Label(uiText("选择标签") + " " + item.label).Changed() {
						if checked {
							if state.tabSelection == nil {
								state.tabSelection = make(map[int]bool)
							}
							state.tabSelection[item.tabID] = true
						} else {
							delete(state.tabSelection, item.tabID)
						}
						state.closeSavedTargets = nil
					}
				}
				icon := fileIcon
				if item.workflow != "" || item.action != shortcutNone {
					icon = blankMenuIcon
				} else if item.javaLocation.URI != "" {
					icon = javaFileIcon
					if item.javaMethod {
						icon = codeIcon
					}
				}
				ui.Icon(row.C, icon).Size(16, 16).Color(m.theme.MutedForeground)
				ui.Column(row.C).Grow(1).MinWidth(0).Children(func() {
					title := item.label
					if item.folder != "" {
						title = item.folder + "  ·  " + item.label
					}
					label := ui.Text(row.C, title).FontSize(13).FillWidth().Ellipsis()
					if item.disabled {
						label.Muted()
					}
					detail := item.detail
					if item.draft != "" {
						detail = strings.TrimSuffix(detail, item.draft) + draftExcerpt(item.draft, state.lastQuery)
					}
					if item.tabID != 0 && len(item.path) > 48 {
						if path := []rune(item.path); len(path) > 48 {
							detail = strings.TrimSuffix(detail, item.path) + string(path[:14]) + "…" + string(path[len(path)-30:])
						}
					}
					ui.Text(row.C, detail).FontSize(11).Muted().FillWidth().Ellipsis()
				})
				if item.disabled {
					ui.Text(row.C, m.menuText("当前不可用")).FontSize(11).Muted()
				}
			})
			if box.Clicked() {
				c.After(func() { m.chooseNavigationItem(row.Index) })
			}
		}).FillWidth().Height(float32(rows * 44))
		// Select clamps against the row count from the last List declaration.
		if len(state.matches) > 0 && state.list.Selected() < 0 {
			index := max(0, slices.IndexFunc(state.matches, func(item navigationItem) bool { return !item.disabled }))
			if state.openTabs && state.lastQuery == "" && m.active != nil {
				for i, item := range state.matches {
					if item.tabID == m.active.id {
						index = i
						break
					}
				}
			}
			state.list.Select(index)
			state.list.ScrollIntoView(index)
		}
		if index, submitted := state.list.Submitted(); submitted {
			c.After(func() { m.chooseNavigationItem(index) })
		}
		hint := fmt.Sprintf(uiText("%d 项 · ↑↓ 选择 · Enter 打开 · Esc 返回"), len(state.matches))
		if state.matchJob != nil {
			hint = uiText("正在匹配搜索结果…")
		} else if len(state.matches) == 0 {
			hint = uiText("没有匹配项")
			if state.openTabs {
				hint = uiText("Esc 返回")
			}
		}
		if state.scan != nil {
			hint += uiText(" · 正在扫描项目…")
		}
		if state.javaPending {
			hint += uiText(" · 正在搜索 Java 符号…")
		} else if !state.all && state.java != nil {
			if state.java.job != nil || state.java.waiting {
				hint = uiText("正在搜索 Java 符号…")
			} else if state.java.problem != "" {
				hint = state.java.problem
			} else if strings.TrimSpace(state.query.Text()) == "" {
				hint = uiText("输入名称开始搜索")
			}
		}
		if state.partial {
			hint += uiText(" · 部分项目未列出，可用打开文件选择")
		}
		ui.Wrap(c, hint).FillWidth().Muted().FontSize(11)
	}, nil)
	if dismissed || !state.open {
		m.palette = nil
		m.focusActiveSource()
	}
}
