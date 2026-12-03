package editor

import (
	"fmt"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	"github.com/vivaui/viva/ui/codeeditor"
)

func (a *aiAssistant) selectAIReviewFile(index int) {
	a.reviewIndex, a.reviewBlock = index, 0
	change := &a.reviewTurn.changes[index]
	change.prepareReview()
	a.diff = codeeditor.Diff{Snapshot: components.CodeDiffSnapshot{
		Result: change.diff, Value: change.value, ReadOnly: true, FontSize: 14,
		VerticalScrollbarID: gfx.Item(1), HorizontalScrollbarID: gfx.Item(2),
	}}
	a.revealAIReviewBlock()
}

func (a *aiAssistant) revealAIReviewBlock() {
	change := &a.reviewTurn.changes[a.reviewIndex]
	if len(change.blocks) != 0 {
		rows := change.blocks[a.reviewBlock].rows
		a.diff.Snapshot.ActiveRows = rows
		a.diff.Code.RevealRow(max(0, rows.Start-2))
	}
}

func (m *editorApp) aiReviewDialog(c ui.C) {
	a := &m.ai
	if !a.reviewOpen {
		return
	}
	turn := a.reviewTurn
	change := &turn.changes[a.reviewIndex]
	files, accepted, pending, decided := len(turn.changes), 0, 0, false
	for i := range turn.changes {
		item := &turn.changes[i]
		item.prepareReview()
		for _, decision := range item.decisions {
			switch decision {
			case aiReviewAccepted:
				accepted++
				decided = true
			case aiReviewRejected:
				decided = true
			default:
				pending++
			}
		}
	}
	whole := files == 1 && !decided
	label := "应用已接受的修改"
	switch {
	case whole && change.target.file.ID == 0:
		label = "写入新标签"
	case whole:
		label = "应用修改"
	case pending == 0 && accepted == 0:
		label = "完成审阅"
	}
	dismissed := ui.ModalWith(c, &a.reviewOpen, uiText("AI 修改预览"), ui.ModalSpec{
		Width: min(1240, c.Bounds().Width-40), Height: min(720, c.Bounds().Height-42),
	}, func() {
		ui.Row(c.Part("review")).FillWidth().Grow(1).MinHeight(0).Gap(10).Children(func() {
			if files > 1 {
				ui.List(c.Part("files"), &a.reviewFiles, files, func(row ui.ListRow) {
					item := &turn.changes[row.Index]
					status := uiText("已审阅")
					for _, decision := range item.decisions {
						if decision == aiReviewPending {
							status = uiText("待审阅")
							break
						}
					}
					if item.error != "" {
						status = uiText("无法应用")
					}
					button := ui.Button(row.C, item.target.file.Name+" · "+status).Ghost().FillWidth().Height(30).
						FontSize(12).Ellipsis().Tooltip(item.target.path)
					if row.Index == a.reviewIndex {
						button.Secondary()
					}
					if button.Clicked() {
						row.C.After(func() { a.selectAIReviewFile(row.Index) })
					}
				}).Width(min(225, c.Bounds().Width/4)).FillHeight().Scrollbars().Label(uiText("修改文件"))
			}
			ui.Column(c.Part("proposal")).FillHeight().Grow(1).MinWidth(0).MinHeight(0).Gap(5).Children(func() {
				ui.Row(c.Part("file")).FillWidth().Items(ui.Center).Gap(8).Children(func() {
					ui.Text(c, change.target.file.Name+" · "+uiText(change.target.file.Scope)).Grow(1).MinWidth(0).Ellipsis().Bold()
					ui.Text(c, fmt.Sprintf("−%d  +%d", change.diff.Stats.Removed, change.diff.Stats.Added)).Muted()
				})
				if change.error != "" {
					ui.Wrap(c.Part("invalid"), change.error).FillWidth().Color(m.theme.Danger)
				}
				m.aiReviewBlocks(c.Part("blocks"), change)
				codeeditor.DiffView(c.Part("diff"), "原文和建议差异", &a.diff).FillWidth().Grow(1).MinHeight(0)
			})
		})
		if a.reviewProblem != "" {
			ui.Wrap(c.Part("problem"), a.reviewProblem).FillWidth().Color(m.theme.Danger)
		}
	}, func() {
		ui.Text(c.Part("progress"), fmt.Sprintf(uiText("已接受 %d 块 · 待审阅 %d 块"), accepted, pending)).Muted().FontSize(12).Grow(1)
		if ui.Button(c.Part("later"), uiText("稍后审阅")).Outline().Clicked() {
			a.closeReview()
		}
		if files == 1 && ui.Button(c.Part("discard"), uiText("丢弃建议")).Outline().Clicked() {
			c.After(func() {
				turn.changes = nil
				turn.notice = uiText("建议已审阅")
				a.closeReview()
			})
		}
		if ui.Button(c.Part("apply"), uiText(label)).Disabled(whole && change.error != "" || !whole && pending != 0).Clicked() {
			c.After(func() {
				if err := m.applyAIReview(turn, whole); err != nil {
					a.reviewProblem = err.Error()
					return
				}
				turn.changes = nil
				turn.notice = uiText("建议已审阅")
				a.closeReview()
			})
		}
	})
	if dismissed {
		a.closeReview()
	}
}

func (m *editorApp) aiReviewBlocks(c ui.C, change *aiChange) {
	a := &m.ai
	count := len(change.decisions)
	if count == 0 {
		return
	}
	ui.Row(c.Part("actions")).FillWidth().Gap(4).Items(ui.Center).Children(func() {
		for _, step := range []struct {
			label string
			icon  gfx.Icon
			delta int
		}{{"上一块", historyUpIcon, -1}, {"下一块", historyDownIcon, 1}} {
			if ui.Button(c.Key(step.label), uiText(step.label)).Icon(step.icon).IconOnly().Ghost().Size(27, 27).
				Tooltip(uiText(step.label)).Disabled(count <= 1).Clicked() {
				c.After(func() {
					a.reviewBlock = (a.reviewBlock + count + step.delta) % count
					a.revealAIReviewBlock()
				})
			}
		}
		label := "待审阅"
		switch change.decisions[a.reviewBlock] {
		case aiReviewAccepted:
			label = "已接受"
		case aiReviewRejected:
			label = "已拒绝"
		}
		ui.Text(c.Part("current"), fmt.Sprintf("%d/%d · %s", a.reviewBlock+1, count, uiText(label))).Muted().FontSize(12).Grow(1)
		for _, action := range []struct {
			block, file string
			decision    aiReviewDecision
		}{{"接受此块", "接受整份", aiReviewAccepted}, {"拒绝此块", "拒绝整份", aiReviewRejected}} {
			disabled := action.decision == aiReviewAccepted && change.error != ""
			if ui.Button(c.Key(action.block), uiText(action.block)).Ghost().Height(27).Disabled(disabled).Clicked() {
				c.After(func() {
					change.decisions[a.reviewBlock] = action.decision
					a.reviewProblem = ""
				})
			}
			if ui.Button(c.Key(action.file), uiText(action.file)).Ghost().Height(27).Disabled(disabled).Clicked() {
				c.After(func() {
					for i := range change.decisions {
						change.decisions[i] = action.decision
					}
					a.reviewProblem = ""
				})
			}
		}
	})
}

func (a *aiAssistant) closeReview() {
	a.reviewOpen = false
	a.reviewTurn = nil
	a.reviewProblem = ""
	a.diff = codeeditor.Diff{}
}
