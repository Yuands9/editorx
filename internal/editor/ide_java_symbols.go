package editor

import (
	"context"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vivaui/viva/ui"
)

type javaSymbolSearch struct {
	root, query, problem string
	catalog              *projectFileCatalog
	version              uint64
	started, waiting     bool
	job                  *ui.EffectState[javaSymbolResult, int]
	index                *javaSourceIndex
	matches              []navigationItem
}

type javaSymbolResult struct {
	index *javaSourceIndex
	items []navigationItem
	cache *javaIndexCacheWrite
}

func (m *editorApp) javaSymbolRoot() string {
	if m.ide == nil {
		return ""
	}
	if m.javaTab(m.active) {
		return m.javaProject(m.active)
	}
	if m.active != nil && strings.EqualFold(filepath.Ext(m.active.doc.path), ".xml") {
		if root := m.projectRoot(m.active.doc.path); root != "" {
			return root
		}
	}
	return m.currentToolbarProject()
}

func (m *editorApp) openJavaSymbols() {
	if root := m.javaSymbolRoot(); root != "" {
		m.palette = &navigationPalette{open: true, focus: true, java: &javaSymbolSearch{root: root}}
		m.fileMenu = false
		m.invalidator.Invalidate()
	}
}

func (m *editorApp) updateJavaSymbolSearch(c ui.C, state *javaSymbolSearch, query string, canStart bool) bool {
	catalog := m.watchedProjectCatalog(state.root)
	var version uint64
	if catalog != nil {
		version = catalog.version.Load()
	}
	changed := false
	if query == "" {
		changed = len(state.matches) != 0
		state.started, state.waiting, state.job, state.problem, state.matches = false, false, nil, "", nil
		return changed
	}
	if !state.started || state.query != query || state.catalog != catalog || state.version != version {
		state.query, state.catalog, state.version, state.job, state.problem = query, catalog, version, nil, ""
		changed = len(state.matches) != 0
		state.matches = nil
		state.waiting = !canStart || m.ide.java.warm != nil && m.ide.java.warmRoot == state.root
		if state.waiting {
			state.started = false
			return changed
		}
		state.started = true
		previous := state.index
		if previous == nil {
			previous = m.ide.java.index
		}
		drafts, ok := m.javaDrafts(state.root)
		if !ok {
			state.problem = uiText(javaDraftLimitMessage)
			return changed
		}
		root, directory := state.root, ideIndexCacheDirectory(m.dataDirectory)
		if matchingProjectPath(m.projectDirectories(), root) == "" {
			directory = ""
		}
		state.job = ui.NewEffect[javaSymbolResult, int](func(ctx context.Context) (javaSymbolResult, error) {
			index, cache, err := prepareIDEJavaProjectIndex(ctx, directory, root, previous, drafts, nil, catalog)
			if err != nil {
				return javaSymbolResult{}, err
			}
			return javaSymbolResult{index, index.findJavaSymbols(ctx, query), cache}, ctx.Err()
		})
	}
	if state.job == nil {
		return changed
	}
	ui.Effect(c, state.job, 0)
	if result, err, ready := state.job.Take(); ready {
		state.job = nil
		if err != nil {
			state.problem = err.Error()
			return changed
		}
		state.index, state.matches = result.index, result.items
		java := &m.ide.java
		java.queueIndexCache(result.cache)
		if java.request == nil && java.warm == nil && strings.EqualFold(m.javaSymbolRoot(), state.root) {
			java.root, java.index = state.root, result.index
		}
		return true
	}
	return changed
}

