package editor

import "github.com/vivaui/viva/ui"

func (m *editorApp) aiWelcome(c ui.C) {
	ui.Column(c).Fill().Center().PadX(5).Gap(2).Children(func() {
		m.aiAssistantMark(c, 62)
		ui.Wrap(c, uiText("告诉我你想了解什么，我来帮你分析")).FillWidth().TextCenter().Bold().FontSize(16)
	})
}
