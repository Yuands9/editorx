package editor

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

type gitPushReview struct {
	expanded       string
	options        gitPushOptions
	confirmedForce bool
	summary        bool
	target         ui.Field
	plan           *gitPushPlan
	read           *ui.EffectState[gitPushPlan, int]
	page           *ui.EffectState[gitPushPlan, int]
	problem        string
	notice         gitOperationNotice
	list           ui.ListState
	tagList        ui.ListState
	addressList    ui.ListState
	addresses      []gitFetchSource
	checks         []gitPushCheck
	diff           gitReviewState
}

func (m *editorApp) openGitStatusPush(status gitStatus, remote string) {
	if status.root == "" || status.branch == "" || strings.HasPrefix(status.branch, "HEAD ") {
		return
	}
	branch := status.branchRef()
	repo := gitWorkspaceRepository{root: status.root, head: status.branch, tracking: status.tracking,
		operation: status.operation, remotes: status.remotes, sources: status.sources}
	m.openGitBranchAction(repo, branch, gitPushBranch)
	if dialog := m.workspaceToolbar.git.confirm; dialog != nil && dialog.push != nil && remote != "" && dialog.remote != remote {
		dialog.remote = remote
		dialog.resetPushTarget()
	}
}

func (dialog *gitBranchActionDialog) resetPushTarget() {
	dialog.push.options.force = false
	dialog.push.options.addressKey = ""
	dialog.push.addresses = nil
	dialog.push.target.SetText(gitPushTarget(dialog.branch, dialog.remote))
	dialog.previewPush()
	if dialog.remote != "" && dialog.push.target.Text() == "" {
		dialog.push.problem = uiText("无法确认上游映射，请手动填写目标分支。")
	}
}

func (dialog *gitBranchActionDialog) previewPush() {
	review := dialog.push
	previous := review.plan
	review.plan, review.read, review.page, review.problem = nil, nil, nil, ""
	review.notice = gitOperationNotice{}
	review.summary = false
	review.expanded = ""
	review.confirmedForce = false
	review.list = ui.ListState{}
	review.tagList = ui.ListState{}
	review.addressList, review.checks = ui.ListState{}, nil
	review.diff = gitReviewState{root: dialog.repo.root, auditOnly: true}
	if retry := review.options.retry; retry != nil && review.options.addressKey == "" {
		review.checks = retry.checks
		return
	}
	root, ref, remote, target := dialog.repo.root, dialog.branch.ref, dialog.remote, review.target.Text()
	if remote != "" && strings.TrimSpace(target) != "" {
		options := review.options
		mapping := dialog.branch.mapping
		review.read = ui.NewEffect[gitPushPlan, int](func(ctx context.Context) (gitPushPlan, error) {
			plan, err := prepareGitPush(ctx, root, ref, remote, target, options)
			if err == nil && mapping.remote == remote && mapping.ref == plan.target && mapping != plan.upstream {
				return plan, errors.New(uiText("上游映射已变化，请刷新仓库后重新审阅。"))
			}
			if err == nil && previous != nil && previous.remote == remote && previous.target == plan.target && previous.upstream == plan.upstream && previous.options.addressKey == options.addressKey {
				plan.setUpstream = previous.setUpstream
			}
			return plan, err
		})
	}
}

func (m *editorApp) showGitPushReview(c ui.C, dialog *gitBranchActionDialog) {
	review := dialog.push
	git := &m.tools.git
	busy := dialog.working || git.request != nil
	if review.read != nil {
		ui.Effect(c.Part("preview"), review.read, 0)
		if plan, err, done := review.read.Take(); done {
			review.read = nil
			review.addresses = plan.addresses
			if err != nil {
				review.problem = uiText(err.Error())
				notice := gitOperationNotice{action: "预览推送", root: plan.root, problem: review.problem,
					push: plan.destination(), next: gitNoticePreviewPush}
				if errors.Is(err, errGitPushBehind) {
					notice.next = gitNoticeComparePush
				}
				review.notice = notice
				m.addGitNotice(notice)
			} else {
				review.plan = &plan
				if len(plan.commits) > 0 {
					review.diff.selectCommit(plan.commits[0])
				}
			}
		}
	}
	m.updateGitPushPage(c, review)
	m.updateGitReview(c.Part("commit-diff"), &review.diff, m.invalidator.Invalidate)
	m.gitPushDialog(c, dialog, busy)
}

