package editor

import (
	"fmt"
	"slices"
	"strings"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

const (
	aiTranscriptRatio      = 1 // Let the composer take its minimum height before the divider is moved.
	aiComposerPad          = 7
	aiComposerGap          = 4
	aiComposerBorder       = 1
	aiComposerActionHeight = 31
	aiPromptPadY           = 5
)

var aiSendIcon = gfx.Icon{ViewBox: 24, Stroke: 1.8, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(12, 19), gfx.LineTo(12, 5), gfx.MoveTo(6, 11), gfx.LineTo(12, 5), gfx.LineTo(18, 11),
}}
var aiHistoryIcon = gfx.Icon{ViewBox: 24, Stroke: 1.6, Cap: gfx.CapRound, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(5, 7), gfx.CubicTo(9, 1, 20, 3, 20, 12), gfx.CubicTo(20, 22, 6, 22, 4, 15),
	gfx.MoveTo(4, 4), gfx.LineTo(4, 8), gfx.LineTo(8, 8),
	gfx.MoveTo(12, 7), gfx.LineTo(12, 12), gfx.LineTo(15, 14),
}}
var aiStopIcon = gfx.Icon{ViewBox: 24, Stroke: 1.7, Join: gfx.JoinRound, Commands: []gfx.PathCommand{
	gfx.MoveTo(7, 7), gfx.LineTo(17, 7), gfx.LineTo(17, 17), gfx.LineTo(7, 17), gfx.LineTo(7, 7),
}}

func (m *editorApp) aiPanel(c ui.C, blocked bool) {
	a := &m.ai
	panel := m.workspacePanel(c).Grow(1).MarginRight(workspaceInset)
	maximized := m.maximizedPanel == panelAI
	headingHeight := float32(38)
	if maximized {
		panel.Items(ui.Center)
		headingHeight = 46
	}
	panel.Children(func() {
		ui.Row(c).FillWidth().Height(headingHeight).PadLeft(13).PadRight(6).Items(ui.Center).Gap(3).Children(func() {
			title := uiText("新对话")
			if a.name != "" || len(a.turns) > 0 {
				title = a.title()
			}
			ui.Icon(c, aiAskIcon).Size(15, 15).Color(m.theme.MutedForeground).Shrink(0)
			ui.Text(c, title).Bold().FontSize(13).Grow(1).MinWidth(0).MarginLeft(3).Ellipsis()
			if ui.Button(c, uiText("模型设置")).Icon(settingsIcon).IconOnly().Ghost().Size(28, 28).Tooltip(uiText("模型设置")).Disabled(blocked || a.responding()).Clicked() {
				c.After(m.openAISettings)
			}
			if ui.Button(c, uiText("新对话")).Icon(plusIcon).IconOnly().Ghost().Size(28, 28).Tooltip(uiText("新对话")).Disabled(blocked).Clicked() {
				c.After(a.newConversation)
			}
			m.aiConversationPicker(c.Part("conversations"), blocked)
			m.panelMaximizeButton(c.Part("maximize"), panelAI, blocked)
			if ui.Button(c, uiText("收起 AI 助手")).Icon(closeIcon).IconOnly().Ghost().Size(28, 28).Disabled(blocked).Clicked() {
				c.After(m.toggleAIPanel)
			}
		})
		ui.Row(c).FillWidth().Height(1).Shrink(0).Background(m.theme.Border)
		fontSize := float32(a.profiles.chatFontSize())
		// Viva lays out each text area row at the font size plus seven pixels.
		promptHeight := 3*(fontSize+7) + 2*aiPromptPadY
		composerMin := promptHeight + 2*(aiComposerPad+aiComposerBorder) + aiComposerGap + aiComposerActionHeight
		if len(a.references) > 0 {
			composerMin += 35
		}
		project := m.aiCurrentProject()
		if slices.ContainsFunc(a.attachments, func(item aiAttachment) bool { return m.aiAttachmentInScope(item, project) }) {
			composerMin += 35
		}
		if a.message != "" {
			composerMin += 23
		}
		if len(a.clipboardImage) > 0 {
			composerMin += 30
		}
		conversation := ui.Column(c.Part("conversation-split")).FillWidth().Grow(1).Basis(0).MinHeight(0).PadX(8).PadBottom(8)
		if maximized {
			conversation.MaxWidth(980).PadX(16).PadBottom(14)
		}
		conversation.Children(func() {
			ui.Column(c).FillWidth().Height(m.aiPromptSplit.Pos).Shrink(0).Clip().Children(func() {
				ui.Column(c.Part("transcript-body")).FillWidth().Grow(1).Basis(0).MinHeight(0).Children(func() {
					m.aiTranscript(c.Part("transcript"), blocked)
				})
				m.aiPromptCommandList(c.Part("commands"), blocked || a.responding())
			})
			ui.Splitter(c, &m.aiPromptSplit).Mins(90, composerMin).SplitterThickness(8).
				Label(uiText("调整 AI 输入框高度")).DrawOver(func(d *ui.DrawContext) {
				paintSplitterGap(d, m.theme.Background)
				if m.aiPromptSplit.Dragging() || d.Canvas.Hovered() == m.aiPromptSplit.ID || d.Canvas.FocusVisible() == m.aiPromptSplit.ID {
					d.Canvas.Rounded(gfx.Rect{X: d.Rect.X + d.Rect.Width/2 - 13, Y: d.Rect.Y + d.Rect.Height/2 - 1, Width: 26, Height: 2}, 1, d.Fade(m.theme.MutedForeground))
				}
			})
			m.aiComposer(c.Part("composer"), blocked, fontSize, promptHeight)
		})
	})
}

