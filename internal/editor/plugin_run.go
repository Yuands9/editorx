package editor

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/Yuands9/editorx/internal/doccomponents"
	"github.com/Yuands9/editorx/internal/plugins"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/text"
	"github.com/vivaui/viva/ui"
)

type pluginPreview struct {
	Open       bool
	Ready      bool
	Title      string
	Output     string
	Field      ui.Field
	Copied     bool
	Tab        *editorTab
	Selection  text.Range
	Revision   uint64
	Write      bool
	AllowEmpty bool
}

func (m *editorApp) pluginSelectionAvailable(tab *editorTab) bool {
	return m.pluginTextAvailable(tab, false)
}

func (m *editorApp) pluginTextAvailable(tab *editorTab, allowEmpty bool) bool {
	if !historyEditableTab(tab) || tab.protection != nil || tab != m.active || m.vaultActive() ||
		m.pluginBoard != nil || m.ctool != nil || m.editorSplit != nil || tab.format() == "Markdown" && tab.markdownMode == "预览" {
		return false
	}
	editor := tab.source.text
	selection := editor.Selection()
	return editor.SelectionCount() == 1 && (allowEmpty || selection.Start != selection.End) && !editor.CompositionActive()
}

func (m *editorApp) pluginRunActions(c ui.C, edition pluginEdition, enabled, busy bool) {
	manifest := edition.Manifest
	if len(manifest.Commands) == 0 {
		return
	}
	p := &m.plugins
	selected := m.pluginSelectionAvailable(m.active)
	ui.Column(c).FillWidth().Pad(12).Gap(6).Radius(10).Background(m.theme.Card).Children(func() {
		ui.Text(c.Part("title"), uiText("插件命令")).Bold()
		hint := uiText("在编辑器里选中文本后即可运行")
		switch {
		case !enabled:
			hint = uiText("启用插件后即可运行")
		case selected:
			hint = fmt.Sprintf(uiText("运行于 %s 的选区"), m.active.tabTitle())
		case edition.Source == "Open VSX" && strings.HasPrefix(manifest.Commands[0].ID, "snippet-"):
			hint = uiText("在当前光标处插入片段")
		}
		ui.Wrap(c.Part("selection"), hint).FillWidth().FontSize(12).Muted()
		for _, command := range manifest.Commands {
			available := selected || edition.Source == "Open VSX" && strings.HasPrefix(command.ID, "snippet-") && m.pluginTextAvailable(m.active, true)
			part := c.Key(command.ID)
			ui.Row(part).FillWidth().Height(33).Gap(8).Items(ui.Center).Children(func() {
				ui.Text(part.Part("name"), command.Title).Grow(1).MinWidth(0).Ellipsis().FontSize(13)
				if ui.Button(part.Part("run"), uiText("运行")).Secondary().Height(29).
					Label(fmt.Sprintf(uiText("运行 %s"), command.Title)).Disabled(!enabled || !available || busy || p.run != nil || p.preview != nil).Clicked() {
					c.After(func() { m.runPluginCommand(manifest.ID, command.ID) })
				}
			})
		}
	})
}

func (m *editorApp) enabledPluginCommands() []navigationItem {
	records, _ := m.readPluginRegistry()
	var items []navigationItem
	for _, item := range records {
		if !item.Enabled {
			continue
		}
		manifest := item.Active.Manifest
		for _, cmd := range manifest.Commands {
			items = append(items, navigationItem{label: cmd.Title, detail: manifest.Name,
				search:   strings.ToLower(cmd.Title + " " + manifest.Name + " " + manifest.ID),
				pluginID: manifest.ID, pluginCommand: cmd.ID})
		}
	}
	return items
}

func (m *editorApp) pluginSelectionMenu(c ui.C, menu *ui.MenuItems, tab *editorTab) {
	if !m.pluginSelectionAvailable(tab) {
		return
	}
	commands := m.enabledPluginCommands()
	if len(commands) == 0 {
		return
	}
	menu.Sub(uiText("插件命令"), func(items *ui.MenuItems) {
		for _, item := range commands {
			if items.Item(item.label).Clicked() {
				c.After(func() { m.runPluginCommand(item.pluginID, item.pluginCommand) })
			}
		}
	})
}

