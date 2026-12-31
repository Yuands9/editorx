package editor

import (
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/keymap"
	"github.com/vivaui/viva/ui"
)

func (m *editorApp) gitLogBrowser(c ui.C, s *gitReviewState) {
	branchPane := s.docked && !s.logBranchesHidden && c.Bounds().Width >= 1120
	ui.Column(c).FillWidth().Grow(1).MinHeight(0).Gap(8).Children(func() {
		ui.Row(c.Part("filters")).FillWidth().Gap(6).Items(ui.Center).Children(func() {
			if !branchPane {
				if ui.Select(c.Part("branch"), &s.logQuery.reference, gitLogReferences(s), gitLogReferenceLabel).
					Label(uiText("提交记录分支范围")).Width(200).Height(30).Disabled(s.log != nil).Changed() {
					c.After(func() { s.loadLog(false) })
				}
			}
			if s.docked && c.Bounds().Width >= 1120 && ui.Button(c.Part("branch-pane"), uiText("分支列表")).Icon(gitBranchIcon).
				Ghost().Height(28).Tooltip(uiText("展开或收起分支列表")).Clicked() {
				c.After(func() { s.logBranchesHidden = !s.logBranchesHidden })
			}
			search := ui.TextField(c.Part("search"), &s.logSearch, uiText("搜索提交记录"), uiText("说明、哈希、分支或标签")).Grow(1).MinWidth(90).Height(32)
			author := ui.TextField(c.Part("author"), &s.logAuthor, uiText("提交作者"), uiText("所有作者")).Width(130).Height(32)
			if ui.Button(c.Part("search-button"), uiText("搜索提交")).Icon(searchIcon).Height(32).Disabled(s.log != nil).Clicked() || (search.Submitted() || author.Submitted()) && s.log == nil {
				c.After(func() { s.loadLog(false) })
			}
		})
		ui.Row(c.Part("tools")).FillWidth().Gap(6).Items(ui.Center).Children(func() {
			if s.docked {
				if ui.Button(c.Part("activity"), uiText("操作记录")).Icon(historyCompareIcon).Ghost().Height(28).Clicked() {
					c.After(func() { m.gitActivity.page = "history" })
				}
				if c.Bounds().Width >= 1000 {
					for _, entry := range slices.Backward(m.gitOperations.items) {
						if entry.next == gitNoticeUpdate && entry.report != nil && editorPathsEqual(entry.root, s.root) {
							if ui.Button(c.Part("last-update"), uiText("本次更新")).Ghost().Height(28).Clicked() {
								c.After(func() { m.openGitReport(entry) })
							}
							break
						}
					}
				}
			}
			if len(s.logBack) != 0 && ui.Button(c.Part("back"), uiText("返回上一次提交位置")).Icon(chevronLeftIcon).IconOnly().
				Ghost().Size(28, 28).Tooltip(uiText("返回上一次提交位置")).Disabled(s.log != nil).Clicked() {
				c.After(func() { m.returnGitLog(s) })
			}
			if ui.Select(c.Part("date"), &s.logDate, []string{"", "7 days ago", "30 days ago", "90 days ago"}, func(value string) string {
				return uiText(map[string]string{"": "全部时间", "7 days ago": "最近 7 天", "30 days ago": "最近 30 天", "90 days ago": "最近 90 天"}[value])
			}).Label(uiText("提交时间范围")).Width(140).Height(28).Disabled(s.log != nil).Changed() {
				c.After(func() { s.logQuery.since = s.logDate; s.loadLog(false) })
			}
			if ui.Button(c, uiText("清除筛选")).Ghost().Height(28).Disabled(s.log != nil).Clicked() {
				c.After(func() {
					s.logSearch.SetText("")
					s.logAuthor.SetText("")
					s.logQuery, s.logDate = gitLogQuery{}, ""
					if s.docked {
						s.logScope = ""
					}
					s.loadLog(false)
				})
			}
			if s.logAnchor.hash == "" && ui.Button(c.Part("pick-base"), uiText("设为比对起点")).Icon(historyCompareIcon).Ghost().Height(28).
				Tooltip(uiText("标记当前提交，再选择另一条提交比对")).Disabled(s.revision == "" || s.log != nil).Clicked() {
				c.After(func() { s.logAnchor = s.selectedLogCommit() })
			}
			ui.Slot(c).Grow(1)
			if s.log != nil {
				ui.Text(c, uiText("正在读取提交记录…")).FontSize(12).Muted()
			} else {
				ui.Text(c, fmt.Sprintf(uiText("已加载 %d 条提交"), len(s.commits))).FontSize(12).Muted()
				if s.logUpstream.available {
					for _, scope := range []struct {
						ref, label string
						count      int
					}{{gitLogOutgoing, "本地独有 %d", len(s.logUpstream.outgoing)}, {gitLogIncoming, "上游独有 %d", s.logUpstream.incoming}} {
						button := ui.Button(c.Key(scope.ref), fmt.Sprintf(uiText(scope.label), scope.count)).Ghost().Height(27).FontSize(11).
							Tooltip(uiText("按最近一次获取的上游引用筛选，点击已选项可取消"))
						if scope.ref == s.logQuery.reference {
							button.Secondary()
						}
						if button.Clicked() {
							c.After(func() {
								if s.logQuery.reference == scope.ref {
									s.logQuery.reference = ""
								} else {
									s.logQuery.reference = scope.ref
								}
								s.loadLog(false)
							})
						}
					}
				}
			}
			if ui.Button(c, uiText("刷新提交记录")).Icon(refreshIcon).Ghost().Height(28).Disabled(s.log != nil).Clicked() {
				c.After(s.refreshLog)
			}
		})
		if s.logAnchor.hash != "" {
			ui.Row(c.Part("compare-selection")).FillWidth().Gap(6).Items(ui.Center).Children(func() {
				short := s.logAnchor.hash[:min(8, len(s.logAnchor.hash))]
				ui.Text(c, uiText("比对起点")+" · "+short+" "+s.logAnchor.subject).Grow(1).MinWidth(0).Ellipsis().Muted()
				selected := s.selectedLogCommit()
				if ui.Button(c.Part("compare"), uiText("比对所选提交")).Icon(historyCompareIcon).Outline().Height(28).
					Disabled(selected.hash == "" || selected.hash == s.logAnchor.hash || s.log != nil).Clicked() {
					c.After(func() { m.openGitCommitComparison(s, s.logAnchor, selected) })
				}
				if ui.Button(c.Part("clear-anchor"), uiText("清除比对起点")).Icon(closeIcon).IconOnly().Ghost().Size(27, 28).
					Tooltip(uiText("清除比对起点")).Clicked() {
					c.After(func() { s.logAnchor = gitCommitRecord{} })
				}
			})
		}
		m.gitLogNavigationView(c.Part("navigation"), s)
		if s.problem != "" {
			ui.Wrap(c, s.problem).FillWidth().Color(m.theme.Danger).FontSize(12)
		}
		if s.logSplit.Pos == 0 {
			s.logSplit.Pos = max(320, (c.Bounds().Width-6)*.65)
		}
		ui.Row(c.Part("content")).FillWidth().Grow(1).MinHeight(0).Children(func() {
			if branchPane {
				m.gitLogBranchPane(c.Part("branches"), s)
			}
			ui.Column(c.Part("commits-panel")).Width(s.logSplit.Pos).FillHeight().MinWidth(0).Gap(4).Children(func() {
				m.gitLogTable(c.Part("table"), s)
				if s.logHasMore && ui.Button(c, uiText("加载更多提交")).Ghost().FillWidth().Height(30).Disabled(s.log != nil).Clicked() {
					c.After(func() { s.loadLog(true) })
				}
			})
			ui.Splitter(c.Part("divider"), &s.logSplit).Mins(300, 260).SplitterThickness(8).Label(uiText("调整提交记录和详情宽度"))
			ui.Column(c.Part("details-panel")).Grow(1).MinWidth(0).FillHeight().Gap(6).PadLeft(6).Children(func() {
				m.gitLogDetails(c.Part("details"), s)
			})
		})
	})
}