func (m *editorApp) updateGitPushPage(c ui.C, review *gitPushReview) {
	if review.page != nil {
		ui.Effect(c.Part("more-commits"), review.page, 0)
		if page, err, done := review.page.Take(); done {
			review.page = nil
			if err != nil {
				review.problem = err.Error()
				m.notifyGitResult("读取待推送提交", review.problem)
			} else {
				review.plan.commits = append(review.plan.commits, page.commits...)
				review.plan.more = page.more
				review.problem = ""
			}
		}
	}
}
func (m *editorApp) gitPushDialog(c ui.C, dialog *gitBranchActionDialog, busy bool) {
	review := dialog.push
	git := &m.tools.git
	canCompare := func() bool {
		notice := review.notice
		return notice.next == gitNoticeComparePush && notice.push.remote == dialog.remote &&
			notice.push.target == "refs/heads/"+strings.TrimSpace(review.target.Text())
	}
	closeReview := func() {
		m.workspaceToolbar.git.confirm = nil
		if !canCompare() {
			return
		}
		// Offer the comparison after dismissal, without covering the dialog or duplicating its history entry.
		for i := len(m.gitOperations.items) - 1; i >= 0; i-- {
			notice := &m.gitOperations.items[i]
			if notice.next == gitNoticeComparePush && notice.root == dialog.repo.root && notice.push == review.notice.push {
				notice.toast = m.gitToasts.ShowAction(notice.title, notice.problem, ui.ToastError, notice.next.label())
				return
			}
		}
	}
	spec := ui.ModalSpec{Width: min(1120, c.Bounds().Width-24), Height: min(780, c.Bounds().Height-24), NoClose: busy}
	if ui.ModalWith(c, &dialog.open, uiText("审阅推送")+" · "+m.gitRepositoryLabel(dialog.repo.root), spec, func() {
		ui.Column(c).Fill().MinHeight(0).Gap(8).Children(func() {
			scope := uiText("本地分支") + " · " + dialog.branch.name
			if target := strings.TrimSpace(review.target.Text()); dialog.remote != "" && target != "" {
				scope = dialog.branch.name + "  →  " + dialog.remote + " / " + target
			}
			ui.Text(c, scope).Bold().FillWidth().Ellipsis()
			if review.options.until != "" {
				ui.Row(c.Part("range")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
					hash := review.options.until
					label := uiText("推送至此提交") + " · " + hash[:min(8, len(hash))]
					if plan := review.plan; plan != nil && len(plan.commits) != 0 && plan.commits[0].hash == hash {
						label += " · " + plan.commits[0].subject
					} else if retry := review.options.retry; retry != nil && retry.subject != "" {
						label += " · " + retry.subject
					}
					ui.Text(c, label).Muted().Grow(1).MinWidth(0).Ellipsis().Hit(ui.ID(c.Part("cutoff")), label).Tooltip(hash)
					m.gitLogCopyHash(c.Part("copy-cutoff"), &gitCommitRecord{hash: hash})
					if review.options.retry == nil && ui.Button(c.Part("latest"), uiText("改为推送最新提交")).Height(26).Outline().Disabled(busy).Clicked() {
						c.After(func() {
							review.options.until, review.options.retry, review.options.force = "", nil, false
							git.issue = ""
							dialog.previewPush()
						})
					}
				})
			}
			if review.options.retry != nil {
				ui.Row(c.Part("retry-scope")).FillWidth().Items(ui.Center).Gap(8).Children(func() {
					retry := review.options.retry
					base := uiText("新分支")
					if retry.base != "" {
						base = retry.base[:min(8, len(retry.base))]
					}
					head := review.options.until
					scope := uiText("原审阅范围") + " · " + base + " → " + head[:min(8, len(head))]
					ui.Wrap(c, scope).Grow(1).MinWidth(0).Muted().FontSize(12)
					if ui.Button(c.Part("review-new"), uiText("重新选择范围…")).Ghost().Height(26).Disabled(busy).Clicked() {
						c.After(func() {
							review.options.retry, review.options.until, review.options.addressKey = nil, "", ""
							review.options.force, review.options.followTags = false, false
							git.issue = ""
							dialog.previewPush()
						})
					}
				})
			}
			ui.Row(c.Part("destination")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
				if ui.Select(c.Part("remote"), &dialog.remote, dialog.repo.remotes, func(remote string) string { return remote }).
					Label(uiText("推送远程")).Width(136).Height(32).Disabled(busy || review.options.retry != nil).Changed() {
					git.issue = ""
					dialog.resetPushTarget()
				}
				target := ui.TextField(c.Part("target"), &review.target, uiText("目标分支"), uiText("目标分支")).
					Grow(1).MinWidth(0).Height(32).Disabled(busy || review.options.retry != nil)
				if target.Changed() {
					review.expanded = ""
					review.options.force, review.confirmedForce = false, false
					review.plan, review.read, review.page = nil, nil, nil
					review.notice, review.checks = gitOperationNotice{}, nil
					review.problem, git.issue = "", ""
				}
				if ui.Button(c.Part("refresh"), uiText("预览推送")).Icon(refreshIcon).Outline().Height(32).
					Disabled(busy || len(review.checks) > 0 || dialog.remote == "" || strings.TrimSpace(review.target.Text()) == "").Clicked() || !busy && target.Submitted() {
					git.issue = ""
					dialog.previewPush()
				}
			})
			m.gitPushAddresses(c.Part("endpoints"), dialog, busy)
			if review.expanded == "addresses" && len(review.checks) == 0 {
				ui.List(c.Part("addresses"), &review.addressList, len(review.addresses), func(row ui.ListRow) {
					label := review.addresses[row.Index].label
					address, _ := strings.CutPrefix(label, fmt.Sprintf("%d · ", row.Index+1))
					row.Element.Height(31).Children(func() {
						ui.Row(row.C).FillWidth().Items(ui.Center).Gap(8).Children(func() {
							ui.Text(row.C, label).Grow(1).MinWidth(0).Ellipsis().Hit(ui.ID(row.C.Part("hint")), label).Tooltip(label)
							if ui.Button(row.C.Part("copy"), uiText("复制地址")).Ghost().Height(27).Clicked() {
								row.C.After(func() { _ = app.SetClipboardText(address) })
							}
						})
					})
				}).FillWidth().Grow(1).MinHeight(0).Scrollbars()
				return
			}
			if dialog.pushPreviewCurrent() && review.options.force {
				ui.Checkbox(c.Part("confirm-force"), &review.confirmedForce, fmt.Sprintf(uiText("我确认替换远端独有的 %d 条提交"), review.plan.replaced)).Disabled(busy)
			}
			if git.issue != "" {
				ui.Wrap(c.Part("error"), git.issue).FillWidth().Color(m.theme.Danger)
				if len(review.checks) == 0 && ui.Button(c.Part("check-remotes"), uiText("检查远程配置")).Ghost().Disabled(busy).Clicked() {
					c.After(func() { closeReview(); m.openGitRemotes(dialog.repo.root) })
				}
			}
			if review.problem != "" {
				ui.Wrap(c.Part("problem"), review.problem).FillWidth().Color(m.theme.Danger)
				if canCompare() {
					m.gitRejectedPushActions(c.Part("recover"), dialog, review.notice, busy)
				} else if review.options.until != "" && review.options.retry == nil {
					if ui.Button(c.Part("reselect"), uiText("重新选择截止提交")).Outline().Disabled(busy).Clicked() {
						c.After(func() { m.openGitPushPicker(dialog) })
					}
				} else if ui.Button(c.Part("remotes"), uiText("检查远程配置")).Ghost().Disabled(busy).Clicked() {
					c.After(func() { closeReview(); m.openGitRemotes(dialog.repo.root) })
				}
			}
			switch {
			case review.read != nil:
				ui.Text(c, uiText("正在读取远程分支和待推送提交…")).Muted()
			case !dialog.pushPreviewCurrent():
				if review.problem == "" && git.issue == "" {
					ui.Text(c, uiText("请选择远程和目标分支，然后预览推送。")).Muted()
				}
			default:
				plan := review.plan
				destinations := make([]string, len(plan.endpoints))
				for i, endpoint := range plan.endpoints {
					destinations[i] = gitEndpointLabel(plan.remote, endpoint).label
				}
				if len(destinations) != 0 {
					ui.Row(c.Part("reviewed-endpoints")).FillWidth().Items(ui.Center).Gap(8).Children(func() {
						label := fmt.Sprintf(uiText("接收地址 · %d 个"), len(destinations))
						if len(destinations) == 1 {
							label = uiText("接收地址") + " · " + destinations[0]
						}
						ui.Text(c, label).Grow(1).MinWidth(0).Ellipsis().Hit(ui.ID(c.Part("reviewed-endpoints-hint")), label).
							Tooltip(strings.Join(destinations, "\n"))
						if ui.Button(c.Part("copy-endpoints"), uiText("复制地址")).Ghost().Height(27).Clicked() {
							c.After(func() { _ = app.SetClipboardText(strings.Join(destinations, "\n")) })
						}
					})
				}
				upstream := strings.TrimPrefix(plan.upstream.local, "refs/remotes/")
				if plan.upstream.branch() != "" {
					upstream = plan.upstream.remote + "/" + plan.upstream.branch()
				}
				dest := plan.remote + "/" + strings.TrimPrefix(plan.target, "refs/heads/")
				ui.Flow(c.Part("tracking")).FillWidth().Gap(10).Children(func() {
					if upstream != "" {
						ui.Text(c, uiText("当前上游")+" · "+upstream).Muted().Ellipsis()
					}
					if upstream != dest && plan.head != plan.remoteHead && plan.options.addressKey == "" {
						ui.Checkbox(c.Part("set-upstream"), &plan.setUpstream, uiText("推送后将目标设为上游")).Disabled(busy)
					}
					if plan.options.followTags {
						label := fmt.Sprintf(uiText("待推送附注标签 %d 个"), len(plan.tags))
						if review.expanded == "tags" {
							label = uiText("收起标签")
						}
						if ui.Button(c.Part("tag-details"), label).Outline().Height(26).Disabled(len(plan.tags) == 0).Clicked() {
							if review.expanded == "tags" {
								review.expanded = ""
							} else {
								review.expanded = "tags"
							}
						}
					}
				})
				if review.expanded == "tags" {
					ui.List(c.Part("pending-tags"), &review.tagList, len(plan.tags), func(row ui.ListRow) {
						tag := plan.tags[row.Index]
						label := tag.name + " · " + tag.object[:8]
						row.Element.Height(23).Children(func() {
							ui.Text(row.C, label).FillWidth().Ellipsis().Hit(ui.ID(row.C.Part("hint")), label).Tooltip(label)
						})
					}).FillWidth().Grow(1).MinHeight(0).Scrollbars()
					return
				}
				m.gitPushReviewBody(c.Part("changes"), review, busy)
			}
		})
	}, func() {
		if plan := review.plan; dialog.pushPreviewCurrent() && plan != nil && len(plan.endpoints) > 0 {
			target := m.gitRepositoryLabel(plan.root) + " · " + plan.remote + "/" + strings.TrimPrefix(plan.target, "refs/heads/")
			cutoff := plan.head[:min(8, len(plan.head))]
			text := target + " · " + cutoff
			hint := target + "\n" + uiText("截止提交") + " · " + plan.head
			ui.Text(c.Part("confirm-scope"), text).Grow(1).MinWidth(0).Ellipsis().Muted().FontSize(12).
				Hit(ui.ID(c.Part("confirm-scope-hint")), text).Tooltip(hint)
		}
		if ui.Checkbox(c.Part("tags"), &review.options.followTags, uiText("附带可达的附注标签")).Disabled(busy || review.options.retry != nil).Changed() {
			git.issue = ""
			dialog.previewPush()
		}
		if ui.Button(c.Part("cancel"), uiText("取消")).Ghost().Disabled(busy).Clicked() {
			c.After(closeReview)
		}
		canPush := dialog.pushPreviewCurrent() && (len(review.plan.commits) > 0 || len(review.plan.tags) > 0) && git.issue == ""
		label := uiText("确认推送")
		if dialog.pushPreviewCurrent() && review.plan.report != nil && (review.plan.report.commits >= 0 || len(review.plan.tags) > 0) {
			label = gitPushCount(review.plan.report.commits, len(review.plan.tags))
		}
		if review.options.force {
			label = uiText("确认安全强推")
			canPush = dialog.pushPreviewCurrent() && review.confirmedForce && git.issue == "" && !gitBranchProtected(m.gitActivity.preferences.Protected, strings.TrimSpace(review.target.Text()))
		}
		if ui.Button(c.Part("confirm-push"), label).Icon(exportIcon).Disabled(busy || !canPush).Clicked() {
			plan := *review.plan
			c.After(func() {
				dialog.working, git.requestAction = true, gitPushBranch
				git.request = ui.NewEffect[gitResult, int](func(ctx context.Context) (gitResult, error) {
					return runReviewedGitPush(m.gitCommandContext(ctx), plan), nil
				})
			})
		}
	}) {
		c.After(closeReview)
	}
}

