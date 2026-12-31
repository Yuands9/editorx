package editor

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/codeeditor"
)

type gitReviewState struct {
	fixedComparison                    bool
	open, history, onlyChanges, reveal bool
	inline, docked                     bool
	root, revision, parent, problem    string
	branch                             *gitBranchComparison
	commitPair                         *[2]gitCommitRecord
	compareRead                        *ui.EffectState[gitBranchComparison, int]
	logComparison                      *gitReviewState
	logAnchor, logPinned               gitCommitRecord
	logNavigation                      *gitLogNavigation
	logBack                            []gitLogPosition
	logMainline                        int
	logRestoreFile                     string
	logRestoreDiff                     bool
	stash                              *gitStashReview
	change                             gitChange
	staged                             bool
	wholeWorking, auditOnly            bool
	restoringRevision                  bool
	selected                           int
	data                               *gitReviewData
	read                               *ui.EffectState[gitReviewData, int]
	apply                              *ui.EffectState[bool, int]
	log                                *ui.EffectState[gitLogPage, int]
	files                              *ui.EffectState[gitCommitFiles, int]
	commits                            []gitCommitRecord
	changes                            []gitChange
	logList, fileList, logRefList      ui.ListState
	logBranchesHidden                  bool
	diff                               codeeditor.Diff
	logQuery                           gitLogQuery
	logSearch, logAuthor               ui.Field
	logReferences                      []string
	logGraph                           []gitGraphRow
	logGraphWidth                      float32
	logUpstream                        gitUpstreamSummary
	logHasMore, logDiff                bool
	logDate, logRestoreCommit          string
	logSplit                           ui.SplitterState
	logScope                           string
	logDirectory                       bool
	window                             *app.Window
	invalidator                        app.Invalidator
}

func (m *editorApp) openGitReview(change gitChange, staged bool) {
	s := &gitReviewState{open: true, root: m.tools.git.snapshot.root, change: change, staged: staged}
	m.tools.git.review = s
	s.reload()
}

func (m *editorApp) openGitBranchComparison(root string, comparison gitBranchComparison) {
	state := &gitReviewState{open: true, root: root, branch: &comparison, parent: comparison.base, revision: comparison.target, wholeWorking: comparison.working}
	m.tools.git.review = state
	if len(comparison.changes) > 0 {
		state.change = comparison.changes[0]
		state.reload()
	}
}

func (m *editorApp) openGitWorkingReview(change gitChange) {
	s := &gitReviewState{open: true, root: m.tools.git.snapshot.root, change: change, wholeWorking: true}
	m.tools.git.review = s
	s.reload()
}

func (s *gitReviewState) reload() {
	s.data, s.problem, s.selected = nil, "", 0
	s.diff = codeeditor.Diff{}
	s.readDiff()
}

func (s *gitReviewState) readDiff() {
	root, change, staged, revision, parent := s.root, s.change, s.staged, s.revision, s.parent
	wholeWorking := s.wholeWorking
	s.read = ui.NewEffect[gitReviewData, int](func(ctx context.Context) (gitReviewData, error) {
		if wholeWorking {
			if parent != "" {
				return readGitWorkingReviewFrom(ctx, root, change, parent)
			}
			return readGitWorkingReview(ctx, root, change)
		}
		return readGitReview(ctx, root, change, staged, revision, parent)
	})
}

func (m *editorApp) openGitLog() {
	m.openGitLogAt(m.tools.git.snapshot.root, "", true)
}

func (s *gitReviewState) loadLog(more bool) {
	s.problem = ""
	if more {
		s.logQuery.offset += gitLogPageSize
	} else {
		s.logRestoreCommit = ""
		s.logPinned, s.logNavigation = gitCommitRecord{}, nil
		s.logMainline, s.logRestoreFile, s.logRestoreDiff = 1, "", false
		s.logQuery.offset = 0
		s.logQuery.text, s.logQuery.author = strings.TrimSpace(s.logSearch.Text()), strings.TrimSpace(s.logAuthor.Text())
		s.commits, s.changes, s.data, s.read, s.files = nil, nil, nil, nil, nil
		s.logList, s.fileList = ui.ListState{}, ui.ListState{}
		s.logGraph, s.logGraphWidth, s.logUpstream = nil, 0, gitUpstreamSummary{}
		s.revision, s.problem, s.change, s.logDiff = "", "", gitChange{}, false
	}
	query, root := s.logQuery, s.root
	query.scope = s.logScope
	s.log = ui.NewEffect[gitLogPage, int](func(ctx context.Context) (gitLogPage, error) {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		return readGitLogPage(ctx, root, query)
	})
}