func gitLogReferences(s *gitReviewState) []string {
	refs := []string{"", "all"}
	if s.logUpstream.available {
		refs = append(refs, gitLogOutgoing, gitLogIncoming)
	}
	return append(refs, s.logReferences...)
}

func gitLogReferenceLabel(ref string) string {
	switch {
	case ref == "":
		return uiText("当前分支")
	case ref == "all":
		return uiText("所有分支和标签")
	case ref == gitLogOutgoing:
		return uiText("本地独有提交")
	case ref == gitLogIncoming:
		return uiText("上游独有提交")
	case strings.HasPrefix(ref, "refs/heads/"):
		return uiText("本地分支") + " · " + strings.TrimPrefix(ref, "refs/heads/")
	case strings.HasPrefix(ref, "refs/remotes/"):
		return uiText("远程分支") + " · " + strings.TrimPrefix(ref, "refs/remotes/")
	default:
		return uiText("标签") + " · " + strings.TrimPrefix(ref, "refs/tags/")
	}
}

func (m *editorApp) gitLogBranchPane(c ui.C, s *gitReviewState) {
	refs := gitLogReferences(s)
	ui.Column(c).Width(190).Shrink(0).MinHeight(0).FillHeight().PadRight(5).Gap(3).Children(func() {
		ui.Text(c, uiText("分支")).Bold().FontSize(12).Pad(5)
		ui.List(c.Part("references"), &s.logRefList, len(refs), func(row ui.ListRow) {
			ref := refs[row.Index]
			label := gitLogReferenceLabel(ref)
			row.Element.Height(28).Children(func() {
				item := ui.Button(row.C, label).Ghost().FillWidth().Height(27).Justify(ui.Start).
					FontSize(12).Ellipsis().Tooltip(label).Disabled(s.log != nil)
				if ref == s.logQuery.reference {
					item.Secondary()
				}
				if item.Clicked() && ref != s.logQuery.reference {
					c.After(func() { s.logQuery.reference = ref; s.loadLog(false) })
				}
			})
		}).FillWidth().Grow(1).MinHeight(0).Scrollbars().Label(uiText("提交记录分支范围"))
	})
}