func (dialog *gitBranchActionDialog) pushPreviewCurrent() bool {
	review := dialog.push
	return review.plan != nil && review.plan.remote == dialog.remote && review.plan.options.addressKey == review.options.addressKey &&
		review.plan.target == "refs/heads/"+strings.TrimSpace(review.target.Text())
}

func (m *editorApp) gitPushReviewBody(c ui.C, review *gitPushReview, busy bool) {
	plan := review.plan
	if len(plan.commits) == 0 && !plan.options.force {
		if len(plan.tags) > 0 {
			ui.Text(c, uiText("分支已同步，本次只推送标签。")).Muted()
		} else {
			ui.Text(c, uiText("目标分支已包含本地提交")).Muted()
		}
		return
	}
	if plan.remoteHead == "" {
		ui.Text(c, uiText("远程目标分支尚不存在，将创建分支。")).Muted().FontSize(12)
	}
	ui.Row(c).FillWidth().Grow(1).MinHeight(0).Gap(12).Children(func() {
		ui.Column(c.Part("commits")).Width(285).Shrink(0).FillHeight().MinHeight(0).Gap(5).
			Pad(8).Radius(9).Background(m.theme.Card).Children(func() {
			ui.Text(c, uiText("待推送提交")).Bold()
			if plan.report != nil {
				ui.Text(c, plan.report.summary()).Muted().FillWidth().Ellipsis()
				if ui.Button(c.Part("aggregate"), uiText("汇总文件")).Secondary().Height(28).Disabled(busy).Clicked() {
					c.After(func() { review.summary = true; review.diff.loadGitRange(plan.remoteHead, plan.head) })
				}
			}
			ui.List(c.Part("list"), &review.list, len(plan.commits), func(row ui.ListRow) {
				commit := plan.commits[row.Index]
				row.Element.Height(44).Children(func() {
					short := commit.hash[:min(8, len(commit.hash))]
					button := ui.Button(row.C, short+"  "+commit.subject).Ghost().FillWidth().Height(39).Ellipsis().
						Tooltip(fmt.Sprintf("%s · %s · %s", short, commit.author, commit.subject))
					if !review.summary && review.diff.revision == commit.hash {
						button.Secondary()
					}
					if button.Clicked() {
						c.After(func() { review.summary = false; review.diff.selectCommit(commit) })
					}
				})
			}).FillWidth().Grow(1).MinHeight(0).Scrollbars().Label(uiText("待推送提交"))
			if plan.more && ui.Button(c.Part("more"), uiText("加载更多")).Ghost().Disabled(busy || review.page != nil).Clicked() {
				copy := *plan
				review.page = ui.NewEffect[gitPushPlan, int](func(ctx context.Context) (gitPushPlan, error) {
					ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
					defer cancel()
					git, err := exec.LookPath(toolName("git.exe"))
					if err == nil {
						copy.commits, copy.more, err = readGitPushCommits(ctx, git, copy.root, copy, len(copy.commits))
					}
					return copy, err
				})
			}
		})
		ui.Column(c.Part("files")).Grow(1).MinWidth(0).FillHeight().MinHeight(0).Gap(5).Children(func() {
			ui.Text(c, uiText("提交文件")).Bold()
			m.gitAuditFiles(c, &review.diff, 95)
		})
	})
}

func (m *editorApp) gitAuditFiles(c ui.C, review *gitReviewState, listHeight float32) {
	if review.problem != "" {
		ui.Wrap(c, review.problem).FillWidth().Color(m.theme.Danger)
	}
	if review.files != nil || review.read != nil {
		ui.Text(c, uiText("正在读取 Git…")).Muted()
	}
	if len(review.changes) == 0 {
		if review.files == nil && review.problem == "" {
			ui.Text(c, uiText("此提交没有文件差异")).Muted()
		}
		return
	}
	ui.List(c.Part("file-list"), &review.fileList, len(review.changes), func(row ui.ListRow) {
		change := review.changes[row.Index]
		row.Element.Height(28).Children(func() {
			button := ui.Button(row.C, change.status+"  "+change.path).Ghost().FillWidth().Height(26).Tooltip(change.path)
			if review.change.path == change.path {
				button.Secondary()
			}
			if button.Clicked() {
				c.After(func() {
					review.change = change
					review.reload()
				})
			}
		})
	}).FillWidth().Height(min(listHeight, float32(len(review.changes))*28)).Scrollbars().Label(uiText("提交文件"))
	if review.data != nil {
		m.gitDiffBody(c.Part("diff"), review, false)
	}
}