func (m *editorApp) drawAIResizeGrip(d *ui.DrawContext, split *ui.SplitterState, vertical bool) {
	color := m.theme.MutedForeground
	if split.Dragging() || d.Canvas.Hovered() == split.ID || d.Canvas.FocusVisible() == split.ID {
		color = m.theme.Ring
	}
	x, y := d.Rect.X+d.Rect.Width/2-1.5, d.Rect.Y+d.Rect.Height/2-1.5
	for _, offset := range []float32{-6, 0, 6} {
		dot := gfx.Rect{X: x, Y: y, Width: 3, Height: 3}
		if vertical {
			dot.Y += offset
		} else {
			dot.X += offset
		}
		d.Canvas.Rounded(dot, 1.5, d.Fade(color))
	}
}

func (m *editorApp) aiTranscript(c ui.C, blocked bool) {
	a := &m.ai
	if len(a.turns) == 0 {
		if m.ide == nil {
			m.aiWelcome(c)
		}
		return
	}
	scroll := ui.Scroll(c).Grow(1).MinHeight(0).FillWidth().Scrollbars()
	if a.scrollEnd || a.scrollStream && scroll.ScrollState().AtEnd() {
		scroll.ScrollState().ScrollToEnd()
	}
	a.scrollEnd, a.scrollStream = false, false
	scroll.Children(func() {
		ui.Column(c).FillWidth().PadX(3).PadTop(14).PadBottom(7).Gap(20).Children(func() {
			for i, turn := range a.turns {
				ui.Column(c.KeyInt(i)).FillWidth().Gap(10).Children(func() {
					m.aiTurnView(c, turn, blocked)
				})
			}
		})
	})
}

