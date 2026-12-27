package editor

import (
	"fmt"
	"runtime"
	"strings"

	"github.com/Yuands9/editorx/internal/version"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	uimarkdown "github.com/vivaui/viva/ui/markdown"
)

func (m *editorApp) aboutSettings(c ui.C) {
	buildType := uiText("便携版")
	arch := runtime.GOARCH
	switch arch {
	case "amd64":
		arch = "x86-64"
	case "arm64":
		arch = "ARM64"
	}
	platform := "Windows"
	if runtime.GOOS == "darwin" {
		platform = "macOS"
		buildType = uiText("本机构建")
	}
	fields := []struct {
		label, value string
		icon         gfx.Icon
	}{
		{"版本", "v" + version.Number + " · " + buildType, infoIcon},
		{"运行平台", platform + " · " + arch, browserIcon},
		{"构建", version.Build(), settingsIcon},
		{"运行时", runtime.Version(), codeIcon},
	}
	name, modeDescription := applicationName, "打开、查看和编辑 Windows 上的日常文件。"
	if m.ide != nil {
		name, modeDescription = applicationIDEName, "在 Windows 上编辑、运行和构建开发项目。"
	}
	modeDescription = strings.ReplaceAll(modeDescription, "Windows", platform)
	m.workbenchFrame(ui.Row(c.Part("editorx")).FillWidth().Pad(16).Gap(16).Items(ui.Center), 14).
		Background(m.theme.Card).Children(func() {
		ui.Image(c, editorLogo(m.light)).Size(56, 56).Shrink(0)
		ui.Column(c).Grow(1).MinWidth(0).Gap(6).Children(func() {
			ui.Text(c, name).FontSize(23).Bold()
			ui.Wrap(c, uiText(modeDescription)).FillWidth().FontSize(13).Muted()
		})
		label := "复制版本信息"
		if m.appSettings.aboutCopied {
			label = "已复制"
		}
		if ui.Button(c.Part("copy-version"), uiText(label)).Icon(copyIcon).Secondary().Height(34).PadX(12).Radius(9).Shrink(0).Clicked() {
			c.After(func() {
				var report strings.Builder
				report.WriteString(name)
				for _, field := range fields {
					fmt.Fprintf(&report, "\n%s %s", uiText(field.label), field.value)
				}
				if err := app.SetClipboardText(report.String()); err != nil {
					m.appSettings.problem = uiText("无法复制版本信息：") + err.Error()
					m.appSettings.aboutCopied = false
					return
				}
				m.appSettings.problem = ""
				m.appSettings.aboutCopied = true
			})
		}
	})
	ui.Text(c, uiText("版本信息")).Bold().FontSize(14)
	m.workbenchFrame(ui.Column(c.Part("version-info")).FillWidth().Pad(12).Gap(8), 12).
		Background(m.theme.Card).Children(func() {
		for row := 0; row < len(fields); row += 2 {
			ui.Row(c.KeyInt(row)).FillWidth().Gap(8).Children(func() {
				for _, field := range fields[row : row+2] {
					ui.Column(c.Key(field.label)).Grow(1).Basis(0).MinWidth(0).Pad(10).Gap(3).
						Background(m.theme.Background).Radius(8).Children(func() {
						ui.Row(c).Gap(5).Items(ui.Center).Children(func() {
							ui.Icon(c, field.icon).Size(14, 14).Color(m.theme.MutedForeground)
							ui.Text(c, uiText(field.label)).FontSize(12).Muted()
						})
						ui.Wrap(c, field.value).FillWidth().FontSize(13)
					})
				}
			})
		}
	})
	m.configurationTransferSettings(c.Part("configuration-transfer"))
	description := uiText("在 Windows 文件右键菜单中添加 EditorX。")
	if m.appSettings.openWithRegistered {
		description = uiText("已添加，可在资源管理器的「打开方式」中选择 EditorX。")
	}
	openWithLabel := uiText("Windows 打开方式")
	if runtime.GOOS == "darwin" {
		openWithLabel = "Finder"
		description = uiText("在 Finder 的「打开方式」菜单中选择 EditorX。")
	}
	m.applicationSetting(c.Part("open-with"), openWithLabel, description, func() {
		if ui.Button(c, uiText("添加到打开方式")).Icon(addOpenWithIcon).Secondary().Height(34).PadX(12).Radius(9).Shrink(0).Clicked() {
			c.After(func() {
				if err := registerEditorOpenWith(); err != nil {
					m.appSettings.openWithRegistered = false
					m.appSettings.problem = uiText("无法添加到打开方式：") + err.Error()
					return
				}
				m.appSettings.problem = ""
				m.appSettings.openWithRegistered = true
			})
		}
	})
	m.diagnosticSettings(c.Part("diagnostics"))
	m.applicationSetting(c.Part("project"), uiText("开源项目"), "Apache-2.0", func() {
		if settingsExternalLink(c, uiText("打开 GitHub")).Clicked() {
			c.After(func() { m.openReleasePage(editorRepositoryURL) })
		}
	})
}