func (m *editorApp) updateGlobalJavaSymbols(c ui.C, palette *navigationPalette) {
	query := strings.TrimSpace(palette.query.Text())
	if query == "" {
		palette.dirty = palette.dirty || len(palette.symbols) != 0
		palette.symbols, palette.javaProjects, palette.javaPending = nil, nil, false
		return
	}
	var roots []string
	for _, project := range palette.projects {
		if !palette.currentOnly || strings.EqualFold(project.root, palette.currentProject) {
			roots = append(roots, project.root)
		}
	}
	if len(roots) == 0 && palette.java != nil {
		roots = append(roots, palette.java.root)
	}
	if palette.javaProjects == nil {
		palette.javaProjects = make(map[string]*javaSymbolSearch, len(roots))
	}
	changed := false
	for root := range palette.javaProjects {
		if !slices.Contains(roots, root) {
			delete(palette.javaProjects, root)
			changed = true
		}
	}
	active := 0
	palette.javaPending = false
	for _, root := range roots {
		state := palette.javaProjects[root]
		if state == nil {
			state = &javaSymbolSearch{root: root}
			palette.javaProjects[root] = state
		}
		changed = m.updateJavaSymbolSearch(c.Key(root), state, query, active < 3) || changed
		if state.job != nil {
			active++
		}
		palette.javaPending = palette.javaPending || state.job != nil || state.waiting
	}
	if changed {
		palette.symbols = palette.symbols[:0]
		for _, root := range roots {
			palette.symbols = append(palette.symbols, palette.javaProjects[root].matches...)
		}
		palette.dirty = true
	}
}

func javaMethodLabel(method *javaSourceMethod) string {
	return method.name + "(" + strings.Join(method.parameters, ", ") + ")"
}

func (index *javaSourceIndex) findJavaSymbols(ctx context.Context, query string) []navigationItem {
	methodOnly := strings.Contains(query, "#")
	query = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(query), "#", "."))
	if query == "" {
		return nil
	}
	ownerQuery, methodQuery, qualified := strings.Cut(query, ".")
	if split := strings.LastIndexByte(query, '.'); qualified {
		ownerQuery, methodQuery = query[:split], query[split+1:]
	}
	type symbol struct {
		owner  *javaSourceType
		method *javaSourceMethod
	}
	rankName := func(name, search string) int {
		name = strings.ToLower(name)
		switch {
		case name == search:
			return 0
		case strings.HasPrefix(name, search):
			return 1
		case strings.Contains(name, search):
			return 2
		}
		return -1
	}
	var found [3][]symbol
	add := func(rank int, owner *javaSourceType, method *javaSourceMethod) {
		if rank >= 0 && len(found[rank]) < paletteResultLimit {
			found[rank] = append(found[rank], symbol{owner, method})
		}
	}
	// Traverse paths in stable order so common names give stable capped results.
	paths := make([]string, 0, len(index.files))
	for path := range index.files {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	for _, path := range paths {
		if ctx.Err() != nil {
			return nil
		}
		for _, owner := range index.files[path].types {
			if owner.start < 0 {
				continue
			}
			if qualified {
				if !methodOnly {
					add(rankName(owner.fullName, query), owner, nil)
				}
				if rankName(owner.fullName, ownerQuery) < 0 {
					continue
				}
			} else {
				add(rankName(owner.name, query), owner, nil)
			}
			search := query
			if qualified {
				search = methodQuery
			}
			for i := range owner.methods {
				method := &owner.methods[i]
				add(rankName(method.name, search), owner, method)
			}
		}
	}
	var result []navigationItem
	for rank, bucket := range found {
		for _, item := range bucket {
			owner := item.owner
			relative, err := filepath.Rel(index.root, owner.file.path)
			if err != nil {
				relative = owner.file.path
			}
			entry := navigationItem{label: owner.name, detail: filepath.Base(index.root) + " · " + owner.fullName + " · " + relative, project: index.root, javaLocation: owner.location.in(owner.file), javaRank: rank}
			if item.method != nil {
				entry.label = javaMethodLabel(item.method)
				entry.javaLocation = item.method.location.in(owner.file)
				entry.javaMethod = true
				if item.method.generated {
					entry.detail += " · Lombok"
				}
			}
			result = append(result, entry)
			if len(result) >= paletteResultLimit {
				return result
			}
		}
	}
	return result
}