func (m *editorApp) aiTurnView(c ui.C, turn *aiTurn, blocked bool) {
	fontSize := float32(m.ai.profiles.chatFontSize())
	tint := m.projectFileTint(0xeaf0f8, 0x262c38)
	prompt := ui.Row(c).FillWidth()
	if m.ide == nil {
		prompt.PadLeft(24).Justify(ui.End)
	} else {
		prompt.PadRight(3)
	}
	prompt.Children(func() {
		ui.Row(c).MinWidth(0).Shrink(1).Items(ui.Start).PadLeft(11).PadRight(5).PadY(8).Gap(3).
			Radius(8).Background(tint).Children(func() {
			m.aiMessageText(c, &turn.questionBody, "问题正文", turn.prompt, fontSize, false, blocked)
			m.aiCopyButton(c, "复制问题", turn.prompt, blocked)
		})
	})
	ui.Row(c).FillWidth().PadRight(12).PadLeft(3).Children(func() {
		reply := ui.Column(c).MinWidth(0).Shrink(1).Gap(7)
		if m.ide != nil {
			reply.FillWidth()
		}
		reply.Children(func() {
			ui.Row(c).FillWidth().Items(ui.Center).Gap(6).Children(func() {
				m.aiProviderMark(c, turn.provider, 15)
				ui.Text(c, turn.model).Muted().FontSize(12).Grow(1).MinWidth(0).Ellipsis()
				if turn.reply != "" {
					m.aiCopyButton(c, "复制回复", turn.reply, blocked)
				}
			})
			m.aiActivityCard(c.Part("activity"), turn, blocked)
			if turn.notice != "" {
				color := m.theme.MutedForeground
				if turn.failed {
					color = m.theme.Danger
				}
				ui.Wrap(c, turn.notice).FillWidth().Color(color).FontSize(fontSize)
			}
			answer := turn.reply
			if turn.request != nil {
				answer = turn.partial
			}
			if answer != "" {
				m.aiMessageText(c, &turn.answerBody, "回复正文", answer, fontSize, turn.request == nil, blocked)
			}
			if turn.projectDirectory != "" {
				if ui.Button(c.Part("open-project"), uiText("打开项目")).Icon(folderIcon).Outline().Height(28).Disabled(blocked).Clicked() {
					c.After(func() { m.chooseProjectWindow(turn.projectDirectory) })
				}
			}
			a := &m.ai
			if (turn.failed || turn.stopped) && !a.responding() && a.prompt.Text() == "" && len(a.clipboardImage) == 0 {
				if ui.Button(c.Part("edit-question"), uiText("重新编辑问题")).Ghost().Height(26).FontSize(12).Disabled(blocked).Clicked() {
					c.After(func() {
						a.prompt.SetText(turn.prompt)
						a.focusPrompt = true
					})
				}
			}
			if len(turn.changes) > 0 {
				label := fmt.Sprintf(uiText("审阅本轮修改 · %d 个文件"), len(turn.changes))
				if len(turn.changes) == 1 {
					label = uiText("查看差异 · ") + turn.changes[0].target.file.Name
					if turn.changes[0].target.file.ID == 0 {
						label = uiText("预览草稿")
					}
				}
				if ui.Button(c.Part("review-round"), label).Icon(historyCompareIcon).Outline().Height(30).FillWidth().FontSize(12).Disabled(blocked).Clicked() {
					c.After(func() { a.showReview(turn, 0) })
				}
			}
			if a.undoTurn == turn && ui.Button(c.Part("undo-round"), uiText("撤销本轮改动")).
				Ghost().Height(28).Disabled(blocked).Clicked() {
				c.After(func() {
					if err := m.undoAIReview(turn); err != nil {
						a.message = err.Error()
					}
				})
			}
		})
	})
}

func (m *editorApp) aiActivityCard(c ui.C, turn *aiTurn, blocked bool) {
	var steps []string
	if activity := turn.activity.Load(); activity != nil {
		steps = *activity
	}
	if turn.request == nil && len(steps) == 0 {
		return
	}
	text := uiText("任务完成")
	switch {
	case turn.failed:
		text = uiText("任务失败")
	case turn.stopped:
		text = uiText("请求已停止")
	case turn.request != nil:
		text = uiText("正在准备…")
		if len(steps) != 0 {
			text = steps[len(steps)-1]
		}
	}
	ui.Column(c).FillWidth().Gap(3).Pad(5).Radius(7).Border(1, m.theme.Border).Background(m.theme.Card).Children(func() {
		control := ui.Button(c.Part("toggle"), text).Icon(chevronDownIcon).Ghost().Height(27).FillWidth().
			FontSize(12).Tooltip(uiText("查看任务活动")).Disabled(blocked || len(steps) == 0)
		if control.Clicked() {
			turn.activityOpen = !turn.activityOpen
		}
		if turn.activityOpen {
			for i, step := range steps {
				ui.Text(c.KeyInt(i), step).Muted().FontSize(11).PadX(8).Ellipsis()
			}
		}
	})
}

