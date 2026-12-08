package editor

import (
	"context"
	"os/exec"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

type gitWatchState struct {
	root                            string
	working, metadata               *app.DirectoryWatch
	location                        *ui.EffectState[string, int]
	delay                           *ui.EffectState[bool, int]
	dirtyAt                         time.Time
	dirty, metadataDirty, attempted bool
	refreshing, refreshingMetadata  bool
}

func (s *gitWatchState) close() {
	if s.working != nil {
		s.working.Close()
	}
	if s.metadata != nil {
		s.metadata.Close()
	}
	*s = gitWatchState{}
}

func gitWorkspaceMetadataChanged(name string) bool {
	path := strings.ToLower(strings.ReplaceAll(name, "\\", "/"))
	if strings.HasSuffix(path, ".lock") {
		return false
	}
	switch path {
	case "head", "config", "config.worktree", "packed-refs", "merge_head", "cherry_pick_head", "revert_head", "rebase-merge", "rebase-apply":
		return true
	}
	return path == "refs" || strings.HasPrefix(path, "refs/heads/") || strings.HasPrefix(path, "refs/remotes/") ||
		path == "refs/heads" || path == "refs/remotes"
}

func (s *gitWatchState) markDirty() {
	s.dirty, s.dirtyAt = true, time.Now()
}

func (s *gitWatchState) acceptStatus(started time.Time) {
	// Keep changes received during the status read. A hook or an external edit
	// can have changed a path after Git started looking at the worktree.
	if !started.IsZero() && s.dirty && !s.dirtyAt.After(started) {
		s.delay, s.dirty, s.metadataDirty = nil, false, false
	}
}

func gitPanelMetadataChanged(name string) bool {
	path := strings.ToLower(strings.ReplaceAll(name, "\\", "/"))
	base := path[strings.LastIndexByte(path, '/')+1:]
	return base != "commit_editmsg" && !strings.HasPrefix(base, "editorx-commit-index-") &&
		!strings.HasPrefix(base, "next-index-") && !strings.HasSuffix(base, ".lock")
}

func (m *editorApp) updateGitWatch(c ui.C) {
	git := &m.tools.git
	s := &git.watch
	if !m.watchFiles || !m.tools.gitOpen || m.windowClosed || git.snapshot.root == "" {
		s.close()
		return
	}
	if s.root != git.snapshot.root {
		s.close()
		s.root = git.snapshot.root
	}
	if !s.attempted {
		s.attempted = true
		s.working, _ = app.WatchTree(s.root, func(name string) bool { return name == ".git" || name == "node_modules" || name == ".dev" }, m.invalidator.Invalidate)
		root := s.root
		s.location = ui.NewEffect[string, int](func(ctx context.Context) (string, error) {
			ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			exe, err := exec.LookPath(toolName("git.exe"))
			if err != nil {
				return "", err
			}
			return runGitCommand(ctx, exe, root, "rev-parse", "--git-common-dir")
		})
	}
	if s.location != nil {
		ui.Effect(c.Part("location"), s.location, 0)
		if path, err, done := s.location.Take(); done {
			s.location = nil
			if err == nil {
				s.metadata, _ = app.WatchTree(gitMetadataPath(s.root, strings.TrimSpace(path)), func(name string) bool { return name == "objects" || name == "logs" }, m.invalidator.Invalidate)
			}
		}
	}
	if s.working != nil {
		changes := s.working.Changes(nil)
		if changes.Resync || len(changes.Names) > 0 {
			s.markDirty()
		}
	}
	if s.metadata != nil {
		changes := s.metadata.Changes(nil)
		if changes.Resync {
			s.markDirty()
		} else {
			for _, name := range changes.Names {
				if gitPanelMetadataChanged(name) {
					s.markDirty()
					break
				}
			}
		}
		s.metadataDirty = s.metadataDirty || changes.Resync
		for _, name := range changes.Names {
			if gitWorkspaceMetadataChanged(name) {
				s.metadataDirty = true
				break
			}
		}
	}
	if s.dirty && s.delay == nil {
		s.delay = ui.NewEffect[bool, int](func(ctx context.Context) (bool, error) {
			timer := time.NewTimer(350 * time.Millisecond)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return false, ctx.Err()
			case <-timer.C:
				return true, nil
			}
		})
	}
	if s.delay != nil {
		ui.Effect(c.Part("delay"), s.delay, 0)
		if git.request == nil && (git.review == nil || git.review.apply == nil) {
			if ready, _, done := s.delay.Take(); done {
				s.delay, s.dirty = nil, false
				if ready {
					m.startGit(gitRefresh, "", nil)
					s.refreshing = git.request != nil
					s.refreshingMetadata = s.metadataDirty
				}
				s.metadataDirty = false
			}
		}
	}
}