func (s *gitReviewState) refreshLog() {
	selected := s.revision
	s.loadLog(false)
	s.logRestoreCommit = selected
}

func (s *gitReviewState) selectCommit(record gitCommitRecord) {
	s.selectGitLogPosition(gitLogPosition{commit: record})
}

func (s *gitReviewState) selectGitLogPosition(position gitLogPosition) {
	record := position.commit
	s.logNavigation = nil
	if s.logPinned.hash != record.hash {
		s.logPinned = gitCommitRecord{}
	}
	s.revision, s.parent, s.problem, s.data, s.read = record.hash, "", "", nil, nil
	s.changes, s.change, s.logDiff = nil, gitChange{}, false
	s.fileList = ui.ListState{}
	s.logMainline = max(1, position.mainline)
	s.logRestoreFile, s.logRestoreDiff = position.file, position.preview
	root, mainline := s.root, s.logMainline
	s.files = ui.NewEffect[gitCommitFiles, int](func(ctx context.Context) (gitCommitFiles, error) {
		ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		return readGitCommitFilesForParent(ctx, root, record.hash, mainline)
	})
}

func (m *editorApp) gitReviewDialog(c ui.C) {
	s := m.tools.git.review
	if s == nil {
		return
	}
	m.updateGitReview(c, s, m.invalidator.Invalidate)
	if !s.inline && m.tools.git.restore == nil && m.gitRevisionRestore == nil {
		m.gitReviewModal(c, s)
	}
}

func (m *editorApp) updateGitReview(c ui.C, s *gitReviewState, invalidate func()) {
	if s.logComparison != nil {
		m.updateGitReview(c.Part("commit-compare"), s.logComparison, invalidate)
	}
	if jump := s.logNavigation; jump != nil && jump.read != nil {
		ui.Effect(c.Part("log-navigation"), jump.read, 0)
		if choices, err, done := jump.read.Take(); done {
			jump.read, jump.choices = nil, choices
			if err != nil {
				jump.problem = err.Error()
			} else if len(choices) == 1 {
				m.navigateGitLog(s, choices[0])
			}
			invalidate()
		}
	}
	if s.compareRead != nil {
		ui.Effect(c.Part("compare-read"), s.compareRead, 0)
		if comparison, err, done := s.compareRead.Take(); done {
			s.compareRead = nil
			if err != nil {
				s.problem = err.Error()
			} else {
				previous := s.change
				s.branch, s.parent, s.revision = &comparison, comparison.base, comparison.target
				s.change = gitChange{}
				if len(comparison.changes) > 0 {
					index := slices.IndexFunc(comparison.changes, func(change gitChange) bool {
						return change.path == previous.path || previous.original != "" && change.path == previous.original
					})
					s.change = comparison.changes[max(0, index)]
					s.fileList.ScrollIntoView(max(0, index))
					s.reload()
					invalidate()
				}
			}
		}
	}
	if stash := s.stash; stash != nil && stash.read != nil {
		ui.Effect(c.Part("stash-read"), stash.read, 0)
		if files, err, done := stash.read.Take(); done {
			stash.read, stash.files, stash.loaded = nil, files, err == nil
			if err != nil {
				s.problem = err.Error()
			} else if len(files) > 0 {
				s.selectGitStashFile(0)
				invalidate()
			}
		}
	}
	if s.log != nil {
		ui.Effect(c.Part("log"), s.log, 0)
		if page, err, done := s.log.Take(); done {
			s.log = nil
			if err != nil {
				s.problem = err.Error()
				if s.logQuery.offset > 0 {
					s.logQuery.offset -= gitLogPageSize
				}
			} else {
				s.logHasMore = page.hasMore
				if page.root != "" {
					s.root = page.root
				}
				if s.logQuery.offset == 0 {
					s.logReferences, s.logUpstream = page.references, page.upstream
				}
				for _, record := range page.commits {
					if !slices.ContainsFunc(s.commits, func(existing gitCommitRecord) bool { return existing.hash == record.hash }) {
						s.commits = append(s.commits, record)
					}
				}
				query := s.logQuery
				followUnloaded := page.hasMore && query.text == "" && query.author == "" && query.since == "" && s.logScope == ""
				s.logGraph, s.logGraphWidth = gitCommitGraph(s.commits, followUnloaded)
				if s.revision == "" && len(s.commits) > 0 {
					index := 0
					if selected := slices.IndexFunc(s.commits, func(record gitCommitRecord) bool { return record.hash == s.logRestoreCommit }); selected >= 0 {
						index = selected
						s.logList.ScrollIntoView(index)
					}
					s.logRestoreCommit = ""
					s.selectCommit(s.commits[index])
					if query.previewPath != "" {
						s.logRestoreFile, s.logRestoreDiff = query.previewPath, true
					}
					invalidate()
				}
			}
		}
	}
	if s.files != nil {
		ui.Effect(c.Part("files"), s.files, 0)
		if files, err, done := s.files.Take(); done {
			s.files = nil
			if err != nil {
				s.problem = err.Error()
			} else {
				s.changes, s.parent = files.changes, files.parent
				if s.logScope != "" {
					s.changes = slices.DeleteFunc(s.changes, func(change gitChange) bool {
						return !gitChangeInScope(s.root, s.logScope, s.logDirectory, change)
					})
				}
				if len(s.changes) > 0 {
					i := slices.IndexFunc(s.changes, func(change gitChange) bool { return change.path == s.logRestoreFile })
					s.change = s.changes[max(0, i)]
					if i >= 0 {
						s.fileList.Select(i)
						s.fileList.ScrollIntoView(i)
					}
					if s.auditOnly {
						s.reload()
					} else if i >= 0 && s.logRestoreDiff {
						m.openGitLogFile(s, s.change)
					}
				}
				s.logRestoreFile, s.logRestoreDiff = "", false
				invalidate()
			}
		}
	}
	if s.read != nil {
		ui.Effect(c.Part("read"), s.read, 0)
		if data, err, done := s.read.Take(); done {
			s.read = nil
			if err != nil {
				s.data, s.problem = nil, err.Error()
			} else {
				s.data, s.reveal = &data, true
				s.selected = min(s.selected, max(0, s.diffCount()-1))
			}
			invalidate()
		}
	}
	if s.apply != nil {
		ui.Effect(c.Part("apply"), s.apply, 0)
		if _, err, done := s.apply.Take(); done {
			s.apply = nil
			action := gitStage
			if s.data != nil && s.data.staged {
				action = gitUnstage
			}
			if err != nil {
				m.notifyGitResult(string(action), err.Error())
				s.problem = err.Error()
			} else {
				m.notifyGitResult(string(action), "")
				s.problem = ""
				s.readDiff()
				m.startGit(gitRefresh, "", nil)
				m.invalidator.Invalidate()
			}
		}
	}
}