func (m *editorApp) gitLogTable(c ui.C, s *gitReviewState) {
	wide := min(s.logSplit.Pos, (c.Bounds().Width-40)*.65) >= 620
	ui.Row(c.Part("headings")).FillWidth().Height(28).PadRight(10).Gap(8).Items(ui.Center).Background(m.theme.Card).Children(func() {
		ui.Slot(c.Part("graph-heading")).Width(s.logGraphWidth).Shrink(0)
		ui.Text(c, uiText("提交说明")).Bold().FontSize(12).Grow(1)
		if wide {
			ui.Text(c, uiText("作者")).Width(100).Muted().FontSize(12)
			ui.Text(c, uiText("提交时间")).Width(122).Muted().FontSize(12)
			ui.Text(c, uiText("哈希")).Width(70).Muted().FontSize(12)
		}
	})
	if len(s.commits) == 0 && s.log == nil {
		ui.Text(c, uiText("没有符合条件的提交记录")).Muted().Pad(16)
	}
	s.logList.Label = func(i int) string { return s.commits[i].subject }
	ui.List(c.Part("commits"), &s.logList, len(s.commits), func(row ui.ListRow) {
		record := s.commits[row.Index]
		height := float32(60)
		if s.docked {
			height = 45
		}
		if wide {
			height = 42
		}
		row.Element.Height(height).Children(func() {
			item := ui.Row(row.C).Fill().Gap(8).Radius(6)
			item.HitWith(ui.ID(row.C.Part("record")), uiText("查看提交 ")+record.hash, gfx.HitOptions{Role: gfx.RoleButton}).
				Tooltip(record.subject + "\n" + record.author + " · " + gitLogTime(record.at) + "\n" + record.hash).
				Hover(ui.Look{}.Background(m.theme.Hover))
			if record.hash == s.revision || record.hash == s.logAnchor.hash {
				item.Background(m.theme.Selection)
			}
			item.Children(func() {
				if row.Index < len(s.logGraph) {
					m.gitLogGraphCell(row.C.Part("graph"), s.logGraphWidth, s.logGraph[row.Index], s.logUpstream.outgoing[record.hash])
				}
				ui.Column(row.C.Part("commit-fields")).Grow(1).MinWidth(0).PadRight(10).PadY(5).Gap(3).Children(func() {
					ui.Row(row.C).FillWidth().Items(ui.Center).Gap(8).Children(func() {
						ui.Text(row.C, record.subject).FontSize(13).Grow(1).MinWidth(0).Ellipsis()
						if record.hash == s.logAnchor.hash {
							ui.Text(row.C, uiText("起点")).FontSize(10).Color(m.theme.Ring).Shrink(0)
						}
						if s.logUpstream.outgoing[record.hash] {
							ui.Text(row.C, uiText("待推送")).Color(m.theme.Success).FontSize(10).Shrink(0)
						}
						if wide {
							ui.Text(row.C, record.author).FontSize(12).Width(100).Ellipsis()
							ui.Text(row.C, gitLogTime(record.at)).FontSize(11).Width(122).Muted().Ellipsis()
							ui.Text(row.C, record.hash[:min(8, len(record.hash))]).FontSize(11).Width(70).Muted()
						}
					})
					if !wide {
						ui.Row(row.C).FillWidth().Items(ui.Center).Gap(8).Children(func() {
							ui.Text(row.C, record.author).FontSize(11).Grow(1).MinWidth(0).Ellipsis().Muted()
							ui.Text(row.C, gitLogTime(record.at)).FontSize(11).Muted().Shrink(0)
							ui.Text(row.C, record.hash[:min(8, len(record.hash))]).FontSize(11).Muted().Shrink(0)
						})
					}
				})
			})
			if item.Clicked() {
				multi := item.ClickModifiers()&keymap.Primary != 0
				row.C.After(func() {
					if multi && record.hash == s.logAnchor.hash {
						s.logAnchor = gitCommitRecord{}
						return
					}
					if multi && s.logAnchor.hash == "" && record.hash != s.revision {
						s.logAnchor = s.selectedLogCommit()
					}
					if s.revision != record.hash {
						m.showGitLogPosition(s, gitLogPosition{commit: record})
					} else {
						s.logList.Select(row.Index)
					}
				})
			}
			ui.ContextMenu(row.C.Part("actions"), item, func(menu *ui.MenuItems) {
				if menu.Item(uiText("与工作区比对")).Icon(historyCompareIcon).Clicked() {
					row.C.After(func() { m.openGitCommitComparison(s, record, gitCommitRecord{}) })
				}
				if s.logAnchor.hash != "" && s.logAnchor.hash != record.hash &&
					menu.Item(uiText("与比对起点比对")).Icon(historyCompareIcon).Clicked() {
					row.C.After(func() { m.openGitCommitComparison(s, s.logAnchor, record) })
				}
				if menu.Item(uiText("设为比对起点")).Disabled(s.logAnchor.hash == record.hash).Clicked() {
					row.C.After(func() { s.logAnchor = record })
				}
				if menu.Item(uiText("导出此提交的补丁…")).Icon(exportIcon).Clicked() {
					row.C.After(func() { m.exportGitPatch(gitPatchSource{root: s.root, revision: record.hash, scope: s.logScope}) })
				}
				menu.Separator()
				m.gitLogNavigationItems(row.C, menu, s, record)
				menu.Separator()
				if s.docked && menu.Item(uiText("从此提交开始交互式变基…")).Disabled(len(strings.Fields(record.parents)) != 1).Clicked() {
					row.C.After(func() { m.openGitInteractiveRebase(s.root, record.hash) })
				}
				if s.docked {
					menu.Sub(uiText("提交操作"), func(items *ui.MenuItems) {
						for _, action := range []gitAction{gitUndoLocal, gitResetTo, gitFixup, gitHosting} {
							if items.Item(uiText(string(action)) + "…").Clicked() {
								row.C.After(func() { m.openGitRepoAction(action, s.root, record.hash) })
							}
						}
					})
				}
				if s.docked && menu.Item(uiText("在此提交创建标签…")).Clicked() {
					row.C.After(func() { m.openGitTags(s.root, record.hash) })
				}
				if s.docked && menu.Item(uiText("推送至此提交")+"…").Clicked() {
					row.C.After(func() {
						repo := m.workspaceToolbar.git.repository(s.root)
						if repo.head == "" && m.tools.git.snapshot.root == s.root {
							m.openGitStatusPush(m.tools.git.snapshot, m.tools.git.remote)
						} else {
							m.openToolbarGitPush(repo)
						}
						if d := m.workspaceToolbar.git.confirm; d != nil && d.push != nil && d.repo.root == s.root {
							d.push.options.until = record.hash
							d.previewPush()
						}
					})
				}
				for _, entry := range []struct {
					action gitAction
					label  string
				}{
					{gitCherryPickCommit, "拣选到当前分支"},
					{gitRevertCommit, "撤销此提交"},
				} {
					if menu.Item(uiText(entry.label)).Clicked() {
						row.C.After(func() { m.openGitReplayDialog(s, record, entry.action) })
					}
				}
			})
		})
	}).FillWidth().Grow(1).MinHeight(0).Scrollbars().Label(uiText("提交列表"))
	if index := s.logList.Selected(); s.logList.Changed() && index >= 0 && index < len(s.commits) && s.commits[index].hash != s.revision {
		c.After(func() { m.showGitLogPosition(s, gitLogPosition{commit: s.commits[index]}) })
	}
}

