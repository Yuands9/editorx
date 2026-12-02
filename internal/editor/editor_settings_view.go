package editor

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

var installedEditorFonts = sync.OnceValue(func() []string {
	return append([]string{""}, app.MonospaceFamilies()...)
})

var editorFontSizes = func() []int {
	sizes := make([]int, 0, maxEditorFontSize-minEditorFontSize+1)
	for size := minEditorFontSize; size <= maxEditorFontSize; size++ {
		sizes = append(sizes, size)
	}
	return sizes
}()

func (s *settingsPageState) loadEditorFonts() {
	s.fontRequest = ui.NewEffect[[]string, int](func(context.Context) ([]string, error) {
		return installedEditorFonts(), nil
	})
}

func (m *editorApp) editorSettings(c ui.C) {
	s := &m.appSettings
	draft := &s.draft.Editor
	before := *draft
	if s.fontRequest != nil {
		ui.Effect(c.Part("font-list"), s.fontRequest, 0)
		if fonts, _, ready := s.fontRequest.Take(); ready {
			s.fonts, s.fontRequest = fonts, nil
		}
	}
	fonts := s.fonts
	if len(fonts) == 0 {
		fonts = []string{""}
	}
	if !slices.Contains(fonts, draft.FontFamily) {
		fonts = append(slices.Clone(fonts), draft.FontFamily)
	}
	previewBelow := c.Bounds().Height < 660
	if !previewBelow {
		m.editorSettingsPreview(c.Part("preview"), *draft)
	}
	m.applicationSetting(c.Part("syntax-scheme"), uiText("代码配色"), uiText("只调整语法颜色，明暗度随编辑器界面变化。"), func() {
		ui.Select(c, &draft.SyntaxScheme, editorSyntaxSchemes, editorSyntaxSchemeLabel).
			Label(uiText("代码配色")).Width(198).Height(34)
	})
	m.applicationSetting(c.Part("font"), uiText("编辑区字体"), uiText("使用系统已安装的等宽字体。"), func() {
		ui.Select(c, &draft.FontFamily, fonts, func(font string) string {
			if font == "" {
				return uiText("系统默认")
			}
			return font
		}).Label(uiText("编辑区字体")).Width(224).Height(34).ListMaxHeight(288).Disabled(s.fontRequest != nil)
	})
	m.applicationSetting(c.Part("size"), uiText("字号"), uiText("适用于代码、文本和 JSON 编辑区。"), func() {
		ui.Select(c, &draft.FontSize, editorFontSizes, func(size int) string { return fmt.Sprintf("%d px", size) }).
			Label(uiText("编辑区字号")).Width(112).Height(34).ListMaxHeight(286)
	})
	m.applicationSetting(c.Part("tab"), uiText("Tab 缩进"), uiText("设置 Tab 的列宽和按键插入的字符。"), func() {
		ui.Row(c.Part("tab-controls")).Items(ui.Center).Gap(8).Children(func() {
			ui.Select(c.Part("tab-width"), &draft.TabWidth, editorTabWidths, func(width int) string { return fmt.Sprintf(uiText("%d 列"), width) }).
				Label(uiText("Tab 宽度")).Width(82).Height(34)
			ui.Select(c.Part("tab-character"), &draft.HardTabs, []bool{false, true}, func(hardTabs bool) string {
				if hardTabs {
					return uiText("Tab 字符")
				}
				return uiText("空格")
			}).Label(uiText("Tab 键输入")).Width(112).Height(34)
		})
	})
	m.editorWrapSettings(c.Part("wrap"), draft)
	m.applicationSettingSwitch(c.Part("completion"), uiText("输入时自动补全"),
		uiText("输入两个字符并短暂停顿后显示候选。按 Tab 接受。"), &draft.AutomaticCompletion)
	if previewBelow {
		m.editorSettingsPreview(c.Part("preview"), *draft)
	}
	ui.Text(c, uiText("文件自动保存")).Bold().FontSize(14)
	if m.ide == nil {
		m.applicationSettingSwitch(c.Part("autosave-text"), uiText("EditorX 自动保存"),
			uiText("自动保存已有路径的文本文件，先前版本可在本地历史查看。"), &draft.AutoSaveText)
	} else {
		ideAutoSave := !draft.DisableIDEAutoSave
		if m.applicationSettingSwitch(c.Part("autosave-ide"), uiText("EditorX IDE 自动保存"),
			uiText("在后台保存已命名文件，先前版本可在本地历史查看。遇到磁盘改动时保留草稿。"), &ideAutoSave) {
			draft.DisableIDEAutoSave = !ideAutoSave
		}
		lineHistory := !draft.DisableGitLineHistory
		if m.applicationSettingSwitch(c.Part("git-line-history"), uiText("Git 行提交信息"),
			uiText("点击代码行，在行尾显示最近提交的时间、作者和说明。"), &lineHistory) {
			draft.DisableGitLineHistory = !lineHistory
		}
		frontendChecks := !draft.DisableFrontendDiagnostics
		if m.applicationSettingSwitch(c.Part("frontend-checks"), uiText("前端实时检查"),
			uiText("编辑 Vue、JavaScript 或 TypeScript 文件时检查类型和项目 ESLint 规则。"), &frontendChecks) {
			draft.DisableFrontendDiagnostics = !frontendChecks
		}
		m.applicationSettingSwitch(c.Part("frontend-format"), uiText("保存时使用 Prettier"),
			uiText("保存已改动的前端源码时使用项目安装的 Prettier 和现有格式配置。"), &draft.FrontendFormatOnSave)
	}
	ui.Text(c, uiText("文件标签")).Bold().FontSize(14)
	m.applicationSettingSwitch(c.Part("wrap-file-tabs"), uiText("多行显示文件标签"),
		uiText("标签栏宽度不足时自动换行。"), &draft.WrapFileTabs)
	limitText := strconv.Itoa(draft.OpenTabLimit)
	if s.tabLimitSaved != limitText {
		s.tabLimitField.SetText(limitText)
		s.tabLimitSaved = limitText
	}
	label := uiText("打开文件上限")
	limit, err := strconv.Atoi(strings.TrimSpace(s.tabLimitField.Text()))
	valid := err == nil && limit >= 0
	m.applicationSetting(c.Part("open-tab-limit"), label, uiText("0 表示不限。超过上限时从左向右关闭标签，保留固定、未保存和分屏中的文件。"), func() {
		ui.Row(c).Gap(6).Items(ui.Center).Children(func() {
			field := ui.TextField(c.Part("limit"), &s.tabLimitField, label, "0").Width(76).Height(32)
			apply := ui.Button(c.Part("apply-limit"), uiText("应用")).Height(32).Disabled(!valid || limit == draft.OpenTabLimit)
			if valid && (apply.Clicked() || field.Submitted()) {
				draft.OpenTabLimit = limit
				s.tabLimitField.SetText(strconv.Itoa(limit))
			}
		})
	})
	if !valid {
		ui.Text(c, uiText("请输入 0 或正整数")).Color(m.theme.Danger).FontSize(12)
	}
	if !draft.equal(before) {
		c.After(m.saveApplicationSettings)
	}
}

