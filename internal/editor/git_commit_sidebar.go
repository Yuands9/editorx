package editor

import (
	"fmt"
	"slices"
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const gitShelfPrefix = "[EditorX Shelf] "
const gitSidebarCompactHeight = 670

func (m *editorApp) gitSidebarHeight(c ui.C) float32 {
	height := c.Bounds().Height
	if m.ide != nil && m.ide.dock.expanded && m.ide.dock.open[0] != ideToolCount && m.maximizedPanel != panelGit {
		height = min(height, m.ide.dock.split(0).Pos)
	} else if m.tools.gitLogDockOpen && m.maximizedPanel != panelGit {
		height = min(height, m.tools.split.Pos)
	}
	return height
}

func (m *editorApp) gitSidebarCompact(c ui.C) bool {
	return m.gitSidebarHeight(c) < gitSidebarCompactHeight
}

func (m *editorApp) gitSidebar(c ui.C, blocked bool) {
	m.workspacePanel(c).Fill().MinWidth(0).MinHeight(0).Children(func() {
		ui.Row(c.Part("header")).FillWidth().Height(38).PadX(8).Gap(4).Items(ui.Center).Children(func() {
			m.gitCommitTabs(c.Part("pages"), blocked || m.tools.git.request != nil || m.tools.git.snapshot.root == "" || !m.gitPanelInCurrentProject(m.tools.git.directory))
			ui.Slot(c).Grow(1)
			m.panelMaximizeButton(c.Part("maximize"), panelGit, blocked)
			if ui.Button(c, uiText("关闭 Git 侧栏")).Icon(closeIcon).IconOnly().Ghost().Size(27, 28).Shrink(0).
				Tooltip(uiText("关闭 Git 侧栏")).Disabled(blocked).Clicked() {
				c.After(func() {
					m.tools.gitOpen = false
					m.focusActiveSource()
				})
			}
		})
		ui.Slot(c).FillWidth().Height(1).Background(m.workbenchEdge())
		m.gitPanel(c.Part("panel"), blocked)
	})
}

func (m *editorApp) gitCommitTabs(c ui.C, busy bool) {
	git := &m.tools.git
	for _, option := range []struct {
		id, label string
	}{{"", "提交变更"}, {"shelf", "搁置"}, {"stash", "贮藏"}} {
		button := ui.Button(c.Key(option.id), uiText(option.label)).Ghost().Height(27).PadX(7).FontSize(12).MinWidth(0).Shrink(1).Disabled(busy)
		if git.stashPage == option.id {
			button.Secondary()
		}
		if button.Clicked() {
			c.After(func() {
				git.stashPage = option.id
				git.stashList = ui.ListState{}
				if git.stashPage != "" {
					m.startGit(gitListStashes, "", nil)
				}
			})
		}
	}
}

func (m *editorApp) gitCommitTools(c ui.C, busy bool) {
	git := &m.tools.git
	m.loadGitTasks()
	selected, selectable := 0, 0
	for _, change := range git.visibleTaskChanges() {
		if !change.conflicted() && change.status != "!!" && git.matchesChange(change) {
			selectable++
			if git.commitSelected(change) {
				selected++
			}
		}
	}
	compact := m.gitSidebarCompact(c)
	count := fmt.Sprintf(uiText("已选 %d/%d"), selected, selectable)
	if !compact {
		ui.Row(c.Part("changes-heading")).FillWidth().Height(20).Items(ui.Center).Gap(7).Children(func() {
			ui.Text(c, uiText("变更")).Bold().FontSize(13).Grow(1)
			ui.Text(c.Part("selected-count"), count).FontSize(11).Muted().Ellipsis()
		})
	}
	ui.Row(c.Part("change-tools")).FillWidth().Height(27).Gap(5).Items(ui.Center).Children(func() {
		if git.snapshot.root != "" {
			m.gitTaskFilter(c.Part("task"), busy)
		} else {
			ui.Slot(c).Grow(1)
		}
		allSelected := selected == selectable
		caption := uiText("全选变更")
		if allSelected && selectable > 0 {
			caption = uiText("取消全选")
		}
		hint := caption
		if m.tools.gitOverview.project != "" {
			hint += " · " + m.gitRepositoryLabel(git.snapshot.root)
		}
		if ui.Button(c.Part("select-all"), caption).Ghost().Height(26).PadX(5).FontSize(11).
			Tooltip(hint).Disabled(busy || selectable == 0).Clicked() {
			c.After(func() {
				if git.commitSelection == nil {
					git.commitSelection = make(map[string]bool)
				}
				for _, change := range git.visibleTaskChanges() {
					if !change.conflicted() && change.status != "!!" && git.matchesChange(change) {
						git.commitSelection[change.path] = !allSelected
					}
				}
			})
		}
		if compact {
			ui.Text(c.Part("selected-count"), count).FontSize(10).Muted().Ellipsis()
		}
		search := uiText("筛选变更文件")
		if ui.Button(c.Part("filter-files"), search).Icon(searchIcon).IconOnly().Ghost().Size(25, 26).
			Tooltip(search).Disabled(busy).Clicked() {
			c.After(func() {
				git.changeSearchOpen = !git.changeSearchOpen
				if !git.changeSearchOpen {
					git.changeSearch.SetText("")
					git.changeQuery, git.rows = "", nil
				}
			})
		}
		label := uiText("变更选项")
		options := ui.Button(c.Part("options"), label).Icon(projectActionsIcon).IconOnly().Ghost().Size(25, 26).
			Tooltip(label).Disabled(busy)
		if options.Clicked() {
			git.groupMenu = !git.groupMenu
		}
		ui.Menu(c, options, &git.groupMenu, func(items *ui.MenuItems) {
			if git.snapshot.root != "" {
				m.gitTaskMenu(c.Part("task-actions"), items)
				var paths []string
				for _, change := range git.snapshot.changes {
					if git.commitSelected(change) && change.canRestoreWorktree() {
						paths = append(paths, change.path)
					}
				}
				if items.Item(uiText(string(gitRestoreMany)) + "…").Disabled(busy || len(paths) == 0).Clicked() {
					c.After(func() { m.openGitRepoAction(gitRestoreMany, git.snapshot.root, "", paths...) })
				}
				items.Separator()
			}
			for _, option := range []struct {
				label    string
				icon     gfx.Icon
				collapse bool
			}{{"展开全部变更", expandAllIcon, false}, {"折叠全部变更", collapseAllIcon, true}} {
				if items.Item(uiText(option.label)).Icon(option.icon).Disabled(len(m.gitCommitRows()) == 0).Clicked() {
					c.After(func() {
						git.collapseAll, git.collapsed, git.rows = option.collapse, nil, nil
						git.tree = ui.TreeState{}
					})
				}
			}
			items.Separator()
			for _, option := range []struct {
				label   string
				value   *bool
				checked bool
			}{{"按目录分组", &git.flatChanges, !git.flatChanges}, {"按仓库分组", &git.groupRepository, git.groupRepository},
				{"按模块分组", &git.groupModule, git.groupModule}, {"显示忽略文件", &git.showIgnored, git.showIgnored}} {
				keepRepositoryGroups := option.value == &git.groupRepository && m.tools.gitOverview.project != ""
				item := items.Item(uiText(option.label)).Icon(blankMenuIcon).Disabled(keepRepositoryGroups)
				if option.checked || keepRepositoryGroups {
					item.Icon(passwordCopiedIcon)
				}
				if item.Clicked() {
					c.After(func() {
						*option.value = !*option.value
						git.rows, git.collapsed = nil, nil
						if git.showIgnored && option.value == &git.showIgnored {
							m.startGit(gitListIgnored, "", nil)
						}
					})
				}
			}
		})
	})
	if git.changeSearchOpen {
		if ui.TextField(c.Part("file-search"), &git.changeSearch, uiText("筛选变更文件"), uiText("文件名或路径")).
			FillWidth().MinWidth(0).Height(29).MinHeight(29).AutoFocus().Disabled(busy).Changed() {
			git.changeQuery = strings.ToLower(strings.TrimSpace(git.changeSearch.GetEditor().CommittedString()))
			git.rows = nil
			git.tree.ScrollIntoView(0)
		}
	}
}

func (status gitStatus) hasConflicts() bool {
	return slices.ContainsFunc(status.changes, gitChange.conflicted)
}

func (m *editorApp) gitCommitComposer(c ui.C, busy bool) {
	git := &m.tools.git
	selected := 0
	for _, change := range git.snapshot.changes {
		if git.commitSelected(change) {
			selected++
		}
	}
	generating := git.commitAI.request != nil
	loadingMessages := git.request != nil && git.requestAction == gitListMessages
	ui.Column(c).FillWidth().Shrink(0).Gap(4).Pad(6).Radius(8).Background(m.theme.Card).Border(1, m.workbenchEdge()).Children(func() {
		ui.Row(c.Part("compose-tools")).FillWidth().Items(ui.Center).Gap(3).Children(func() {
			title := "提交说明"
			if git.amend {
				title = "修改上次提交"
			}
			caption := uiText(title)
			if selected > 0 && !git.amend {
				caption = fmt.Sprintf(uiText("将提交 %d 个文件 · %s"), selected, m.gitRepositoryLabel(git.snapshot.root))
			}
			ui.Text(c.Part("composer-title"), caption).Bold().FontSize(12).MinWidth(0).Ellipsis().Grow(1).
				Hit(ui.ID(c.Part("commit-scope-hint")), caption).Tooltip(caption)
			m.gitCommitAIAction(c.Part("ai"), busy, selected)
			recent := ui.Button(c, uiText("复用提交说明")).Icon(historyCompareIcon).IconOnly().Ghost().Size(25, 26).
				Tooltip(uiText("选择以前的提交说明，填入输入框")).Disabled(busy || generating || !git.snapshot.hasCommit)
			if recent.Clicked() {
				git.messageMenu = !git.messageMenu
				if git.messageMenu {
					c.After(func() { m.startGit(gitListMessages, "", nil) })
				}
			}
			ui.Menu(c, recent, &git.messageMenu, func(items *ui.MenuItems) {
				if len(git.commitMessages) == 0 {
					items.Item(uiText("暂无提交说明")).Disabled(true)
				}
				for _, message := range git.commitMessages {
					first, _, _ := strings.Cut(strings.TrimSpace(message), "\n")
					if trimmed := []rune(first); len(trimmed) > 42 {
						first = string(trimmed[:41]) + "…"
					}
					if items.Item(first).Clicked() {
						c.After(func() {
							git.commit.SetText(strings.TrimSpace(message))
							git.focusCommit = true
						})
					}
				}
			})
		})
		if git.commitProblem != "" {
			ui.Scroll(c.Part("commit-error")).FillWidth().MaxHeight(46).Scrollbars().Children(func() {
				ui.Wrap(c, git.commitProblem).FillWidth().FontSize(12).Color(m.theme.Danger)
			})
		}
		if git.commitAttempt != nil && git.request != nil {
			ui.Text(c, uiText("正在检查并提交…")).FontSize(12).Muted().FillWidth().Ellipsis()
		}
		if git.commitAI.problem != "" {
			ui.Wrap(c, git.commitAI.problem).FillWidth().FontSize(12).Color(m.theme.Danger)
		}
		placeholder := uiText("输入提交说明")
		if generating {
			placeholder = uiText("正在生成提交说明…")
		} else if loadingMessages {
			placeholder = uiText("正在读取提交说明…")
		}
		height := float32(80)
		if m.gitSidebarHeight(c) < 430 {
			height = 34
		} else if m.gitSidebarCompact(c) {
			height = 48
		}
		field := ui.TextArea(c, &git.commit, uiText("提交说明"), placeholder).FillWidth().Height(height).MinHeight(height).Disabled(busy || generating)
		if git.focusCommit && !busy {
			field.DrawOver(func(d *ui.DrawContext) {
				d.Canvas.RequestFocus(git.commit.ID)
				git.focusCommit = false
			})
		}
		_, composing := git.commit.GetEditor().Composition()
		message := strings.TrimSpace(git.commit.Text())
		merging := git.snapshot.operation == "merge"
		canCommit := !busy && !generating && !composing && message != "" && !git.snapshot.hasConflicts()
		stagedReady := canCommit && git.snapshot.operation == "" && git.snapshot.hasStaged()
		ready := canCommit && (merging || git.snapshot.operation == "" && (selected > 0 || git.amend && git.snapshot.hasCommit))
		canPush := git.remote != "" && git.snapshot.branch != "" && !strings.HasPrefix(git.snapshot.branch, "HEAD ")
		label := uiText("提交")
		if merging {
			label = uiText("审阅并继续合并")
		}
		ui.Row(c).FillWidth().Gap(6).Items(ui.Center).Children(func() {
			commitClicked := ui.Button(c.Part("commit-button"), label).Icon(gitCommitIcon).Height(30).PadX(9).Disabled(!ready).Clicked()
			pushClicked := false
			if !merging {
				pushClicked = ui.Button(c.Part("push-button"), uiText("提交并推送")).Outline().Height(30).PadX(8).Disabled(!ready || !canPush).Clicked()
			}
			ui.Slot(c).Grow(1)
			more := ui.Button(c.Part("more-commit"), uiText("更多提交操作")).Icon(projectActionsIcon).IconOnly().Ghost().Size(25, 30).Shrink(0).
				Tooltip(uiText("更多提交操作")).Disabled(busy)
			if more.Clicked() {
				git.moreCommitMenu = !git.moreCommitMenu
			}
			ui.Menu(c, more, &git.moreCommitMenu, func(items *ui.MenuItems) {
				if items.Item(uiText("提交前检查") + "…").Icon(settingsIcon).Clicked() {
					c.After(m.openGitChecks)
				}
				if template := m.gitActivity.preferences.Checks.Template; template != "" && items.Item(uiText("使用提交说明模板")).Disabled(generating || composing || message != "").Clicked() {
					c.After(func() {
						git.commit.SetText(strings.ReplaceAll(template, "{branch}", git.snapshot.branch))
						git.focusCommit = true
					})
				}
				if items.Item(uiText(string(gitUndoLocal)) + "…").Disabled(busy || !git.snapshot.hasCommit).Clicked() {
					c.After(func() { m.openGitRepoAction(gitUndoLocal, git.snapshot.root, "") })
				}
				amend := items.Item(uiText("修改上次提交")).Icon(blankMenuIcon).Disabled(busy || generating || !git.snapshot.hasCommit || git.snapshot.operation != "")
				if git.amend {
					amend.Icon(passwordCopiedIcon)
				}
				if amend.Clicked() {
					c.After(func() {
						git.amend = !git.amend
						if git.amend && strings.TrimSpace(git.commit.Text()) == "" {
							m.startGit(gitListMessages, "", nil)
						}
					})
				}
				if items.Item(uiText("仅提交暂存区")).Icon(gitCommitIcon).Disabled(!stagedReady || git.tasks.selected != "").Clicked() {
					c.After(func() {
						action := gitCommit
						if git.amend {
							action = gitAmend
						}
						m.openGitCommitReview(action, message, nil, "")
					})
				}
			})
			if ready && (commitClicked || pushClicked) {
				c.After(func() {
					if merging {
						m.openGitCommitReview(gitCommit, message, nil, "")
						return
					}
					remote := ""
					if pushClicked {
						remote = git.remote
					}
					action := gitCommitSelected
					if git.amend {
						action = gitAmendSelected
					}
					m.openGitCommitReview(action, message, git.selectedCommitPaths(), remote)
				})
			}
		})
	})
}

func (m *editorApp) gitStashesView(c ui.C, busy bool) {
	git := &m.tools.git
	shelf := git.stashPage == "shelf"
	label := uiText("贮藏变更")
	if shelf {
		label = uiText("搁置变更")
	}
	ui.Row(c.Part("stash-tools")).FillWidth().Gap(4).Items(ui.Center).Children(func() {
		if ui.Button(c, label).Icon(plusIcon).Outline().Height(28).
			Disabled(busy || !git.snapshot.hasCommit || len(git.snapshot.changes) == 0 || git.snapshot.hasConflicts()).Clicked() {
			c.After(func() { git.stashConfirm = true })
		}
		ui.Slot(c).Grow(1)
		if ui.Button(c, uiText("刷新列表")).Icon(refreshIcon).IconOnly().Ghost().Size(28, 28).
			Tooltip(uiText("刷新列表")).Disabled(busy).Clicked() {
			c.After(func() { m.startGit(gitListStashes, "", nil) })
		}
	})
	type stashEntry struct{ ref, oid, message string }
	var entries []stashEntry
	for i := 0; i+2 < len(git.stashes); i += 3 {
		ref, oid, message := git.stashes[i], git.stashes[i+1], git.stashes[i+2]
		_, shelfMessage, shelved := strings.Cut(message, ": "+strings.TrimSpace(gitShelfPrefix))
		if shelved != shelf {
			continue
		}
		if shelved {
			message = strings.TrimSpace(shelfMessage)
			if message == "" {
				message = uiText("工作区改动")
			}
		}
		entries = append(entries, stashEntry{ref, oid, message})
	}
	if len(entries) == 0 {
		ui.Text(c, uiText("暂无记录")).Muted().FontSize(12).PadY(8)
		return
	}
	ui.List(c, &git.stashList, len(entries), func(row ui.ListRow) {
		entry := entries[row.Index]
		entryLabel := entry.ref
		independent := strings.HasPrefix(entry.ref, gitShelfActive) || strings.HasPrefix(entry.ref, gitShelfApplied)
		if independent {
			entryLabel = uiText("待应用") + " · " + entry.oid[:8]
			if strings.HasPrefix(entry.ref, gitShelfApplied) {
				entryLabel = uiText("已应用") + " · " + entry.oid[:8]
			}
		}
		row.Element.FillWidth().Height(52).PadX(5).Gap(5).Items(ui.Center).Children(func() {
			ui.Column(row.C).Grow(1).MinWidth(0).Gap(2).Children(func() {
				ui.Text(row.C, entry.message).Bold().FontSize(12).Ellipsis()
				ui.Text(row.C, entryLabel).Muted().FontSize(11)
			})
			preview := uiText("预览贮藏差异")
			if ui.Button(row.C.Part("branch"), uiText(string(gitFromStash))).Icon(gitNewBranchIcon).IconOnly().Ghost().Size(25, 26).Tooltip(uiText(string(gitFromStash))).Disabled(busy).Clicked() {
				row.C.After(func() { m.openGitRepoAction(gitFromStash, git.snapshot.root, entry.oid) })
			}
			if ui.Button(row.C.Part("preview"), preview).Label(preview+" · "+entry.ref).Icon(historyCompareIcon).
				IconOnly().Ghost().Size(25, 26).Tooltip(preview).Disabled(busy).Clicked() {
				row.C.After(func() { m.openGitStashReview(entry.ref, entry.oid, entry.message) })
			}
			if ui.Button(row.C, uiText("应用")).Ghost().Height(26).Disabled(busy).Clicked() {
				row.C.After(func() { m.startGit(gitStashApply, entry.ref+"\x00"+entry.oid, nil) })
			}
			if !independent && ui.Button(row.C, uiText("弹出")).Ghost().Height(26).Disabled(busy).Clicked() {
				row.C.After(func() { m.startGit(gitStashPop, entry.ref+"\x00"+entry.oid, nil) })
			}
			remove := uiText("删除贮藏…")
			if ui.Button(row.C.Part("delete"), remove).Label(remove+" · "+entry.ref).Icon(aiDeleteIcon).IconOnly().Ghost().Size(25, 26).
				Tooltip(remove).Disabled(busy || entry.oid == git.snapshot.pullBackup.oid).Clicked() {
				row.C.After(func() {
					git.stashDiscard = &gitStashDiscard{open: true, ref: entry.ref, oid: entry.oid, message: entry.message}
				})
			}
		})
	}).FillWidth().Grow(1).MinHeight(0).Scrollbars().Label(label)
}

type gitStashDiscard struct {
	open, working              bool
	ref, oid, message, problem string
}

func (m *editorApp) gitStashDiscardDialog(c ui.C) {
	git := &m.tools.git
	d := git.stashDiscard
	if d == nil {
		return
	}
	busy := d.working || git.request != nil
	title := uiText(string(gitStashDrop))
	if ui.ModalWith(c, &d.open, title, ui.ModalSpec{Width: 440, NoClose: busy}, func() {
		ui.Wrap(c, d.ref+" · "+d.message).FillWidth().Bold()
		ui.Wrap(c, uiText("删除后，这条记录会从贮藏列表移除。")).FillWidth()
		if d.problem != "" {
			ui.Wrap(c, d.problem).FillWidth().Color(m.theme.Danger)
		}
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Disabled(busy).Clicked() {
			c.After(func() { git.stashDiscard = nil })
		}
		if ui.Button(c.Part("confirm"), title).Destructive().Disabled(busy || d.problem != "").Clicked() {
			c.After(func() {
				m.startGit(gitStashDrop, d.ref+"\x00"+d.oid, nil)
				d.working = git.request != nil
			})
		}
	}) || !d.open {
		git.stashDiscard = nil
	}
}

func (m *editorApp) gitStashDialog(c ui.C) {
	git := &m.tools.git
	if !git.stashConfirm {
		return
	}
	shelf := git.stashPage == "shelf"
	label := uiText("贮藏变更")
	if shelf {
		label = uiText("搁置变更")
	}
	submitted := false
	ui.ModalWith(c, &git.stashConfirm, label, ui.ModalSpec{Width: 382}, func() {
		ui.Wrap(c, uiText("收起已写入磁盘的工作区改动，包括未加入 Git 的文件。之后可以从列表重新应用。")).FillWidth().Muted()
		submitted = ui.TextField(c, &git.stashMessage, uiText("说明"), uiText("填写说明（可选）")).FillWidth().AutoFocus().Submitted()
	}, func() {
		if ui.Button(c, uiText("取消")).Ghost().Clicked() {
			c.After(func() { git.stashConfirm = false })
		}
		ready := git.request == nil && !git.snapshot.hasConflicts()
		if button := ui.Button(c, label).Disabled(!ready); ready && (button.Clicked() || submitted) {
			c.After(func() {
				git.stashConfirm = false
				message := strings.TrimSpace(git.stashMessage.Text())
				if shelf {
					m.startGit(gitShelfSave, message, nil)
					return
				}
				m.startGit(gitStashSave, message, nil)
			})
		}
	})
}
