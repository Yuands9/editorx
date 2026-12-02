package editor

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

type projectWatchState struct {
	watch        *app.DirectoryWatch
	catalog      *projectFileCatalog
	dirty, ready bool
	fullRefresh  bool
	testsDirty   bool
	parents      map[string]struct{}
	attempted    bool
	delay        *ui.EffectState[bool, int]
}

func (m *editorApp) closeProjectWatches() {
	for _, state := range m.projectWatches {
		if state.watch != nil {
			state.watch.Close()
		}
	}
	m.projectWatches, m.paletteProjects = nil, nil
}

func (m *editorApp) dropProjectWatch(path string) {
	if state := m.projectWatches[path]; state != nil && state.watch != nil {
		state.watch.Close()
	}
	delete(m.projectWatches, path)
	delete(m.paletteProjects, path)
}

func (m *editorApp) updateProjectWatches(c ui.C) {
	if !m.watchFiles || m.windowClosed || m.workspace == nil {
		m.closeProjectWatches()
		return
	}
	if m.projectWatches == nil {
		m.projectWatches = map[string]*projectWatchState{}
	}
	for path := range m.projectWatches {
		if m.workspace.project(path) == nil {
			m.dropProjectWatch(path)
		}
	}
	for _, root := range m.workspace.roots {
		state := m.projectWatches[root.path]
		if state == nil {
			state = &projectWatchState{}
			m.projectWatches[root.path] = state
		}
		if state.watch == nil && (!state.attempted || m.checkFiles) {
			state.attempted = true
			state.watch, _ = app.WatchTree(root.path, projectCatalogExcluded, m.invalidator.Invalidate)
			if state.watch != nil && state.catalog == nil {
				state.catalog = newProjectFileCatalog(root.path)
			}
			// Failed watches retry on activation rather than every repaint.
		}
		if state.watch != nil {
			changes := state.watch.Changes(nil)
			if state.catalog != nil {
				state.catalog.note(changes)
			}
			state.dirty = state.dirty || changes.Resync || len(changes.Names) > 0
			if m.ide != nil && !state.testsDirty {
				state.testsDirty = changes.Resync || slices.ContainsFunc(changes.Names, affectsIDETestDiscovery)
			}
			if changes.Resync || len(state.parents)+len(changes.Names) > 32 {
				state.fullRefresh, state.parents = true, nil
			}
			if !state.fullRefresh && len(changes.Names) > 0 {
				if state.parents == nil {
					state.parents = make(map[string]struct{})
				}
				for _, name := range changes.Names {
					relative := filepath.Clean(filepath.FromSlash(name))
					if filepath.IsLocal(relative) && relative != "." {
						parent := filepath.Join(root.path, filepath.Dir(relative))
						state.parents[parent] = struct{}{}
					}
				}
			}
			if changes.Resync {
				state.watch.Close()
				state.watch = nil
				state.attempted = false
			}
		} else if m.checkFiles {
			state.dirty, state.fullRefresh = true, true
		}
		if !state.dirty {
			continue
		}
		if state.delay == nil && !state.ready {
			state.delay = ui.NewEffect[bool, int](func(ctx context.Context) (bool, error) {
				timer := time.NewTimer(250 * time.Millisecond)
				defer timer.Stop()
				select {
				case <-ctx.Done():
					return false, ctx.Err()
				case <-timer.C:
					return true, nil
				}
			})
		}
		if state.delay != nil {
			ui.Effect(c.KeyInt(root.id), state.delay, 0)
			if ready, _, done := state.delay.Take(); done {
				state.delay, state.ready = nil, ready
			}
		}
		loading := m.workspace.expansion != nil
		for _, job := range m.workspace.loads {
			if _, inside := aiRelativeTo(root.path, job.node.path); inside {
				loading = true
				break
			}
		}
		if state.ready && !loading {
			if state.testsDirty && m.ide != nil && (m.ide.tests.project == "" || strings.EqualFold(m.ide.tests.project, root.path)) {
				m.ide.tests.discoveryDirty = true
			}
			state.dirty, state.ready, state.testsDirty = false, false, false
			if state.fullRefresh {
				m.workspace.queueDirectory(root, expandedProjectFolders(root), "")
			} else {
				parents := make([]string, 0, len(state.parents))
				for path := range state.parents {
					parents = append(parents, path)
				}
				slices.SortFunc(parents, func(a, b string) int { return len(a) - len(b) })
				var queued []string
				for _, path := range parents {
					if slices.ContainsFunc(queued, func(parent string) bool { return gitPathWithin(parent, path) }) {
						continue
					}
					if node := m.workspace.findNode(path); node != nil && node.directory && (node.loaded || node.compactChecked) {
						m.workspace.queueDirectory(node, expandedProjectFolders(node), "")
						queued = append(queued, path)
					}
				}
			}
			state.fullRefresh, state.parents = false, nil
		}
	}
}

func (m *editorApp) watchedProjectCatalog(root string) *projectFileCatalog {
	if state := m.projectWatches[root]; state != nil && state.watch != nil {
		return state.catalog
	}
	return nil
}

func (m *editorApp) noteSavedProjectFile(path string) {
	for root, state := range m.projectWatches {
		if state.catalog == nil || !gitPathWithin(root, path) || strings.EqualFold(root, path) {
			continue
		}
		relative, err := filepath.Rel(root, path)
		if err == nil {
			state.catalog.note(app.DirectoryChanges{Names: []string{relative}})
		}
	}
}