func (s *gitReviewState) selectedLogCommit() gitCommitRecord {
	if s.logPinned.hash == s.revision && s.revision != "" {
		return s.logPinned
	}
	for _, commit := range s.commits {
		if commit.hash == s.revision {
			return commit
		}
	}
	return gitCommitRecord{}
}

func gitLogTime(value string) string {
	if at, err := time.Parse(time.RFC3339, value); err == nil {
		return at.Local().Format("2006-01-02 15:04")
	}
	return value
}

func (m *editorApp) gitLogDetails(c ui.C, s *gitReviewState) {
	selectedCommit := s.selectedLogCommit()
	record := &selectedCommit
	if record.hash == "" {
		ui.Text(c, uiText("选择提交查看详情和变更文件")).Muted().FontSize(12)
		return
	}
	if !s.docked {
		m.gitLogCommitDetails(c.Part("metadata"), s, record)
		ui.Slot(c).FillWidth().Height(1).Background(m.workbenchEdge())
	}
	parents := strings.Fields(record.parents)
	ui.Row(c.Part("file-heading")).FillWidth().Gap(5).Items(ui.Center).Children(func() {
		heading := uiText("变更文件 · %d")
		if m.gitActivity.report == s {
			heading = uiText("当前提交的文件 · %d")
		}
		ui.Text(c, fmt.Sprintf(heading, len(s.changes))).Bold().FontSize(13).Grow(1).MinWidth(0).Ellipsis()
		if len(parents) > 1 {
			options := make([]int, len(parents))
			for i := range options {
				options[i] = i + 1
			}
			selectedParent := s.logMainline
			if ui.Select(c.Part("merge-parent"), &selectedParent, options, func(number int) string {
				hash := parents[number-1]
				return fmt.Sprintf(uiText("父提交 %d · %s"), number, hash[:min(8, len(hash))])
			}).Label(uiText("选择比对父提交")).Width(146).Height(28).Disabled(s.files != nil).Changed() {
				c.After(func() {
					position := m.currentGitLogPosition(s)
					position.mainline = selectedParent
					m.showGitLogPosition(s, position)
				})
			}
		}
		label := uiText("与工作区比对")
		compare := ui.Button(c.Part("compare-local"), label).Icon(historyCompareIcon).Ghost().Height(28).Shrink(0).Tooltip(label)
		if len(parents) > 1 {
			compare.IconOnly().Size(28, 28)
		}
		if compare.Clicked() {
			c.After(func() { m.openGitCommitComparison(s, *record, gitCommitRecord{}) })
		}
	})
	if s.files != nil {
		ui.Text(c, uiText("正在读取文件列表…")).Muted().FontSize(12)
	}
	s.fileList.Label = func(i int) string { return s.changes[i].path }
	ui.List(c.Part("files"), &s.fileList, len(s.changes), func(row ui.ListRow) {
		change := s.changes[row.Index]
		height := float32(52)
		if s.docked {
			height = 40
		}
		row.Element.Height(height).Children(func() {
			item := ui.Row(row.C).Fill().PadX(6).Gap(7).Items(ui.Center).Radius(6)
			preview := m.tools.git.review
			selected := s.docked && preview != nil && preview.inline && preview.auditOnly &&
				preview.root == s.root && preview.revision == s.revision && preview.parent == s.parent && preview.change == change
			item.HitWith(ui.ID(row.C.Part("file")), uiText("查看提交文件 ")+change.path, gfx.HitOptions{Role: gfx.RoleButton, Selected: selected}).
				Tooltip(filepath.Join(s.root, change.path)).Hover(ui.Look{}.Background(m.theme.Hover))
			if selected {
				item.Background(m.theme.Selection)
			}
			item.Children(func() {
				icon, color := m.fileAppearance(change.path)
				ui.Icon(row.C, icon).Size(16, 16).Color(color).Shrink(0)
				ui.Column(row.C).Grow(1).MinWidth(0).Gap(3).Children(func() {
					ui.Text(row.C, path.Base(change.path)).FontSize(13).FillWidth().Ellipsis()
					directory := path.Dir(change.path)
					if directory == "." {
						directory = uiText("仓库根目录") + " · " + filepath.Base(s.root)
					}
					ui.Text(row.C, directory).FontSize(11).Muted().FillWidth().Ellipsis()
				})
				ui.Text(row.C, gitChangeLabel(change)).FontSize(11).Muted().Shrink(0)
			})
			if item.Clicked() {
				row.C.After(func() { m.openGitLogFile(s, change) })
			}
			ui.ContextMenu(row.C.Part("file-actions"), item, func(menu *ui.MenuItems) {
				if s.docked && menu.Item(uiText(string(gitReverseFile))+"…").Disabled(s.logMainline > 1 || len(parents) == 0 || change.original != "").Clicked() {
					row.C.After(func() { m.openGitRepoAction(gitReverseFile, s.root, record.hash, change.path) })
				}
				if s.docked && menu.Item(uiText(string(gitHosting))+"…").Clicked() {
					row.C.After(func() { m.openGitRepoAction(gitHosting, s.root, record.hash, change.path) })
				}
				if menu.Item(uiText("还原到此历史版本…")).Icon(historyCompareIcon).Disabled(strings.HasPrefix(change.status, "D")).Clicked() {
					row.C.After(func() { m.openGitRevisionRestore(s, change) })
				}
			})
		})
	}).FillWidth().Grow(1).MinHeight(0).Scrollbars().Label(uiText("提交文件列表"))
	if index, submitted := s.fileList.Submitted(); submitted && index >= 0 && index < len(s.changes) {
		c.After(func() { m.openGitLogFile(s, s.changes[index]) })
	}
	if s.docked {
		ui.Slot(c).FillWidth().Height(1).Background(m.workbenchEdge())
		m.gitLogCommitDetails(c.Part("metadata"), s, record)
	}
}

