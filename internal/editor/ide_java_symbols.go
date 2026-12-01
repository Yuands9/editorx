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

func (m *editorApp) updateJavaSymbols(c ui.C, palette *navigationPalette) {
	state := palette.java
	query := strings.TrimSpace(palette.query.Text())
	catalog := m.watchedProjectCatalog(state.root)
	var version uint64
	if catalog != nil {
		version = catalog.version.Load()
	}
	if query == "" {
		state.started, state.waiting, state.job, state.problem = false, false, nil, ""
		palette.setJavaSymbolMatches(nil)
		return
	}
	if !state.started || state.query != query || state.catalog != catalog || state.version != version {
		state.query, state.catalog, state.version, state.job, state.problem = query, catalog, version, nil, ""
		palette.setJavaSymbolMatches(nil)
		state.waiting = m.ide.java.warm != nil && m.ide.java.warmRoot == state.root
		if state.waiting {
			state.started = false
			return
		}
		state.started = true
		previous := state.index
		if previous == nil {
			previous = m.ide.java.index
		}
		drafts, ok := m.javaDrafts(state.root)
		if !ok {
			state.problem = uiText(javaDraftLimitMessage)
			return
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
		return
	}
	ui.Effect(c, state.job, 0)
	if result, err, ready := state.job.Take(); ready {
		state.job = nil
		if err != nil {
			state.problem = err.Error()
			return
		}
		state.index = result.index
		java := &m.ide.java
		java.queueIndexCache(result.cache)
		if java.request == nil && java.warm == nil && (java.index == nil || strings.EqualFold(java.index.root, state.root)) {
			java.root, java.index = state.root, result.index
		}
		palette.setJavaSymbolMatches(result.items)
	}
}

func (palette *navigationPalette) setJavaSymbolMatches(items []navigationItem) {
	if palette.all {
		palette.dirty = palette.dirty || len(items) != 0 || len(palette.symbols) != 0
		palette.symbols = items
		return
	}
	palette.matches = items
	palette.list.Select(0)
	palette.list.ScrollIntoView(0)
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
	for _, bucket := range found {
		for _, item := range bucket {
			owner := item.owner
			relative, err := filepath.Rel(index.root, owner.file.path)
			if err != nil {
				relative = owner.file.path
			}
			entry := navigationItem{label: owner.name, detail: owner.fullName + " · " + relative, javaLocation: owner.location.in(owner.file)}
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