func (m *editorApp) gitReviewModal(c ui.C, s *gitReviewState) {
	busy := s.apply != nil || m.tools.git.request != nil
	closeReview := func() {
		if m.tools.git.review == s {
			m.tools.git.review = nil
			m.invalidator.Invalidate()
		}
	}
	title := uiText("Git 差异")
	if s.stash != nil {
		title = uiText("贮藏差异") + " · " + m.gitRepositoryLabel(s.root)
	}
	if s.branch != nil {
		source := s.branch.source
		if source == "" {
			source = "HEAD"
		}
		title = uiText("分支比对") + " · " + source + " → " + s.branch.name
		if s.branch.working {
			title = uiText("比对工作区") + " · " + s.branch.name
		}
	}
	if s.commitPair != nil {
		label := "提交比对"
		if s.wholeWorking {
			label = "提交与工作区比对"
		}
		title = uiText(label) + " · " + m.gitRepositoryLabel(s.root)
	}
	if s.history {
		title = uiText("Git 提交记录") + " · " + filepath.Base(s.root)
	}
	ui.ModalWith(c, &s.open, title, ui.ModalSpec{Width: min(1560, c.Bounds().Width-24), Height: min(940, c.Bounds().Height-24), NoClose: s.apply != nil}, func() {
		m.gitReviewBody(c, s, busy)
	}, func() {
		if !s.history && s.stash == nil && s.commitPair == nil && s.change.path != "" && ui.Button(c.Part("refresh-diff"), uiText("刷新差异")).Icon(refreshIcon).Ghost().Disabled(busy || s.read != nil).Clicked() {
			c.After(s.reload)
		}
		if s.commitPair != nil && !s.wholeWorking && s.branch != nil && len(s.branch.changes) != 0 &&
			ui.Button(c.Part("export"), uiText("导出比对补丁…")).Icon(exportIcon).Outline().Disabled(busy).Clicked() {
			c.After(func() { m.exportGitPatch(gitPatchSource{root: s.root, base: s.parent, revision: s.revision}) })
		}
		if stash := s.stash; stash != nil {
			ready := !busy && stash.read == nil && stash.loaded
			for _, action := range []struct {
				run   gitAction
				label string
			}{{gitStashApply, "应用此贮藏"}, {gitStashPop, "弹出此贮藏"}} {
				if ui.Button(c.Key(action.label), uiText(action.label)).Outline().Disabled(!ready).Clicked() {
					c.After(func() {
						m.startGit(action.run, stash.ref+"\x00"+stash.oid, nil)
						if m.tools.git.request != nil {
							closeReview()
						}
					})
				}
			}
		}
		if ui.Button(c.Part("close-git-review"), uiText("关闭")).Ghost().Disabled(s.apply != nil).Clicked() {
			c.After(closeReview)
		}
	})
	if !s.open {
		c.After(closeReview)
	}
}