func (m *editorApp) runPluginCommand(id, commandID string) {
	switch id {
	case "center":
		m.openPluginCenter()
		return
	case builtinDrawingID:
		if m.drawingPluginEnabled() {
			m.openPluginBoard("")
		}
		return
	case builtinCtoolID:
		m.openCtool()
		return
	}
	p := &m.plugins
	tab := m.active
	if p.run != nil || p.preview != nil || !m.pluginTextAvailable(tab, true) {
		return
	}
	item, err := readPluginRecord(filepath.Join(m.pluginRegistryDirectory(), id+".json"))
	if err != nil {
		m.reportPluginRunProblem(err.Error())
		return
	}
	if !item.Enabled {
		m.reportPluginRunProblem(uiText("该插件已禁用"))
		return
	}
	allowEmpty := item.Active.Source == "Open VSX" && strings.HasPrefix(commandID, "snippet-")
	if !m.pluginTextAvailable(tab, allowEmpty) {
		return
	}
	pkg, err := plugins.ReadPackage(item.Active.Package)
	if err != nil {
		m.reportPluginRunProblem(err.Error())
		return
	}
	if !samePluginManifest(item.Active.Manifest, pkg.Manifest) {
		m.reportPluginRunProblem(uiText("插件安装记录和插件包不一致，请重新安装"))
		return
	}
	index := slices.IndexFunc(pkg.Manifest.Commands, func(cmd plugins.Command) bool { return cmd.ID == commandID })
	if index < 0 {
		return
	}
	cmd := pkg.Manifest.Commands[index]
	editor := tab.source.text
	selection := editor.Selection()
	a, b := editor.ByteOffset(selection.Start), editor.ByteOffset(selection.End)
	if b-a > plugins.MaxTextBytes {
		m.reportPluginRunProblem(uiText("选区超过插件输入上限"))
		return
	}
	settings := make(map[string]string)
	for _, field := range pkg.Manifest.Settings {
		value, ok := item.Settings[field.ID]
		if !ok || len(value) > 512 {
			value = field.Default
		}
		settings[field.ID] = value
	}
	input := plugins.Input{Selection: strings.Clone(editor.CommittedString()[a:b]), Settings: settings}
	var archive *doccomponents.Archive
	if item.Active.Runtime || externalDocumentComponents {
		archive, err = m.documentComponent(extensionHostKind)
		if err != nil {
			revision := editor.TrackEdits()
			m.requestDocumentComponent(extensionHostKind, err, func() {
				if m.active == tab && editor.TrackEdits() == revision && editor.Selection() == selection {
					m.runPluginCommand(id, commandID)
				} else {
					m.reportPluginRunProblem(uiText("选区或文档已变化，请重新运行插件"))
				}
			}, func() {})
			return
		}
	}
	if item.Active.Runtime {
		input.Command = cmd.ID
	}
	script := pkg.Scripts[cmd.Script]
	p.preview = &pluginPreview{Title: cmd.Title, Tab: tab, Selection: selection, Revision: editor.TrackEdits(),
		Write: slices.Contains(pkg.Manifest.Permissions, "selection.write"), AllowEmpty: allowEmpty}
	directory := m.dataDirectory
	p.run = ui.NewEffect[string, int](func(ctx context.Context) (string, error) {
		if archive == nil {
			return plugins.Run(ctx, script, input)
		}
		executable, err := installExtensionHost(directory, archive)
		if err != nil {
			return "", err
		}
		return plugins.RunWorker(ctx, executable, script, input)
	})
	m.status = uiText("正在运行插件…")
	if m.pluginCenterOpen() {
		p.problem, p.notice = "", m.status
	}
	m.invalidator.Invalidate()
}

func (m *editorApp) reportPluginRunProblem(message string) {
	m.status = message
	if m.pluginCenterOpen() {
		m.plugins.problem, m.plugins.notice = message, ""
	}
}

