# EditorX 开发交接

后续开发使用本地工作树 `D:\codexProjects\editorx`。先查看 `git status --short --branch` 和 `git log -5 --oneline`，从当前磁盘内容继续。交接时的分支为 `codex/v0562-todox-java`，本轮版本为 `v0.56.16`，上一版为 `v0.56.15`。

## 最近交付

- v0.56.16 加强 Git 更新、提交及远程操作的范围核对。变基更新只改变当前分支，按地址重试保留已审阅的提交，仓库的相对推送地址按本地路径解析。此版本也包含 v0.56.15 后的恢复中心、标签管理、Markdown 图片及搜索改进。

- v0.56.15 本地 Git Guard 测试版在更新前检查忽略文件和重放路径，按获取映射解析远程分支。按文件、暂存区、按行提交和历史追加共用提交内容核对。批量推送失败后保留原截止提交并按地址重试。回归入口见 [Git 测试用例](test-cases.md#git-审阅与编辑深度回归) 的 `TestGitGuard` 系列，未升版本或发布。

- v0.56.15 本地 Git Scope 测试版强化按行提交钩子检查、CRLF、真实远程分支核对、按地址重试、Hard 重名保护和历史追加恢复。回归入口见 [Git 测试用例](test-cases.md#git-审阅与编辑深度回归) 的 `TestGitScope` 系列。未升版本或发布。

- Git 本地测试版进一步保护重放期间的忽略文件、Windows 大小写冲突和独立暂存版本。按行预览改为临时索引双栏对照。截止提交比较、变基后重选、提交记录刷新、按推送地址复核和仅推标签均有独立验证。补充回归在 `git_worktree_safety_test.go` 和 `git_push_destinations_test.go`，功能说明见 [Git 使用说明](usage.md#从提交到推送)。

- Git 安全修订版支持在按行提交前分别核对提交结果和工作区剩余改动。重置前复查忽略路径，追加改动时保留其他独立提交。推送重试保留截止点，截止点失效时需要重新选择。拉取前复核获取地址，批量更新的临时选择与默认设置分开。相关回归见 `internal/editor/git_safety_test.go`。

- v0.56.15 本地 Git 试用版整合更新结果、提交后推送、推送失败处理、按行提交与任务选区、提交检查、历史整理、独立搁置、批量推送、仓库管理和 GitHub／CNB 协作。入口见 [Git 使用说明](usage.md#git-差异历史与冲突)。测试使用隔离 Git 仓库和模拟托管接口，无需真实账号或发布密钥。

- 恢复中心修复选择导出目标后崩溃，正文和 ZIP 共用原文件与恢复目录保护，压缩正文通过完整性检查后才归入可用。标签管理器的批量关闭范围变化后需要重新确认。

- 工作区与恢复中心试用版完善了标签多选和分组、工作区检索和维护、双文件分屏、移走文件时的打开提示、恢复正文另存及异常记录筛选。生产版本号保持 v0.56.15。

- v0.56.15 后的本地试用版加入 Markdown 跨目录另存的图片复制确认、搜索结果收起暂停刷新、损坏恢复索引隔离清理、最近记录同名区分和标签管理。工作区快照只保存路径和布局，在新窗口打开。恢复记录可打开草稿副本或做对比。`--skip-session` 使用独立数据子目录保留原会话。

- `v0.56.15` 保留唯一草稿和健康标签布局，异常恢复记录可从存储管理导出。搜索面板和查询框分开维护位置，预览关闭循环后替换停在末尾。长文文末输入复用追加缓冲区，Windows 预览正文中间的连续输入可共享 48 毫秒内的快照，保存时立即读取最新正文。按之前顺序应用补丁后再依次应用 `patches/viva-typing-search-memory.patch` 和 `patches/viva-markdown-input-batches.patch`。

- 新一轮本地测试版按标签恢复损坏的会话正文。未命名草稿使用持久标识，无法确认归属时保留恢复提示。预览、源码搜索可跨过一万处高亮上限，预览外的单次替换需先定位。大文档普通输入复用文字映射并合并查找刷新。白板字体从校验过的本地组件按需读取，离线包保留完整字体。复用前面的三个 Viva 补丁后，再应用 `patches/viva-search-paging.patch`。
- 本地测试版支持在已解析的 Markdown 预览全文中查找、替换和定位。超出 12 万排版行的匹配与标题可定位到源码。会话和后台标签按正文锚点恢复。新增段落拆分、标题下空行和长文缩短后的缓存回收优化。Viva 补丁依次为 `viva-markdown-interior-blank-lines.patch`、`viva-markdown-preview-performance.patch` 和 `viva-markdown-long-search.patch`。
- 已打开文件列表定位到当前标签，可检索长草稿首行。窄窗口分屏临时收起空项目栏，大纲使用弹出层。多窗口共享已验证的只读组件，Windows 安装标记记录自带组件，存储管理支持识别覆盖安装残留。标记缺少清单时不提供安装目录清理。
- 64 至不足 256 KiB 的独立正文使用索引版本 3。回退正式版或此前测试版前，请先另存草稿并备份完整数据目录。v0.56.14 正式版不支持版本 3，前一测试版不支持不足 128 KiB 的独立正文。新版本按平台独立验证和发布，流程见设计说明。

- `v0.56.14` 加入已打开文件检索、Windows 单次管理员保存、粘贴 Markdown 确认。优化大文本分屏、会话快照、历史容量与组件存储。主记录丢失时尝试备份，缺失的保存基线仅用校验一致的原文件补回。旧版不支持含独立正文的版本 2 会话，降级前需保存草稿并备份完整数据目录。
- [四平台验证](https://github.com/Yuands9/editorx/actions/runs/51776508584)与[双站发布](https://github.com/Yuands9/editorx/actions/runs/51783920446)均已通过。[GitHub](https://github.com/Yuands9/editorx/releases/tag/v0.56.14) · [CNB](https://cnb.cool/yuands9/editorx/-/releases/tag/v0.56.14)。两站各有 10 个主版本附件和 12 个组件。使用 v0.56.12 与 v0.56.13 的 Windows x64 和 ARM64 主程序验证四个增量包，重建结果与完整 EXE 逐字节一致。正式安装包 `dist\EditorX-0.56.14-Setup-x64.exe` 已通过摘要、解包和隔离桌面启动及会话恢复测试。临时授权已清理。
- 本地回归和测试包验证记录在 `.dev\release-0.56.14`。管理员保存使用模拟授权、隔离文件和实际替换操作验证，未在真实 UAC 窗口或系统 hosts 文件上操作。

## 上一版交付

- `v0.56.13` 加入 Markdown 图片保存位置提示、复制并更改引用和图片资产回收确认，优化大文档分屏输入、会话布局保存、组件存储和后台预览内存，调整首页与下拉框。Windows x64 正式主程序从 46.13 MiB 减至 39.66 MiB。[专项回归](test-cases.md#markdown-图片与资源专项回归)
- [四平台构建](https://github.com/Yuands9/editorx/actions/runs/51763624168)和[双站发布核对](https://github.com/Yuands9/editorx/actions/runs/51766044420)通过。[GitHub](https://github.com/Yuands9/editorx/releases/tag/v0.56.13) 和 [CNB](https://cnb.cool/yuands9/editorx/-/releases/tag/v0.56.13) 各有 10 个主版本附件，另有 12 个按需组件（[GitHub 组件](https://github.com/Yuands9/editorx/releases/tag/components-v0.56.13) · [CNB 组件](https://cnb.cool/yuands9/editorx/-/releases/tag/components-v0.56.13)）。从 `v0.56.11`、`v0.56.12` 升级到本版的 Windows x64 和 ARM64 增量包均已核对，重建结果与完整 EXE 逐字节一致。
- 从正式发布页下载并验过的 Windows x64 安装包为 `dist\EditorX-0.56.13-Setup-x64.exe`。公开附件、差分重建和本机启动核验记录分别保存在 `.dev\release-0.56.13` 下的 `public-verification.json`、`delta-verification.log` 和 `package-verification.json`。临时发布授权已清理。

## v0.56.12 交付

- `v0.56.12` 包含 Markdown 编辑和表格的连续改进。编辑预览中点击单元格、或悬停后点击左上角的六点按钮，都会弹出贴近表格的工具栏。单元格编辑与整表选中各有对应状态，弹出工具栏时正文保持原位置。表格支持拖拽调整列宽和行高、自适应宽度、标题行列和配色。[表格设计](design.md#markdown-表格编辑) · [表格回归](test-cases.md#markdown-表格专项回归)
- Windows x64、Windows ARM64、macOS Apple 芯片和 Intel 构建均已通过验证。每站主版本有 10 个附件，包括两种 Windows 架构各自的安装包、完整更新 EXE、从 `v0.56.10` 与 `v0.56.11` 升级的增量包，以及两个 macOS ZIP。按需组件每站 12 个，发布在独立标签上。[GitHub](https://github.com/Yuands9/editorx/releases/tag/v0.56.12) · [CNB](https://cnb.cool/yuands9/editorx/-/releases/tag/v0.56.12) · [四平台构建](https://github.com/Yuands9/editorx/actions/runs/51744246698) · [双站发布核对](https://github.com/Yuands9/editorx/actions/runs/51747294274)
- 用户验收过的 Windows x64 表格试用包保存在 `dist\EditorX-0.56.11-Floating-Table-Toolbar-Test-Setup-x64-20261225.exe`。它生成于正式版升版本号之前。当前正式安装包使用上方发布页的 `EditorX-Setup-x64.exe`。
- 本地附有发布核对记录 `.dev\release-0.56.12\public-verification.json`。组件主页见 [GitHub 组件](https://github.com/Yuands9/editorx/releases/tag/components-v0.56.12) 和 [CNB 组件](https://cnb.cool/yuands9/editorx/-/releases/tag/components-v0.56.12)。

## 开发入口

| 范围 | 当前实现 |
| --- | --- |
| Markdown 编辑和表格 | `internal/editor/markdown.go`、`markdown_block_controls.go` 和同目录的 `markdown_table_*.go`。Viva 的表格几何和布局元数据在 `vendor/github.com/vivaui/viva/components/markdown_table.go` 与 `markdown/table_layout.go`。 |
| Markdown 导出 | `internal/editor/markdown_export.go` 捕获源缓冲，`internal/markdownoutput` 按 HTML、PDF、DOCX 生成。 |
| 本地构建与交付 | `dev.ps1` 初始化环境、构建主程序和 Windows 安装包，`tools/dev-env.ps1` 管理本地 Go 环境。每个功能完成后按 [Windows x64 测试包](design.md#windows-x64-测试包) 构建并发送绝对路径。 |
| 正式发布 | 见[按平台发布](design.md#按平台发布)。在默认分支手动启动 `Desktop release verification`，设置 `publish=true` 和发布说明，各平台验证通过后独立同步 GitHub 与 CNB。失败平台在原提交上重试。旧版 `.dev` 中等待四个平台全部完成的脚本不再适用。 |

## 本地环境

- 便携 Go、Go 和 npm 缓存、NSIS、前端依赖与生成资源都供现有构建流程使用。开发过程、样例与冒烟日志写入 `.dev`，交付给用户的测试安装包写入 `dist`。
- `EditorX.lnk` 指向 `dist\EditorX.exe`，这个入口及 `dist\data` 用于保留现有本地会话。测试当前代码使用新构建的安装包和独立配置；用户的正式安装与应用数据按 [数据位置与跨电脑迁移](design.md#数据位置与跨电脑迁移) 管理。
- 清理前的旧试用包和已退役的构建副本已移到 `D:\codexProjects\editorx-archive-20261225`。归档内的 `moved-paths.txt` 记录了 179 个相对路径，恢复时可按路径定位。清理后运行了 27 项公开版专项回归，全部通过。本地报告位于 `.dev\handoff-v0.56.12-regression.jsonl`。
- 开始新功能前读取项目 [开发约定](../AGENTS.md)、[设计说明](design.md) 和 [测试用例](test-cases.md) 的相关章节。用户确认功能验收后，再按其要求安排正式发布。