func (m *editorApp) gitReviewBody(c ui.C, s *gitReviewState, busy bool) {
	if comparison := s.logComparison; comparison != nil {
		if ui.Button(c.Part("return-from-compare"), uiText("返回提交记录")).Icon(chevronLeftIcon).Ghost().Height(30).Clicked() {
			c.After(func() { s.logComparison = nil })
		}
		if !comparison.wholeWorking && comparison.branch != nil && len(comparison.branch.changes) != 0 &&
			ui.Button(c.Part("export-compare"), uiText("导出比对补丁…")).Icon(exportIcon).Ghost().Disabled(busy).Clicked() {
			c.After(func() {
				m.exportGitPatch(gitPatchSource{root: comparison.root, base: comparison.parent, revision: comparison.revision})
			})
		}
		m.gitReviewBody(c.Part("compare"), comparison, busy)
		return
	}
	if s.history && !s.logDiff {
		m.gitLogBrowser(c.Part("history"), s)
		return
	}
	if s.history && ui.Button(c.Part("return-to-log"), uiText("返回提交记录")).Icon(chevronLeftIcon).Ghost().Height(30).Clicked() {
		c.After(func() { s.logDiff, s.data, s.read = false, nil, nil })
	}
	ui.Row(c).FillWidth().Grow(1).MinHeight(0).Gap(8).Children(func() {
		if s.stash != nil {
			m.gitStashReviewFiles(c.Part("stash-files"), s, busy)
		} else if s.branch != nil && len(s.branch.changes) > 0 {
			ui.Column(c.Part("file-pane")).Width(min(290, max(185, c.Bounds().Width*.25))).Shrink(0).FillHeight().Gap(4).Children(func() {
				ui.Text(c, fmt.Sprintf(uiText("变更文件 · %d"), len(s.branch.changes))).Bold().FontSize(12).Pad(5)
				s.fileList.Label = func(i int) string { return s.branch.changes[i].path }
				ui.List(c.Part("branch-files"), &s.fileList, len(s.branch.changes), func(row ui.ListRow) {
					change := s.branch.changes[row.Index]
					row.Element.Height(34).Children(func() {
						label := change.path
						if change.original != "" {
							label = change.original + " → " + change.path
						}
						selected := s.change == change
						status := gitChangeLabel(change)
						item := ui.Row(row.C).Fill().PadX(7).Gap(6).Items(ui.Center).Radius(6)
						item.HitWith(ui.ID(row.C.Part("item")), status+" · "+label,
							gfx.HitOptions{Role: gfx.RoleButton, Selected: selected}).Tooltip(label).
							Hover(ui.Look{}.Background(m.theme.Hover))
						if selected {
							item.Background(m.theme.Selection)
						}
						item.Children(func() {
							icon, color := m.fileAppearance(change.path)
							ui.Icon(row.C, icon).Size(15, 15).Color(color).Shrink(0)
							ui.Text(row.C, label).Grow(1).MinWidth(0).Ellipsis()
							ui.Text(row.C, status).FontSize(11).Muted().Shrink(0)
						})
						if item.Clicked() && !selected {
							c.After(func() { s.change = change; s.reload() })
						}
					})
				}).FillWidth().Grow(1).MinHeight(0).Scrollbars().Label(uiText("比对文件列表"))
			})
			if i, submitted := s.fileList.Submitted(); submitted && i >= 0 && i < len(s.branch.changes) && s.change != s.branch.changes[i] {
				c.After(func() { s.change = s.branch.changes[i]; s.reload() })
			}
		}
		ui.Column(c.Part("body")).Grow(1).MinWidth(0).FillHeight().Gap(6).Children(func() {
			if s.commitPair != nil && s.wholeWorking &&
				ui.Button(c.Part("refresh-worktree"), uiText("刷新工作区比对")).Icon(refreshIcon).Ghost().Height(28).
					Disabled(busy || s.compareRead != nil).Clicked() {
				c.After(s.readCommitComparison)
			}
			if s.commitPair != nil && s.data == nil {
				m.gitCommitComparisonHeader(c.Part("commit-pair"), s)
			}
			if s.branch != nil && !s.branch.working && s.commitPair == nil {
				ui.Text(c, fmt.Sprintf(uiText("当前分支独有 %d 个提交 · 目标分支独有 %d 个提交"), s.branch.ahead, s.branch.behind)).FontSize(12).Muted()
			}
			if s.branch != nil && len(s.branch.changes) == 0 {
				message := "两个分支的文件内容相同"
				if s.branch.working {
					message = "工作区与所选分支内容相同"
				}
				if s.commitPair != nil {
					message = "两次提交的文件内容相同"
					if s.wholeWorking {
						message = "当前工作区与所选提交内容相同"
						if s.logScope != "" {
							message = "此范围内没有文件差异"
						}
					}
				}
				ui.Text(c, uiText(message)).Muted()
			}
			if s.problem != "" {
				ui.Wrap(c, s.problem).FillWidth().Color(m.theme.Danger).FontSize(12)
			}
			if s.stash != nil && s.stash.read == nil && s.problem == "" && len(s.stash.files) == 0 {
				ui.Text(c, uiText("这条贮藏没有文件改动")).Muted()
			}
			if s.read != nil || s.compareRead != nil || s.log != nil || s.files != nil || s.stash != nil && s.stash.read != nil {
				ui.Text(c, uiText("正在读取 Git…")).Muted()
			}
			if s.data != nil {
				m.gitDiffBody(c.Part("diff-body"), s, busy)
			}
		})
	})
}

