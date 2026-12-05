# EditorX 开发交接

更新于 2026-12-04。下一次开发使用 `D:\codexProjects\editorx`，分支 `codex/github-prep`，提交 `14e56ca`。工作树含尚未提交的大文件、Markdown 和 Viva 改动。开始下一项工作前先运行 `git status --short --branch`，再阅读对应差异和项目约定。

Codex 当前已有的 `editorx` 项目入口路径是 `C:\Users\yuand\Documents\ChatGPT\viva-editor`。从该入口继续时，读取、编辑、Git、构建和测试均以 D 盘项目作为工作目录。

## 两份工作树

| 用途 | 路径与版本 |
| --- | --- |
| 后续开发与 Windows 本机试用 | `D:\codexProjects\editorx`。版本常量为 `0.51.1`，本地试用 EXE 包含当前未提交改动。 |
| 最近一次公开发布 | `D:\codexProjects\editorx-v0.52.0` 的 `v0.54.2`，提交 `198d4db371fc2e5a6cf893ebef876db471aa53da`。包含公开版的 Git、终端和密码本等改动。两份工作树已有各自的变更，若需合并，先检查双方差异，再按功能逐项验证。 |

v0.54.2 的六个 Windows 和 macOS 文件已在两个站点核对 SHA-256。GitHub 管理列表里曾有 v0.53.0 草稿，核对最新正式版使用下列发布入口。 [GitHub v0.54.2](https://github.com/Yuands9/editorx/releases/tag/v0.54.2) · [CNB v0.54.2](https://cnb.cool/yuands9/editorx/-/releases/tag/v0.54.2)

## 当前开发入口

| 内容 | 前往 |
| --- | --- |
| 文件打开、编码、索引、保存冲突与内存 | [设计及发布说明](design.md) · [大文件实测](large-files.md)。先看 `internal/editor/large_text_index.go`、`large_edit_source_*.go`、`large_edit_workflow.go` 和 `large_log_follow.go`。 |
| Markdown 图片、表格、Mermaid、HTML/PDF/DOCX | [Markdown 工作流](design.md#markdown-工作流)。从 `internal/editor/markdown.go` 和 `markdown_export.go` 进入，渲染和导出代码在 `internal/markdownoutput`。 |
| 编辑器与 IDE 模式、面板最大化和还原 | `internal/editor/workbench_panel.go`、`settings_modes.go` 和 `view.go`。 |
| 单元、无界面交互与手工验收 | [当前工作树专项回归](test-cases.md#当前工作树专项回归) · [测试用例](test-cases.md)。 |

依赖由 `go.mod` 和 `vendor` 固定。Viva 行为变更同时检查 `patches` 中对应补丁。新功能优先延续各模块的现有状态管理与测试入口。

## 构建和验证

- Windows 专项回归 15 项通过，包含大文件稳定原文和日志轮转、Markdown 表格输入与导出、面板和模式切换。复测命令见[专项回归](test-cases.md#当前工作树专项回归)。
- 从当前工作树运行 `dev.ps1 -Action build -PublicRelease`，用新 EXE 在隔离桌面打开 Markdown 样例并正常退出。本机试用入口是 `D:\codexProjects\editorx\dist\EditorX.exe`，版本 `0.51.1`，大小 48,441,344 字节，SHA-256 为 `39FDA86638109028F252B4243604C84C97C8CD5F3A1C2EF834B3EB489253F8D4`。
- 本轮验证覆盖 Windows 专项和试用包启动。后续准备发布时，在选定的发布工作树执行全量回归和各平台的原生验证。Mac 打包要求和 v0.54.2 的构建工作流在发布工作树中可查。

## 本地清理

已将 23 个旧 EXE/ZIP 移至 Windows 回收站，共 878,804,010 字节。旧 `dist` 中的 v0.32.10 EXE 已替换为当前开发构建。源码与未提交改动、`dist/data`、Go 工具链、缓存和备份保留。执行结果见 `.dev/current-handoff/cleanup-20261204.json`。
