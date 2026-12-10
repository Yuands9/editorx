package editor

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"time"

	"github.com/Yuands9/editorx/internal/plugins"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/ui"
)

const pluginGuideScript = "function run(input) {\n  return input.selection.toUpperCase();\n}\n"
const pluginAgentGuideFilename = "editorx-plugin-agent-guide.md"

//go:embed assets/plugin-agent-guide.md
var pluginAgentGuide string

func pluginGuideManifest() plugins.Manifest {
	title := uiText("将选区转为大写")
	return plugins.Manifest{ID: "example.uppercase", Name: title, Version: "1.0.0", API: plugins.API,
		Permissions: []string{"selection.read", "selection.write"},
		Commands:    []plugins.Command{{ID: "uppercase", Title: title, Script: "uppercase.js"}}}
}

func (m *editorApp) pluginDeveloperGuide(c ui.C) {
	p := &m.plugins
	ui.ModalWith(c, &p.guideOpen, uiText("插件开发指南"), ui.ModalSpec{Width: min(650, c.Bounds().Width-32)}, func() {
		ui.Scroll(c.Part("scroll")).FillWidth().Height(min(442, max(152, c.Bounds().Height-170))).Scrollbars().Children(func() {
			ui.Column(c.Part("steps")).FillWidth().PadRight(10).Gap(9).Children(func() {
				ui.Text(c.Part("files"), uiText("准备插件目录")).Bold()
				ui.Wrap(c.Part("manifest"), uiText("在同一个目录放 manifest.json 和 UTF-8 的 .js 脚本。ID 使用 publisher.plugin，editorx. 为内置插件保留，版本使用 1.0.0 这类三段数字。每个命令在 commands 中填写 id、title 和 script。TypeScript 先打包成单文件脚本。")).FillWidth()
				ui.Row(c.Part("samples")).FillWidth().Gap(8).Items(ui.Center).Children(func() {
					if settingsAction(c.Part("manifest"), uiText("复制 manifest.json")).Icon(copyIcon).Clicked() {
						c.After(func() {
							data, _ := json.MarshalIndent(pluginGuideManifest(), "", "  ")
							m.copyPluginGuideFile("manifest.json", string(data)+"\n")
						})
					}
					if settingsAction(c.Part("script"), uiText("复制 uppercase.js")).Icon(copyIcon).Clicked() {
						c.After(func() { m.copyPluginGuideFile("uppercase.js", pluginGuideScript) })
					}
				})
				ui.Text(c.Part("api"), fmt.Sprintf(uiText("API v%d 与权限"), plugins.API)).Bold()
				ui.Wrap(c.Part("schema"), fmt.Sprintf(uiText("清单必填 id、name、version、apiVersion、permissions、commands。apiVersion 填 %d。可选的 settings 用 id、label 和 default 定义字符串设置。"), plugins.API)).FillWidth()
				ui.Wrap(c.Part("entry"), uiText("脚本提供同步的 run(input)，读取 input.selection 和 input.settings，返回字符串。selection.read 必填，selection.write 允许用户在预览后确认替换。脚本无法访问网络、文件或剪贴板。")).FillWidth()
				ui.Wrap(c.Part("limits"), fmt.Sprintf(uiText("每次运行最多 %d 秒。选区、单个脚本和结果各限 %d KiB，插件包限 %d MiB。"), plugins.WorkerTimeout/time.Second, plugins.MaxTextBytes>>10, plugins.MaxPackageBytes>>20)).FillWidth().Muted()
				ui.Text(c.Part("workflow"), uiText("本地调试与分发")).Bold()
				ui.Wrap(c.Part("load"), uiText("点「加载插件目录」并授权。选中文本后，从插件详情或右键「插件命令」运行。修改脚本后，在详情点「重新加载」。")).FillWidth()
				ui.Wrap(c.Part("package"), uiText("点「更多 → 打包插件」生成 .editorx-plugin 或 ZIP，发给其他人从文件安装。公开上架时，用「在 GitHub 提交插件」提交源码、许可证、候选包和 SHA-256。")).FillWidth()
			})
		})
	}, func() {
		if p.guideNotice != "" {
			ui.Text(c.Part("notice"), p.guideNotice).Grow(1).MinWidth(0).Ellipsis().FontSize(12).Muted()
		}
		if settingsAction(c.Part("save-guide"), uiText("保存 AI 开发文档…")).Icon(saveIcon).Clicked() {
			c.After(m.savePluginAgentGuide)
		}
		if ui.Button(c.Part("close"), uiText("关闭")).Ghost().Height(34).Clicked() {
			p.guideOpen = false
		}
	})
}

func (m *editorApp) savePluginAgentGuide() {
	path, err := app.SaveFile(app.SaveFileOptions{
		Title: uiText("保存 AI 开发文档…"), SuggestedName: pluginAgentGuideFilename, DefaultExtension: "md",
		Filters: []app.FileFilter{{Name: "Markdown", Pattern: "*.md"}},
	})
	if errors.Is(err, app.ErrCanceled) || err == nil && path == "" {
		m.plugins.guideNotice = uiText("已取消保存开发文档")
		return
	}
	if err == nil {
		err = writeFileAtomically(path, func(writer io.Writer) error {
			_, err := io.WriteString(writer, pluginAgentGuide)
			return err
		})
	}
	if err != nil {
		m.recordDiagnostic("plugins.guide.save", err)
		m.plugins.guideNotice = uiText("无法保存开发文档，请检查保存位置。")
		return
	}
	m.plugins.guideNotice = fmt.Sprintf(uiText("已保存开发文档 %s"), filepath.Base(path))
}

func (m *editorApp) copyPluginGuideFile(name, source string) {
	if err := app.SetClipboardText(source); err != nil {
		m.recordDiagnostic("plugins.guide.copy", err)
		m.plugins.guideNotice = fmt.Sprintf(uiText("无法复制 %s"), name)
		return
	}
	m.plugins.guideNotice = fmt.Sprintf(uiText("已复制 %s，请保存到插件目录。"), name)
}