func (s *gitReviewState) diffCount() int {
	if len(s.data.hunks) > 0 {
		return len(s.data.hunks)
	}
	return len(s.data.comparison.diff.blocks)
}

func (s *gitReviewState) moveDiff(step int) {
	if count := s.diffCount(); count > 0 {
		s.selected, s.reveal = (s.selected+count+step)%count, true
	}
}

func (m *editorApp) gitDiffBody(c ui.C, s *gitReviewState, busy bool) {
	data := s.data
	busy = busy || s.read != nil
	title := gitReviewTitle(*data)
	if s.stash != nil || s.commitPair != nil || s.restoringRevision {
		title = data.path
		if s.change.original != "" {
			title = s.change.original + " → " + data.path
		}
	}
	if !s.restoringRevision {
		ui.Text(c, title).FontSize(12).Ellipsis().FillWidth()
	}
	count := s.diffCount()
	ui.Row(c.Part("toolbar")).FillWidth().Items(ui.Center).Gap(4).Children(func() {
		for _, step := range []struct {
			label string
			icon  gfx.Icon
			delta int
		}{{"上一个区别", historyUpIcon, -1}, {"下一个区别", historyDownIcon, 1}} {
			hint := uiText(step.label)
			if s.inline {
				if step.delta < 0 {
					hint += " · Shift+F7"
				} else {
					hint += " · F7"
				}
			}
			if ui.Button(c.Key(step.label), uiText(step.label)).Icon(step.icon).IconOnly().Ghost().Size(28, 28).Tooltip(hint).Disabled(busy || count == 0).Clicked() {
				c.After(func() { s.moveDiff(step.delta) })
			}
		}
		ui.Text(c, fmt.Sprintf("%d / %d", min(s.selected+1, count), count)).Muted().FontSize(12)
		ui.Slot(c).Grow(1)
		if s.history && s.revision != "" && !strings.HasPrefix(s.change.status, "D") &&
			ui.Button(c.Part("restore-revision"), uiText("还原到此历史版本…")).Icon(historyCompareIcon).Ghost().Height(28).
				Disabled(busy).Clicked() {
			c.After(func() { m.openGitRevisionRestore(s, s.change) })
		}
		if s.commitPair != nil && !s.wholeWorking && !s.fixedComparison && ui.Button(c.Part("swap"), uiText("交换比对方向")).Ghost().Height(28).Disabled(busy).Clicked() {
			c.After(s.swapComparedCommits)
		}
		if !s.auditOnly && ui.Button(c.Part("ask"), uiText("将差异添加到 AI")).Icon(aiAskIcon).Ghost().Height(28).
			Disabled(busy || s.read != nil || len(data.comparison.diff.blocks) == 0).Clicked() {
			c.After(func() {
				added := m.addAIGitDiff(data)
				if !added {
					s.problem = m.ai.message
					return
				}
				if s.window != nil && m.nativeWindow != nil {
					m.nativeWindow.Show()
				} else {
					s.open = false
					if m.tools.git.review == s {
						m.tools.git.review = nil
					}
				}
				m.invalidator.Invalidate()
			})
		}
		label, icon := "只看区别", collapseIcon
		if s.onlyChanges {
			label, icon = "展示全文件", expandIcon
		}
		if ui.Button(c.Part("context"), uiText(label)).Icon(icon).IconOnly().Ghost().Size(28, 28).Tooltip(uiText(label)).Clicked() {
			c.After(func() { s.onlyChanges = !s.onlyChanges; s.reveal = true })
		}
		if len(data.hunks) > 0 && !s.auditOnly {
			action := "暂存此块"
			if data.staged {
				action = "取消暂存此块"
			}
			if !data.staged && data.revision == "" && ui.Button(c.Part("restore-hunk"), uiText(string(gitRestoreHunk)+"…")).
				Ghost().Height(28).Disabled(busy).Clicked() {
				c.After(func() { m.openGitHunkRestore(s) })
			}
			if ui.Button(c.Part("hunk"), uiText(action)).Height(28).Disabled(busy).Clicked() {
				c.After(func() {
					selected, snapshot := s.selected, *data
					s.problem = ""
					s.apply = ui.NewEffect[bool, int](func(ctx context.Context) (bool, error) {
						err := applyGitHunk(ctx, snapshot, selected)
						return err == nil, err
					})
				})
			}
		}
	})
	if s.stash != nil {
		before := "贮藏前"
		if s.parent == "" {
			before = "原先不存在"
		}
		ui.Row(c.Part("versions")).FillWidth().Gap(12).Items(ui.Center).Children(func() {
			ui.Text(c, uiText(before)).Grow(1).MinWidth(0).FontSize(12).Muted()
			ui.Text(c, uiText("贮藏内容")).Grow(1).MinWidth(0).FontSize(12).Muted()
		})
	} else if s.commitPair != nil {
		m.gitCommitComparisonHeader(c.Part("versions"), s)
	} else if data.revision != "" {
		ui.Row(c.Part("versions")).FillWidth().Gap(12).Items(ui.Center).Children(func() {
			ui.Text(c, uiText("提交前")+" · "+s.parent[:min(8, len(s.parent))]).Grow(1).MinWidth(0).Ellipsis().FontSize(12).Muted()
			ui.Text(c, uiText("此提交")+" · "+data.revision[:min(8, len(data.revision))]).Grow(1).MinWidth(0).Ellipsis().FontSize(12).Muted()
		})
	}
	result := data.comparison.diff.full
	var separators map[int]string
	if s.onlyChanges {
		result, separators = data.comparison.diff.changes, data.comparison.diff.separators
	}
	var rows components.CodeDiffHunk
	if count > 0 {
		if len(data.hunks) > 0 {
			rows = data.hunks[s.selected].rows(result)
		} else {
			rows = data.comparison.diff.blocks[s.selected].visibleRange(s.onlyChanges)
		}
	}
	s.diff.Snapshot = components.CodeDiffSnapshot{Result: result, Value: data.comparison.current.saved, ReadOnly: true,
		CenterGutters: true, Language: documentFormat(filepath.Base(data.path)), Highlight: m.highlightHistoryLine,
		RowSeparators: separators, ActiveRows: rows, FontSize: float32(m.editorPrefs.FontSize), TabWidth: m.editorPrefs.TabWidth,
		MonoFace: gfx.MonoFamily(m.editorPrefs.FontFamily), VerticalScrollbarID: gfx.Item(1), HorizontalScrollbarID: gfx.Item(2)}
	codeeditor.DiffView(c.Part("diff"), uiText("Git 文件差异"), &s.diff).FillWidth().Grow(1).MinHeight(0).DrawOver(func(d *ui.DrawContext) {
		if s.reveal && count > 0 {
			s.reveal = false
			s.diff.Code.RevealRow(rows.Start)
			d.Canvas.RequestFrame()
		}
	})
}
