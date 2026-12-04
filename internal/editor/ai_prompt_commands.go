package editor

import (
	"strings"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
)

type aiPromptCommand struct {
	name, label, detail string
}

var aiPromptCommands = [...]aiPromptCommand{
	{"/file", "附加文件", "从本机选取文件"},
	{"/plan", "制定计划", "起草一条规划指令"},
	{"/permission", "改动审批", "选择本轮修改权限"},
	{"/model", "模型", "选择模型和推理等级"},
}

const aiPlanPrompt = "请先制定实施计划，列出涉及的文件和验证步骤。任务："

func (a *aiAssistant) matchPromptCommands() []aiPromptCommand {
	input := a.prompt.Text()
	if input != a.commandInput {
		a.commandInput, a.dismissedCommand, a.commandIndex = input, "", 0
	}
	if input == a.dismissedCommand || !strings.HasPrefix(input, "/") {
		return nil
	}
	var matches []aiPromptCommand
	for _, command := range aiPromptCommands {
		if strings.HasPrefix(command.name, input) {
			matches = append(matches, command)
		}
	}
	return matches
}

func (m *editorApp) selectPromptCommand(command aiPromptCommand) {
	a := &m.ai
	a.focusPrompt, a.dismissedCommand = true, ""
	a.prompt.SetText("")
	switch command.name {
	case "/file":
		m.pickAIAttachments(false)
	case "/permission":
		a.approvalMenu = true
	case "/model":
		m.openAIModelPicker(true)
	case "/plan":
		a.prompt.SetText(uiText(aiPlanPrompt))
	}
}

func (m *editorApp) aiPromptCommandList(c ui.C, blocked bool) {
	a := &m.ai
	if blocked || a.prompt.ID.IsZero() || c.Canvas().Focused() != a.prompt.ID ||
		a.approvalMenu || a.profileMenu || a.contextMenu || a.historyMenu {
		return
	}
	commands := a.matchPromptCommands()
	if len(commands) == 0 {
		return
	}
	const rowHeight = 23
	visibleRows := min(len(commands), max(2, int((m.aiPromptSplit.Pos-10)/rowHeight)))
	scroll := ui.Scroll(c).FillWidth().Height(float32(visibleRows*rowHeight+8)).Shrink(0).Scrollbars().
		Radius(8).Border(1, m.theme.Border).Background(m.theme.CardElevated)
	if visibleRows < len(commands) {
		state := scroll.ScrollState()
		top := float32(a.commandIndex * rowHeight)
		if top < state.Offset || top >= state.Offset+float32(visibleRows*rowHeight) {
			state.ScrollTo(top)
		}
	}
	scroll.Children(func() {
		ui.Column(c).FillWidth().Pad(4).Gap(2).Children(func() {
			for i, command := range commands {
				place := c.Key(command.name)
				row := ui.Row(place).FillWidth().Height(21).PadX(7).Gap(8).Items(ui.Center).Radius(5).
					HitWith(ui.ID(place), command.name, gfx.HitOptions{Role: gfx.RoleButton, SkipFocus: true, Selected: i == a.commandIndex}).
					Hover(ui.Look{}.Background(m.theme.Hover))
				if i == a.commandIndex {
					row.Background(m.theme.Selection)
				}
				row.Children(func() {
					ui.Text(place, uiText(command.label)).FontSize(12).Shrink(0)
					ui.Text(place, command.name).FontSize(11).Muted().Shrink(0)
					ui.Text(place, uiText(command.detail)).FontSize(11).Muted().Grow(1).MinWidth(0).Ellipsis()
				})
				if row.Clicked() {
					c.After(func() { m.selectPromptCommand(command) })
				}
			}
		})
	})
}