func updateButtonRecipe(theme gfx.Theme, variant components.ButtonVariant, state gfx.State) components.ButtonLook {
	look := components.ButtonRecipe(theme, variant, state)
	look.Foreground = theme.Success
	return look
}

func (m *editorApp) updateButton(c ui.C, blocked bool) {
	state := m.editorUpdates()
	if !state.available() {
		return
	}
	label := uiText("发现新版本 ") + state.cache.Release.Version
	if state.download != nil {
		label = uiText("正在下载更新")
	} else if state.staged != "" {
		label = uiText("更新已下载，安装并重启")
	}
	if ui.Button(c, label).Icon(updateAvailableIcon).IconOnly().Ghost().Size(32, 34).
		ButtonRecipe(updateButtonRecipe).Tooltip(label).Disabled(blocked).Clicked() {
		m.update.open = true
	}
}

func (m *editorApp) updateDialog(c ui.C) {
	if !m.update.open {
		return
	}
	state := m.editorUpdates()
	preferences, _ := m.applicationPreferences()
	release := state.cache.Release
	if preferences.UpdateSource == updateSourceGitHub {
		release.CNB = false
	}
	source := preferences.updateSource()
	if state.downloadFallback || release.CNB {
		source = updateSourceCNB
	}
	title := uiText("检查更新")
	if release.comparison > 0 {
		title = "EditorX " + release.Version + uiText(" 可更新")
	}
	ui.ModalWith(c, &m.update.open, title, ui.ModalSpec{Width: 600}, func() {
		ui.Column(c).FillWidth().Gap(10).Children(func() {
			switch {
			case state.check != nil:
				ui.Text(c, uiText("正在检查新版本…")).Muted()
			case release.Pending && release.comparison <= 0 && state.problem == "":
				ui.Wrap(c, uiText("当前平台的更新包尚未发布，请稍后再检查。")).FillWidth()
			case release.comparison > 0:
				if release.Pending {
					ui.Wrap(c, uiText("新版本正在分平台发布，以下是本机可用的最近版本。")).FillWidth().Muted()
				}
				description := uiText("当前版本 ") + version.Number
				if release.Size > 0 {
					description = fmt.Sprintf(uiText("当前版本 %s · 下载 %.1f MiB"), version.Number, float64(release.Size)/(1<<20))
				}
				if release.PageOnly {
					description = uiText("已从 GitHub 公开发布页确认新版本。可打开发布页下载。")
					if manualPlatformUpdates {
						description = uiText("项目有新版本。请在发布页确认是否提供适用于这台 Mac 的安装包。")
					}
				}
				if state.staged != "" && state.download == nil {
					description = uiText("当前版本 ") + version.Number + uiText("。安装前保存会话，完成后自动重新打开。")
				}
				ui.Wrap(c, description).FillWidth().Muted().FontSize(12)
				if state.downloadFallback {
					ui.Column(c.Part("mirror-fallback")).FillWidth().Gap(4).Pad(10).
						Border(1, m.theme.Border).Radius(8).Children(func() {
						ui.Text(c, uiText("官方镜像下载失败")).FontSize(13).Bold()
						ui.Wrap(c, uiText("已选择 CNB 镜像。点击「从 CNB 下载」继续更新。")).FillWidth().FontSize(12)
					})
				}
				if release.Notes != "" {
					m.update.notes.Source = release.Notes
					m.update.notes.Style = uimarkdown.Style{Size: 13, LineHeight: 21}
					ui.Scroll(c.Part("release-notes")).FillWidth().Height(220).Scrollbars().Pad(12).
						Border(1, m.theme.Border).Radius(8).Children(func() {
						uimarkdown.View(c, uiText("更新内容"), &m.update.notes).FillWidth().Height(max(180, m.update.notes.Height()))
					})
				}
				if state.download != nil {
					received := state.progress.received.Load()
					total := state.progress.total.Load()
					if total > 0 {
						ui.Text(c, fmt.Sprintf(uiText("正在下载并校验 · %.1f / %.1f MiB"), float64(received)/(1<<20), float64(total)/(1<<20))).Muted().FontSize(12)
						ui.Progress(c, min(1, float32(received)/float32(total))).FillWidth().Height(5)
					} else {
						ui.Text(c, fmt.Sprintf(uiText("正在下载并校验 · %.1f MiB"), float64(received)/(1<<20))).Muted().FontSize(12)
					}
				} else if state.staged != "" {
					ui.Text(c, uiText("更新已下载并校验，可以重启安装。")).FontSize(12).Color(m.theme.Success)
				}
			case state.problem == "" && release.comparison < 0:
				ui.Wrap(c, uiText("当前版本 ")+version.Number+uiText("。最新公开版本为 ")+release.Version+"。").FillWidth()
			case state.problem == "":
				ui.Text(c, uiText("已是最新版本 ")+version.Number)
			}
			if state.problem != "" {
				ui.Wrap(c, state.problem).FillWidth().Color(m.theme.Danger).FontSize(12)
			}
		})
	}, func() {
		if release.comparison > 0 && state.check == nil {
			if state.download == nil && state.staged == "" {
				previous := source
				ui.Text(c, uiText("更新源")).FontSize(12).Muted()
				ui.Select(c.Part("source"), &source, []string{updateSourceGitHub, updateSourceCNB}, func(source string) string {
					if source == updateSourceCNB {
						return "CNB"
					}
					return uiText("官方镜像（GitHub）")
				}).Label(uiText("更新源")).Width(160).Height(30)
				if previous != source {
					c.After(func() {
						if err := m.setUpdateSource(source); err != nil {
							state.problem = err.Error()
							return
						}
						state.problem, state.downloadFallback = "", false
					})
				}
			}
			ui.Slot(c).Grow(1)
			label := "跳过此版本"
			if state.download != nil {
				label = "取消下载"
			}
			if ui.Button(c, uiText(label)).Ghost().FontSize(12).Clicked() {
				if state.download != nil {
					c.After(m.cancelEditorDownload)
				} else {
					c.After(m.skipEditorUpdate)
				}
			}
		}
		dismiss := "关闭"
		if release.comparison > 0 {
			dismiss = "稍后"
		}
		if state.download != nil {
			dismiss = "后台下载"
		}
		if ui.Button(c, uiText(dismiss)).Ghost().FontSize(12).Clicked() {
			m.update.open = false
		}
		if state.check != nil || state.download != nil {
			return
		}
		if state.mirrorOffered && ui.Button(c.Part("mirror"), uiText("从 CNB 下载")).Ghost().FontSize(12).Clicked() {
			c.After(func() {
				if err := m.setUpdateSource(updateSourceCNB); err != nil {
					state.problem = err.Error()
				}
				preferences, _ := m.applicationPreferences()
				repository := preferences.updateRepository()
				if repository == "" {
					repository = officialCNBRepository
				}
				m.openReleasePage(repository + "/-/releases")
			})
		}
		if release.comparison <= 0 {
			if state.problem != "" && ui.Button(c, uiText("重新检查")).Icon(refreshIcon).FontSize(12).Clicked() {
				c.After(m.checkEditorUpdate)
			}
			return
		}
		switch {
		case release.PageOnly:
			label := "打开 GitHub 发布页"
			repository := preferences.updateRepository()
			if manualPlatformUpdates {
				label = "打开发布页"
			}
			if repository != "" || release.CNB {
				label = "打开 CNB 发布页"
			}
			if settingsExternalLink(c, uiText(label)).FontSize(12).Clicked() {
				c.After(func() {
					page := release.manualPage(repository)
					if err := app.OpenURL(page); err != nil {
						state.problem = uiText("无法打开发布页：") + err.Error()
					}
				})
			}
		case state.staged != "":
			if ui.Button(c, uiText("安装并重启")).FontSize(12).Disabled(m.desktop == nil).Clicked() {
				c.After(func() { m.desktop.restartForUpdate(state.staged) })
			}
		default:
			label := "下载更新"
			if state.problem != "" {
				label = "重试下载"
			}
			if source == updateSourceCNB {
				label = "从 CNB 下载"
			}
			if ui.Button(c, uiText(label)).FontSize(12).Clicked() {
				c.After(m.downloadEditorRelease)
			}
		}
	})
}