func (m *editorApp) editorWrapSettings(c ui.C, draft *editorPreferences) {
	settings := &m.appSettings
	m.applicationSetting(c, uiText("默认自动折行"), uiText("为选中的文件类型开启折行。"), func() {
		icon := chevronRightIcon
		if settings.wrapTypesOpen {
			icon = chevronDownIcon
		}
		if ui.Button(c.Part("types"), fmt.Sprintf(uiText("文件类型 · %d 项"), len(draft.WrapFileTypes))).
			Icon(icon).Outline().Height(34).Clicked() {
			settings.wrapTypesOpen = !settings.wrapTypesOpen
		}
	})
	if settings.wrapTypesOpen {
		ui.Grid(c.Part("types-list"), 140).FillWidth().Pad(12).Gap(6).Radius(12).
			Border(1, m.theme.Border).Children(func() {
			for _, language := range editorWrapLanguages {
				enabled := draft.wraps(language)
				if ui.Switch(c.Key(language), &enabled, uiText(language)).FontSize(13).Height(30).HitExact().Changed() {
					draft.setWrapFileType(language, enabled)
				}
			}
		})
	}
}

func (m *editorApp) editorSettingsPreview(c ui.C, preferences editorPreferences) {
	settings := &m.appSettings
	sample := "// EditorX\npublic class Preview {\n    String title = \"Hello\";\n    int count = 42;\n    boolean ready = true;\n}"
	pane := settings.editorPreview
	if pane == nil {
		pane = newEditorPane(sample, true)
		settings.editorPreview = pane
	} else if pane.text.String() != sample {
		pane.replace(sample)
	}
	pane.light = m.light
	pane.applyEditorPreferences(preferences)
	pane.view.Snapshot.Language = "Java"
	pane.view.Snapshot.Wrap = preferences.wraps("Java")
	ui.Text(c, uiText("实时预览")).Muted().FontSize(12)
	pane.declare(c, "编辑器设置预览", false).FillWidth().Height(max(110, float32(preferences.FontSize)*6)).Radius(10).Clip()
}
