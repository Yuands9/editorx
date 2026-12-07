# EditorX 开发交接

更新于 2026-12-07。在 `D:\codexProjects\editorx` 的本地分支 `codex/v0562-todox-java` 继续开发。开始前运行 `git status --short --branch` 和 `git log -5 --oneline`。本分支已合入 GitHub 主分支 `74776a2`，版本常量为 `0.56.3`。代码合并提交为 `0ed9e84`，原生测试配套提交为 `0dfdeeb`。

## 分支与发布状态

| 版本 | 状态 |
| --- | --- |
| GitHub 稳定版 `v0.56.3` | 发布提交 `2ed817b`。包含新版 macOS 磨砂与布局透明度。主分支后续增加 AppKit 透明度回归。 |
| GitHub 测试版 `test-20261207-c21bc0ad` | 早期测试包，包含 AI 外部工具、鼠标前进后退、内置 TodoX 默认开启、Java 项目切换复用索引，以及当时的 Mac 磨砂实现。两个 Mac 和两个 Windows 任务均通过。 |
| 当前本地开发 | 以 `v0.56.3` 的磨砂实现、Viva 补丁及测试为基线，保留前述本地功能以及英文设置文件和 Windows HTML 测试修正。项目搜索结果多标签、CNB 下载回退与先前 HTML 修复已在上游基线中。 |

[GitHub 稳定版](https://github.com/Yuands9/editorx/releases/tag/v0.56.3) · [早期测试包](https://github.com/Yuands9/editorx/releases/tag/test-20261207-c21bc0ad) · [早期测试包构建记录](https://github.com/Yuands9/editorx/actions/runs/47763734006)

## 代码和验证入口

| 模块 | 入口 |
| --- | --- |
| Mac 磨砂、面板布局和 HTML | `internal/editor/workbench_style.go`、`view.go`、`html_preview.go`、`document_preview.go`。检查 Viva 源码与 `patches/viva-macos-backdrop.patch` 一致，再跑原生场景。 |
| AI 外部工具（MCP） | `internal/editor/mcp_config.go`、`mcp_settings_view.go`、`mcp_ai.go`、`mcp_view.go` 和 `internal/mcp`。设置入口为「设置 → AI → 外部工具」，接受任务中的调用前有确认。 |
| 鼠标侧键和 Java 项目切换 | `internal/editor/editor_navigation.go`、`ide_java_index_view.go` 和 `project_file_catalog.go`。 |
| 项目搜索、更新与 TodoX | `internal/editor/ide_project_content_search.go`、`update.go`、`application_settings.go` 和 `todox_desktop.go`。 |

Windows 构建使用 `.\dev.ps1 -Action build -PublicRelease`，全量测试使用 `.\dev.ps1 -Action test -PublicRelease`。当前 Windows 本地试用包位于 `dist/EditorX.exe`，产品版本为 `0.56.3`。运行原生验证时使用独立数据目录。Mac 构建和实机步骤见 [macOS 说明](macos.md)和 [Mac 实机验收](test-cases.md#mac-实机验收)。

## 已验证和待复测

- 当前开发合并已在 Windows 重新构建。打包的 EXE 打开了中文路径的 JSON。原生 WebView2 验证了 HTML 在窗口可见、相对资源、未保存刷新、滚动位置和回收恢复。MCP、鼠标侧键、TodoX、Java 切换及 CNB 源的专项回归通过。Windows 全量公开版用例及 Viva 的组件和 Windows 平台用例通过。
- 上游首轮 Mac 测试使用旧透明度曲线断言。更新后 Intel 原生 AppKit 与 HTML 用例通过，Apple Silicon 任务被取消。当前合并提交仍需在两种 Mac 架构上复测，侧栏实际透色以实机截图为准。 [首轮 AppKit 日志](https://github.com/Yuands9/editorx/actions/runs/47786713034/job/146518614729) · [更新后构建](https://github.com/Yuands9/editorx/actions/runs/47787925621)

## 后续开发

1. 优先核对当前代码对应的 Mac 实机磨砂。用同背景、同位置对比 0%、50%、100%，记录项目栏实际透色、亮暗主题、窗口失焦和退出全屏后的表现。
2. 用同一份带相对 CSS、JS 和图片的 HTML 检查分屏、预览、未保存刷新和切回。再抽查 Markdown、PDF、XLSX、图片和文本。若遇到回归，保留脱敏截图、日志和最小样例。
3. 开始用户指定的新功能前，先读 [设计说明](design.md)与 [测试用例](test-cases.md)对应章节。按变更范围复测。准备下一次发布时，用当前提交验证 Windows x64/ARM64 与 Mac Apple Silicon/Intel，再另行更新发布页。

## 本地资料

只使用 D 盘的上述开发工作树。已清理 72 项旧缓存、临时包和重复测试二进制，释放约 5.56 GiB。三个旧试用配置已归档到 `.dev/migration-20261207/dist-preview-profiles`。当前应用数据 `dist/data`、Go 工具链、Git 迁移记录和当时的验证日志仍可用于恢复和追溯。独立测试仓库 `editorx-git-test` 有本地改动，继续作为测试资料保留。
