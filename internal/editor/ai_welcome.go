package editor

import "github.com/vivaui/viva/ui"

func (m *editorApp) aiWelcome(c ui.C) {
	ui.Column(c).Fill().Center().PadX(14).Gap(9).Children(func() {
		m.aiAssistantMark(c, 34)
		ui.Text(c, uiText("AI 工作台")).Bold().FontSize(17)
		ui.Wrap(c, uiText("描述任务，或添加文件、选区与报错供助手查阅。")).FillWidth().TextCenter().FontSize(12).Muted()
	})
}
