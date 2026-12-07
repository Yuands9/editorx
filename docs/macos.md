# macOS 版 EditorX

双击 `dist/EditorX.app` 启动，也可以将它拖入“应用程序”。Finder 的“打开方式”、拖入文件和从终端打开文件均可使用。正在运行的实例会接收后来打开的文档。

## 构建与运行

Mac 发布包支持 macOS 13 及更新版本。Apple 芯片下载 arm64，Intel 芯片下载 amd64。构建需要 Go 1.26、Xcode Command Line Tools、Python 3、Node.js 22.13 或更新版本及 npm。运行打包好的编辑器无需安装这些开发工具。

```sh
./dev-macos.sh test
./dev-macos.sh build
./dev-macos.sh release
open dist/EditorX.app
```

`build` 生成本机架构应用。`release` 分别生成 `dist/EditorX-macos-arm64.zip` 和 `dist/EditorX-macos-amd64.zip`。可在命令后指定 `arm64` 或 `amd64` 来构建对应的发布包。应用使用 ad-hoc 签名。

## 日常使用与平台差异

| 功能 | Mac 上的行为 |
| --- | --- |
| 窗口外观 | 在「设置 → 外观」开启「半透明窗口边框」，滑块 0% 为实色，100% 显示完整的原生效果。选择「界面布局 → 磨砂玻璃」后，项目栏和工具栏也可透出背景。系统开启「辅助功能 → 显示 → 减少透明度」时回退为实色。实际验收见 [Mac 实机验收](test-cases.md#mac-实机验收)。 |
| 编辑、搜索与项目 | 沿用多标签、分屏、多光标、目录查找替换、编码转换、大文件分页、日志跟随、宏、模板、本地历史和 JSON 工具。⌘S 保存、⌘P 快速打开、⌘⇧P 命令面板。Option 加左右方向键逐词移动。 |
| 文件保存 | 普通文件保存时保留 Finder 标签、资源分支、访问控制列表、所有者、属组和读写执行权限。遇到多个硬链接时，请用“另存为”生成独立文件，以便其他链接继续指向原文件。 |
| HTML、Excel、PDF | 内嵌页面使用 macOS 的 WKWebView。HTML 支持未保存修改和相对资源。Excel 沿用 Univer、Excelize，PDF 沿用 PDF.js。Word 文档可用系统关联应用打开。 |
| 终端、Git 与 IDE | 使用原生伪终端、用户的 shell 及本机 Git。Java、Maven/Gradle、Python、前端语言服务及浏览器调试沿用项目配置，启动这些任务需要相应工具。原来写死了 PowerShell 或 Windows 路径的自定义命令，需要改用 Mac 路径或安装对应命令。 |
| TodoX | 内置工作台、任务与备份使用系统 SQLite，浮球使用 macOS 窗口。可打开单独安装的 TodoX.app。独立版可从 TodoX 的发布页获取。 |
| OCR 与翻译 | 中英文图片文字识别使用本机 Apple Vision。离线整句翻译沿用原来的中英模型，组件按需安装，可在编辑器中移除。Mac 的推理组件需要同架构 CPython 3.9；本次测试使用 Ventura Command Line Tools 自带的 3.9。API 翻译和词库也可单独使用。 |
| 凭据 | Mac 使用登录钥匙串保护本机封装密钥。Windows DPAPI 绑定原 Windows 用户，迁移时需要在 Mac 重新配置服务商密钥。本机密码本继续支持主密码和闲置锁定。 |
| 文档加密 | 对有资源分支的文件，先把正文另存为独立文本文件，再加密新文件。原文件的资源分支仍由原应用管理。 |
| 更新 | 可检查新版、查看更新说明并打开发布页。Mac 安装包目前需要手动替换。仓库配置的 GitHub 和 CNB Windows 附件不能安装到 Mac。 |

## 数据位置与资源实测

默认用户数据位于 `~/Library/Application Support/EditorX/data`。其中保存设置、草稿、会话、历史、待办和用户主动下载的组件。可在应用设置中选择迁移位置，或用 `VIVA_EDITOR_DATA_DIR` 指定独立数据目录。Office 和 HTML 使用非持久化 WebKit 数据存储。构建缓存位于源码目录的 `.dev` 和 `office-ui/node_modules`，不随应用包安装。

首次启动时，如果系统不允许创建尚不存在的默认数据目录，EditorX 会使用当前账号的 `~/.local/share/EditorX/data`。应用设置会显示实际路径。已有数据目录不可写时，启动提示会显示需要检查的路径。

### v0.50.0 Mac 移植时的历史测量

以下记录来自 macOS 13.5 Apple Silicon，测试使用独立数据目录。RSS 表示主进程驻留内存，physical footprint 表示系统核算给该进程的物理内存，两者不直接相加。网页渲染进程单独计量。

| 测试 | 本机结果 |
| --- | --- |
| 带 Word 的本机构建 | 应用包约 41 MiB。首次启动主进程 RSS 64 MiB，依次打开 Markdown、JSON、HTML、DOCX、XLSX 后采样 92–130 MiB。 |
| Word 编辑的进程总占用 | 另一次经 Launch Services 启动的测试中，单个文本标签合计约 132 MiB。打开示例 DOCX 10 秒后，主进程 footprint 约 108 MiB、WebKit 内容进程 199 MiB、WebKit 网络进程 29 MiB、归属该实例的 Metal 辅助进程约 17 MiB，合计约 353 MiB。 |
| 退出与恢复 | 五份文档连续三次正常退出并恢复。隔离目录均为 112,976 字节，后两次恢复主进程 RSS 分别为 93 和 96 MiB。 |
| 最终包复查 | 同时打开 Markdown、JSON、HTML、XLSX、DOCX，连续三轮启动并正常退出。每轮都保留全部五个文档，原文件校验值一致，单实例套接字均已释放。三轮主进程 RSS 分别约为 106、100、102 MiB，隔离数据目录每轮均为 105,290 字节。 |
| 128 MiB 文本日志 | 分页打开的主进程 RSS 约 50–58 MiB。退出后测试数据 1,560 字节，含设置与会话。 |
| 反复切换 HTML 预览 | 20 个各约 6.4 万字符的 HTML 文档循环三次，每个引用本地脚本。第 10／20／40／50／60 轮主进程 physical footprint 分别为 126／133／137／139／139 MiB，静置后为 137 MiB。关闭后存活 WKWebView 为 0，数据目录约 199 KiB。 |
| 原生窗口和浮球 | 独立预览窗口开关 15 轮、浮球开关 192 轮，最终均未检测到残留窗口或视图。 |
| Apple leaks 抽查 | 日志测试报告一个 32 字节 OS_xpc_date，独立浮球测试报告一个 48 字节的同类对象。后者分配栈位于 Go 运行时启动阶段。此结果描述上述负载与轮次。 |

公开配置和本地 Word 配置的最终回归各有 825 项通过、29 项按条件跳过。两种配置均通过 Go 静态检查。另行启用的双语 OCR、离线翻译安装与卸载用例也已通过。

已用真实 WKWebView 加载 PDF、验证 Excel 单元格修改，并将编辑后的 DOCX 导出后解包核对正文。还实测了 Finder 冷启动与向已运行实例打开多份文档、系统中英文 OCR、英译中安装和卸载、Git 工作流，以及终端和后台子进程退出。真实账户的云端 AI、JDK/JDT LS、Pyright/debugpy 与依赖特定浏览器或项目的调试链路，需要各自的账号、SDK 或项目环境。

复查还覆盖了 Finder 与命令行同时启动、退出确认期间的文档转交、Finder 标签与共享权限保留，以及加密后清除同一文件在其他路径下的会话和本地历史。在默认卷和区分大小写的 HFSX 卷上验证了 Java 索引。通过 IDE 菜单实际运行了 Python 脚本、模块、unittest 和 npm 项目脚本，并验证停止任务和错误位置跳转。
