package editor

import (
	"fmt"
	"strings"

	"github.com/vivaui/viva/ui"
)

func (m *editorApp) pythonCodeMenu(c ui.C, menu *ui.MenuItems) {
	p := &m.ide.python
	enabled := m.pythonTab(m.active) && p.request == nil
	for _, action := range []struct{ label, kind string }{
		{"Python 补全 · Ctrl+空格", "completion"}, {"跳转到 Python 定义 · F12", "definition"}, {"查找 Python 引用 · Shift+F12", "references"},
	} {
		if menu.Item(uiText(action.label)).Disabled(!enabled).Clicked() {
			c.After(func() { m.requestPython(action.kind) })
		}
	}
	menu.Separator()
	root, _ := m.pythonContext()
	if menu.Item(uiText("安装 Python 开发组件")).Disabled(root == "" || p.install != nil).Clicked() {
		c.After(func() { m.installPythonTools(root) })
	}
	if p.request != nil || p.server != nil {
		if menu.Item(uiText("停止 Python 语言服务")).Clicked() {
			c.After(p.stopLanguage)
		}
	}
	if p.status != "" {
		menu.Label(strings.SplitN(p.status, "\n", 2)[0])
	}
}

func (m *editorApp) pythonReferencesPanel(c ui.C, blocked bool) {
	p := &m.ide.python
	m.ideLocationPanel(c, fmt.Sprintf(uiText("Python 位置（%d）"), len(p.locations)), &p.list, &p.referenceScroll, p.locations, blocked,
		m.hideIDETools, func(location lspLocation) {
			m.openIDELocation(location, lspURIPath(location.URI))
		})
}