func (m *editorApp) gitLogCommitDetails(c ui.C, s *gitReviewState, record *gitCommitRecord) {
	if s.docked {
		ui.Row(c.Part("compact")).FillWidth().Height(24).Items(ui.Center).Gap(5).Children(func() {
			caption := record.author + " · " + gitLogTime(record.at) + " · " + record.hash[:min(8, len(record.hash))]
			ui.Text(c, caption).Ellipsis().Grow(1).MinWidth(0).FontSize(11).Muted().
				Hit(ui.ID(c.Part("metadata-tooltip")), caption).Tooltip(record.hash + "\n" + record.refs)
			m.gitLogCopyHash(c, record)
		})
		ui.Scroll(c.Part("message")).FillWidth().Height(26).MinHeight(26).Scrollbars().Children(func() {
			ui.Wrap(c, record.body).FillWidth().FontSize(12)
		})
		return
	}
	ui.Row(c).FillWidth().Items(ui.Center).Children(func() {
		ui.Text(c, uiText("提交详情")).Bold().Grow(1)
		m.gitLogCopyHash(c, record)
	})
	ui.Text(c, record.hash).FillWidth().Ellipsis().FontSize(11).Muted()
	ui.Text(c, record.author+" · "+gitLogTime(record.at)).FillWidth().Ellipsis().FontSize(12).Muted()
	if s.logUpstream.outgoing[record.hash] {
		ui.Text(c, uiText("待推送")).FontSize(11).Color(m.theme.Success)
	}
	if record.refs != "" {
		ui.Wrap(c, record.refs).FillWidth().FontSize(12).Color(m.theme.Ring)
	}
	messageHeight := float32(110)
	if c.Bounds().Height < 650 {
		messageHeight = 60
	}
	ui.Scroll(c.Part("message")).FillWidth().Height(messageHeight).Children(func() {
		ui.Wrap(c, record.body).FillWidth().FontSize(13)
	})
}

func (m *editorApp) gitLogCopyHash(c ui.C, record *gitCommitRecord) {
	if ui.Button(c, uiText("复制提交哈希")).Icon(copyIcon).IconOnly().Ghost().Size(26, 24).Tooltip(uiText("复制提交哈希")).Clicked() {
		_ = app.SetClipboardText(record.hash)
	}
}
