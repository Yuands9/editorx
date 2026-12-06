package editor

import (
	"context"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"time"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const javaIndexIdleTimeout = time.Minute
const javaRecentIndexLimit = 16 << 20

type recentJavaProject struct {
	index      *javaSourceIndex
	inspection ideJavaInspection
	until      time.Time
}

type ideJavaWarmResult struct {
	index *javaSourceIndex
	cache *javaIndexCacheWrite
}

type javaIndexProgress struct {
	total, done atomic.Int32
	started     time.Time
}

func (m *editorApp) updateJavaIndexWarm(c ui.C) {
	s := &m.ide.java
	root := m.javaSymbolRoot()
	if s.warmRoot != root {
		s.warmRoot, s.warm, s.warmProgress, s.afterWarm = "", nil, nil, nil
		s.indexIdleAt = time.Time{}
	}
	var activeRoot string
	if m.javaTab(m.active) {
		activeRoot = m.javaProject(m.active)
	}
	if s.index != nil && !editorPathsEqual(s.index.root, root) && !editorPathsEqual(s.index.root, activeRoot) {
		s.index = nil
	}
	if root == "" || m.dataDirectory == "" || m.projectRoot(root) == "" {
		return
	}
	detected := m.ide.projectType
	hasJava := detected.root == root && detected.found&ideProjectJava != 0 || editorPathsEqual(activeRoot, root)
	reopen := s.index == nil && !s.indexIdleAt.IsZero() && editorPathsEqual(activeRoot, root)
	if s.index == nil && !s.indexIdleAt.IsZero() && s.inspection.root == root && s.inspection.catalog != nil {
		reopen = reopen || s.inspection.generation != s.inspection.catalog.version.Load()
	}
	if (s.warmRoot == "" || reopen) && s.request == nil && hasJava {
		s.warmRoot = root
		s.indexIdleAt = time.Time{}
		previous := s.index
		catalog := m.watchedProjectCatalog(root)
		if s.recent.index != nil && s.recent.index.sourceBytes > javaRecentIndexLimit {
			s.recent = recentJavaProject{}
		}
		if previous == nil || catalog == nil || previous.catalogSnapshot == nil || previous.catalogSnapshot.watchVersion != catalog.version.Load() {
			directory, invalidator := ideIndexCacheDirectory(m.dataDirectory), &m.invalidator
			progress := &javaIndexProgress{started: time.Now()}
			s.warmProgress = progress
			s.warm = ui.NewEffect[ideJavaWarmResult, int](func(ctx context.Context) (ideJavaWarmResult, error) {
				var last time.Time
				index, cache, err := prepareIDEJavaProjectIndex(ctx, directory, root, previous, nil, func(done, total int) {
					progress.total.Store(int32(total))
					progress.done.Store(int32(done))
					if done == 0 || done == total || time.Since(last) > 80*time.Millisecond {
						last = time.Now()
						invalidator.Invalidate()
					}
				}, catalog)
				return ideJavaWarmResult{index, cache}, err
			})
		}
	}
	if s.warm == nil {
		return
	}
	ui.Effect(c, s.warm, 0)
	result, err, ready := s.warm.Take()
	if !ready {
		return
	}
	s.warm, s.warmProgress = nil, nil
	if err != nil {
		s.status = err.Error()
	} else if s.request == nil {
		s.root, s.index = root, result.index
		s.status = fmt.Sprintf(uiText("原生索引 · %d 个 Java 文件"), len(s.index.files))
		if m.appSettings.section == settingsStorage && m.appSettings.history.overview.request == nil {
			m.appSettings.history.overview.ready = false
		}
		s.queueIndexCache(result.cache)
	}
	if action := s.afterWarm; action != nil {
		s.afterWarm = nil
		action()
	}
}

func (s *ideJavaState) queueIndexCache(pending *javaIndexCacheWrite) {
	if pending != nil && (s.cacheNext == nil || pending.ticket > s.cacheNext.ticket) {
		s.cacheNext = pending
	}
}

func (m *editorApp) updateJavaIndexCache(c ui.C) {
	s := &m.ide.java
	if s.cacheJob != nil {
		root, err, done := s.cacheJob.Take()
		if !done {
			ui.Effect(c, s.cacheJob, 0)
			return
		}
		s.cacheJob, s.cacheRoot = nil, ""
		if err != nil && editorPathsEqual(root, s.root) {
			s.status += " · " + uiText("无法保存项目索引") + " · " + err.Error()
		}
		if err == nil && m.appSettings.section == settingsStorage && m.appSettings.history.overview.request == nil {
			m.appSettings.history.overview.ready = false
		}
	}
	if pending := s.cacheNext; pending != nil {
		s.cacheNext, s.cacheRoot = nil, pending.index.root
		s.cacheJob = ui.NewEffect[string, int](func(ctx context.Context) (string, error) {
			return pending.index.root, pending.save(ctx)
		})
		ui.Effect(c, s.cacheJob, 0)
	}
}

func (m *editorApp) releaseIdleJavaIndex(c ui.C) {
	s := &m.ide.java
	if s.recent.index != nil {
		if left := time.Until(s.recent.until); left <= 0 || m.projectRoot(s.recent.index.root) == "" {
			s.recent = recentJavaProject{}
		} else if canvas := c.Canvas(); canvas != nil {
			canvas.RequestFrameIn(left)
		}
	}
	if s.index == nil || s.warm != nil || s.request != nil || s.inspection.job != nil {
		return
	}
	for _, tab := range m.tabs {
		if m.javaTab(tab) && gitPathWithin(s.index.root, tab.doc.path) {
			s.indexIdleAt = time.Time{}
			return
		}
	}
	if s.indexIdleAt.IsZero() {
		s.indexIdleAt = time.Now().Add(javaIndexIdleTimeout)
	}
	if left := time.Until(s.indexIdleAt); left <= 0 {
		s.index = nil
	} else if canvas := c.Canvas(); canvas != nil {
		canvas.RequestFrameIn(left)
	}
}

func (m *editorApp) statusMessage(c ui.C, message string, color gfx.Color) {
	var progress *javaIndexProgress
	if m.ide != nil {
		progress = m.ide.java.warmProgress
	}
	if progress != nil {
		if delay := time.Until(progress.started.Add(250 * time.Millisecond)); delay > 0 {
			if canvas := c.Canvas(); canvas != nil {
				canvas.RequestFrameIn(delay)
			}
			progress = nil
		}
	}
	if progress == nil {
		ui.Text(c, message).Color(color).FontSize(12).Grow(1).MinWidth(0).Ellipsis()
		return
	}
	total, done := progress.total.Load(), progress.done.Load()
	project := filepath.Base(m.ide.java.warmRoot)
	label := fmt.Sprintf(uiText("正在检查 %s 的 Java 索引…"), project)
	var fraction float32
	if total > 0 {
		label = fmt.Sprintf(uiText("正在索引 %s · %d/%d 个 Java 文件"), project, done, total)
		fraction = float32(done) / float32(total)
	}
	ui.Row(c).Grow(1).MinWidth(0).Gap(8).Items(ui.Center).Children(func() {
		ui.Text(c.Part("label"), label).FontSize(12).Muted().MinWidth(0).Ellipsis()
		bar := ui.Progress(c.Part("bar"), fraction).Width(72).Height(4)
		if total == 0 {
			bar.Indeterminate()
		}
	})
}