func samePluginManifest(a, b plugins.Manifest) bool {
	return a.ID == b.ID && a.Name == b.Name && a.Version == b.Version && a.API == b.API &&
		a.Description == b.Description && slices.Equal(a.Permissions, b.Permissions) &&
		slices.Equal(a.Commands, b.Commands) && slices.Equal(a.Settings, b.Settings)
}

func (m *editorApp) updatePluginRun(c ui.C) {
	p := &m.plugins
	if p.run == nil {
		return
	}
	ui.Effect(c, p.run, 0)
	output, err, done := p.run.Take()
	if !done {
		return
	}
	p.run = nil
	if p.preview == nil {
		return
	}
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			err = errors.New(uiText("插件运行超时"))
		}
		p.log = fmt.Sprintf(uiText("%s 运行失败：%s"), p.preview.Title, err)
		m.reportPluginRunProblem(p.log)
		p.preview = nil
		return
	}
	p.log = fmt.Sprintf(uiText("已运行 %s"), p.preview.Title)
	m.status = p.log
	if m.pluginCenterOpen() {
		p.notice = p.log
	}
	p.preview.Open, p.preview.Ready, p.preview.Output = true, true, output
	visible := output
	if len(visible) > 12<<10 {
		end := 12 << 10
		for !utf8.RuneStart(visible[end]) {
			end--
		}
		visible = visible[:end] + "\n" + uiText("… 可复制完整结果或在新标签中查看")
	}
	p.preview.Field.SetText(visible)
}

func (m *editorApp) applyPluginPreview(result *pluginPreview) {
	if !result.Write || !m.pluginTextAvailable(result.Tab, result.AllowEmpty) ||
		result.Tab.source.text.TrackEdits() != result.Revision || result.Tab.source.text.Selection() != result.Selection {
		m.reportPluginRunProblem(uiText("选区或文档已变化，请重新运行插件"))
		m.plugins.preview = nil
		return
	}
	editor := result.Tab.source.text
	editor.BreakUndoGroup()
	editor.ReplaceRange(result.Selection, result.Output)
	editor.BreakUndoGroup()
	result.Tab.source.focus = true
	m.plugins.preview = nil
	m.status = uiText("已应用插件结果")
	if m.pluginCenterOpen() {
		m.plugins.notice = m.status
	}
}

func (m *editorApp) pluginResultDialog(c ui.C) {
	result := m.plugins.preview
	if result == nil || !result.Ready {
		return
	}
	ui.ModalWith(c, &result.Open, result.Title, ui.ModalSpec{Width: min(620, c.Bounds().Width-32)}, func() {
		ui.TextArea(c.Part("output"), &result.Field, uiText("插件结果"), uiText("结果为空")).
			FillWidth().Height(220).ReadOnly(true)
	}, func() {
		if ui.Button(c.Part("cancel"), uiText("关闭")).Ghost().Height(34).Clicked() {
			result.Open = false
		}
		copyLabel := "复制结果"
		if result.Copied {
			copyLabel = "已复制"
		}
		if ui.Button(c.Part("copy"), uiText(copyLabel)).Ghost().Height(34).Disabled(result.Output == "").Clicked() {
			c.After(func() {
				if err := app.SetClipboardText(result.Output); err != nil {
					m.fail(err)
				} else {
					result.Copied = true
				}
			})
		}
		if ui.Button(c.Part("new-tab"), uiText("在新标签中打开")).Ghost().Height(34).Clicked() {
			c.After(func() {
				m.plugins.preview = nil
				if m.pluginCenterOpen() {
					m.closeSettings()
				}
				m.newDocument()
				if m.active != nil {
					m.active.source.text.Insert(result.Output)
				}
			})
		}
		label := "替换选区"
		if result.AllowEmpty && result.Selection.Start == result.Selection.End {
			label = "插入片段"
		}
		if result.Write && settingsAction(c.Part("apply"), uiText(label)).Clicked() {
			c.After(func() { m.applyPluginPreview(result) })
		}
	})
	if !result.Open {
		m.plugins.preview = nil
	}
}
