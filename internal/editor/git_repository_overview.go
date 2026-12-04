package editor

import (
	"context"
	"fmt"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vivaui/viva/ui"
)

const gitStatusRefreshInterval = 10 * time.Second

type gitCachedStatus struct {
	status gitStatus
	readAt time.Time
}

func (status gitCachedStatus) fresh() bool {
	return !status.readAt.IsZero() && time.Since(status.readAt) < gitStatusRefreshInterval
}

func (m *editorApp) cacheGitStatus(status gitStatus, started time.Time) {
	if status.root == "" {
		return
	}
	key := strings.ToLower(status.root)
	if m.tools.gitStatuses[key].readAt.After(started) {
		return
	}
	if m.tools.gitStatuses == nil {
		m.tools.gitStatuses = make(map[string]gitCachedStatus)
	}
	m.tools.gitStatuses[key] = gitCachedStatus{status: status, readAt: time.Now()}
}

type gitRepositoryOverview struct {
	project      string
	roots        []string
	repositories []gitStatus
	problem      string
	next         time.Time
	refresh      bool
	task         *ui.EffectState[gitRepositoryOverviewResult, int]
}

type gitRepositoryOverviewResult struct {
	repositories []gitStatus
	started      time.Time
	failed       int
}

func (m *editorApp) updateGitRepositoryOverview(c ui.C) {
	overview := &m.tools.gitOverview
	roots := m.gitPanelProjects()
	if m.ide == nil || !m.tools.gitOpen || m.tools.git.stashPage != "" || len(roots) < 2 {
		if overview.project != "" {
			*overview = gitRepositoryOverview{}
			m.tools.git.rows = nil
		}
		return
	}
	project := m.currentToolbarProject()
	if overview.project != project || !slices.Equal(overview.roots, roots) {
		*overview = gitRepositoryOverview{project: project, roots: roots}
		m.syncGitOverviewStatuses()
		m.tools.git.rows = nil
	}
	if overview.task == nil || overview.refresh {
		var remaining, stale []string
		for _, root := range roots {
			// The active repository has its own status request and watcher.
			if strings.EqualFold(root, m.tools.git.directory) {
				continue
			}
			remaining = append(remaining, root)
			if overview.refresh || !m.tools.gitStatuses[strings.ToLower(root)].fresh() {
				stale = append(stale, root)
			}
		}
		delay := time.Duration(0)
		if !overview.refresh {
			delay = max(0, time.Until(overview.next))
		}
		overview.refresh = false
		targets := stale
		if len(targets) == 0 {
			delay, targets = max(delay, gitStatusRefreshInterval), remaining
		}
		overview.task = ui.NewEffect[gitRepositoryOverviewResult, int](func(ctx context.Context) (gitRepositoryOverviewResult, error) {
			if delay != 0 {
				wait := time.NewTimer(delay)
				defer wait.Stop()
				select {
				case <-ctx.Done():
					return gitRepositoryOverviewResult{}, ctx.Err()
				case <-wait.C:
				}
			}
			return readGitRepositoryOverview(ctx, targets)
		})
	}
	ui.Effect(c, overview.task, 0)
	if result, err, done := overview.task.Take(); done {
		overview.task = nil
		overview.next = time.Now().Add(gitStatusRefreshInterval)
		overview.problem = ""
		if err != nil {
			overview.problem = err.Error()
		} else if result.failed > 0 {
			overview.problem = fmt.Sprintf(uiText("有 %d 个 Git 仓库的状态暂不可用"), result.failed)
		}
		for _, status := range result.repositories {
			m.cacheGitStatus(status, result.started)
		}
		m.syncGitOverviewStatuses()
		m.invalidator.Invalidate()
	}
}

// Refresh the visible list from successful reads, leaving previous snapshots
// available during a project switch or when a single repository is slow.
func (m *editorApp) syncGitOverviewStatuses() {
	overview := &m.tools.gitOverview
	var statuses []gitStatus
	for _, root := range overview.roots {
		if cached, ok := m.tools.gitStatuses[strings.ToLower(root)]; ok {
			statuses = append(statuses, cached.status)
		}
	}
	if !slices.EqualFunc(overview.repositories, statuses, func(left, right gitStatus) bool {
		return left.root == right.root && left.branch == right.branch && left.tracking == right.tracking &&
			left.operation == right.operation && left.hasCommit == right.hasCommit &&
			slices.Equal(left.remotes, right.remotes) && slices.Equal(left.changes, right.changes)
	}) {
		overview.repositories = statuses
		m.tools.git.rows = nil
	}
}

func readGitRepositoryOverview(ctx context.Context, roots []string) (gitRepositoryOverviewResult, error) {
	result := gitRepositoryOverviewResult{started: time.Now()}
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	git, err := exec.LookPath(toolName("git.exe"))
	if err != nil {
		return gitRepositoryOverviewResult{}, err
	}
	statuses := make([]gitStatus, len(roots))
	const parallelRepos = 3
	var wait sync.WaitGroup
	for worker := range min(parallelRepos, len(roots)) {
		wait.Go(func() {
			for i := worker; i < len(roots) && ctx.Err() == nil; i += parallelRepos {
				if status, err := readGitStatus(ctx, git, roots[i]); err == nil {
					statuses[i] = status
				}
			}
		})
	}
	wait.Wait()
	for _, status := range statuses {
		if status.root == "" {
			result.failed++
		} else {
			result.repositories = append(result.repositories, status)
		}
	}
	return result, nil
}

// The change tree can activate a repository directly, keeping the composer and
// all file actions scoped to its own index and branch.
func (m *editorApp) activateGitChangeRepository(root string) bool {
	git := &m.tools.git
	if root == "" || strings.EqualFold(root, git.snapshot.root) {
		return true
	}
	cached := m.tools.gitStatuses[strings.ToLower(root)]
	if !git.canChangeRepository() || !m.gitPanelInCurrentProject(root) || cached.status.root == "" {
		return false
	}
	m.setGitDirectory(root)
	git.refreshOnActivate = !cached.fresh()
	m.workspaceToolbar.git.selectRepository(root)
	m.invalidator.Invalidate()
	return true
}