func (m *editorApp) aiCopyButton(c ui.C, label, value string, blocked bool) {
	button := ui.Button(c, label).Icon(copyIcon).IconOnly().Ghost().Size(24, 24).Shrink(0).Tooltip(label).Disabled(blocked)
	if button.Clicked() {
		c.After(func() { m.copyAIText(label, value) })
	}
}

func (m *editorApp) copyAIText(label, value string) {
	if value == "" {
		return
	}
	if err := app.SetClipboardText(value); err != nil {
		m.ai.message = err.Error()
		return
	}
	m.ai.message = uiText("已") + label
}

func (m *editorApp) aiComposer(c ui.C, blocked bool, fontSize, promptHeight float32) {
	a := &m.ai
	busy := a.responding()
	surface := m.theme.CardElevated
	border := m.theme.Border
	if !a.prompt.ID.IsZero() && c.Canvas().Focused() == a.prompt.ID {
		border = m.theme.Ring
	}
	a.composerDropID = ui.ID(c.Part("drop"))
	ui.Column(c).FillWidth().Grow(1).Basis(0).MinHeight(0).Pad(aiComposerPad).Gap(aiComposerGap).Radius(10).Border(aiComposerBorder, border).Background(surface).
		HitWith(a.composerDropID, uiText("AI 输入区"), gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true}).Children(func() {
		m.aiAttachmentChips(c.Part("attachments"), blocked)
		m.aiReferenceButton(c.Part("references"), blocked)
		m.aiClipboardImageChip(c.Part("clipboard-image"), blocked)
		if a.message != "" {
			status := ui.Row(c).FillWidth().Height(18).Items(ui.Center)
			status.HitWith(ui.ID(c), a.message, gfx.HitOptions{Role: gfx.RoleGroup, SkipFocus: true}).Tooltip(a.message)
			status.Children(func() { ui.Text(c, a.message).FillWidth().FontSize(12).Muted().Ellipsis() })
		}
		hint := uiText("发送消息或交办任务 · / 查看指令") + "\n" + uiText("拖入或粘贴文件")
		a.prompt.Hint = uiText("Enter 发送 · Shift+Enter 换行 · 支持拖入或粘贴附件")
		input := ui.TextArea(c, &a.prompt, uiText("AI 指令"), hint).
			FillWidth().Grow(1).Basis(0).MinHeight(promptHeight).PadX(m.theme.Metrics.TextInsetX()).PadY(aiPromptPadY).FontSize(fontSize).
			Background(surface).Border(0, gfx.Color{}).Focus(ui.Look{}.Background(surface)).Disabled(blocked).OnKey(m.aiPromptShortcut)
		if a.focusPrompt && !blocked {
			input.AutoFocus()
			a.focusPrompt = false
		}
		ui.Row(c.Part("actions")).FillWidth().Items(ui.Center).Gap(4).Children(func() {
			m.aiContextPicker(c.Part("context"), blocked || busy)
			m.aiApprovalPicker(c.Part("approval"), blocked || busy)
			m.aiProfilePicker(c.Part("profile"), blocked || busy)
			if busy {
				if ui.Button(c, uiText("停止请求")).Icon(aiStopIcon).IconOnly().Outline().Size(aiComposerActionHeight, aiComposerActionHeight).Shrink(0).Radius(10).Tooltip(uiText("停止请求")).Disabled(blocked).Clicked() {
					c.After(func() {
						a.stopRequest()
						m.recordDiagnostic("ai.cancel", nil)
					})
				}
			} else if ui.Button(c, uiText("发送给模型")).Icon(aiSendIcon).IconOnly().Size(aiComposerActionHeight, aiComposerActionHeight).Shrink(0).Radius(10).Tooltip(uiText("Enter 发送 · Shift+Enter 换行")).
				ButtonRecipe(m.aiSendRecipe).
				Disabled(blocked || strings.TrimSpace(a.prompt.Text()) == "" && len(a.clipboardImage) == 0).Clicked() {
				c.After(m.startAI)
			}
		})
	})
}
