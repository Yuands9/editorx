<div align="center">
  <picture>
    <source media="(prefers-color-scheme: light)" srcset="internal/editor/assets/icon-light.png">
    <img src="internal/editor/assets/icon.png" width="64" height="64" alt="EditorX 图标">
  </picture>
  <h1>EditorX</h1>
  <p>面向代码、配置、日志和文档的桌面编辑器与轻量 IDE</p>
  <p>简体中文 · <a href="README.en.md">English</a></p>
  <p><a href="#下载与安装"><strong>下载与安装</strong></a></p>
  <p><a href="https://github.com/Yuands9/editorx">GitHub</a> · <a href="https://cnb.cool/yuands9/editorx/-/releases">CNB 镜像下载</a> · <a href="https://github.com/Yuands9/editorx/releases">版本记录</a></p>
</div>

![EditorX 当前版的 Markdown 分屏编辑、预览与大纲](docs/images/editorx.png)

## 下载与安装

| 系统 | 精简 EXE | 完整 ZIP |
| --- | --- | --- |
| Windows 10/11 · Intel 或 AMD（x64） | [下载 EXE](https://github.com/Yuands9/editorx/releases/latest/download/EditorX.exe) | [下载离线 ZIP](https://github.com/Yuands9/editorx/releases/latest/download/EditorX-windows-x64.zip) |
| Windows 11 · ARM64 | [下载 EXE](https://github.com/Yuands9/editorx/releases/latest/download/EditorX-arm64.exe) | [下载离线 ZIP](https://github.com/Yuands9/editorx/releases/latest/download/EditorX-windows-arm64.zip) |
| macOS 13 及以上 · Apple 芯片 | — | [下载 Apple 芯片版](https://github.com/Yuands9/editorx/releases/latest/download/EditorX-macos-arm64.zip) |
| macOS 13 及以上 · Intel | — | [下载 Intel 版](https://github.com/Yuands9/editorx/releases/latest/download/EditorX-macos-amd64.zip) |

- **Windows 精简 EXE**直接运行。首次使用 Excalidraw 白板、Excel 编辑、PDF 预览或 Markdown 导出 PDF 时，分别提示下载安装所需组件，安装后可离线使用。
- **Windows 完整 ZIP**包含白板及其中文字体和全部文档组件。完整解压，并保留 EXE 同目录的 `document-components` 文件夹。白板、HTML、PDF 和 Excel 使用已安装的 Microsoft Edge WebView2。ARM64 上的可选离线 OCR 和翻译组件使用 Windows 的 x64 模拟。
- **macOS**解压对应芯片的 ZIP，将 `EditorX.app` 拖入「应用程序」。Excel、PDF 和中文导出字体随应用提供，预览使用系统 WKWebView。发布包使用 ad-hoc 签名。 [macOS 安装说明](docs/macos.md)

Windows 的「设置 → 系统 → 关于」会显示系统类型。 [GitHub 发布记录](https://github.com/Yuands9/editorx/releases) · [CNB 镜像发布页](https://cnb.cool/yuands9/editorx/-/releases)

<details>
<summary>首次下载组件的界面</summary>

![Markdown 导出中文 PDF 前的字体组件下载提示](docs/images/document-component.png)

</details>

## 开始使用

把文件或文件夹拖进窗口即可打开。Windows 用 Ctrl+O 打开文件、Ctrl+Shift+O 添加项目、Ctrl+P 快速打开文件、Ctrl+Shift+P 打开命令面板。macOS 的常用组合键使用 ⌘。顶栏「IDE」可打开独立的项目开发窗口。

「设置 → 外观 → 界面语言」可在简体中文和英文之间切换。「设置 → 更新」可手动检查版本，并选择 GitHub 或 CNB 下载源。

## 外观

在「设置 → 外观」可为编辑器和 IDE 选择磨砂玻璃、高对比网格、悬浮面板、极简无边框或经典方角布局。整窗配色提供星夜蓝、松林绿、暖砂白和薄雾紫，可分别设置深浅模式、强调色、本地背景图片及其透明度。Windows 和 macOS 均可调节标题栏、窗口边缘、面板间隙和状态栏的透明度。

![EditorX 外观设置中的悬浮面板布局与薄雾紫配色](docs/images/appearance.png)

## 编辑与文档

- 多标签、标签分组、多窗口和分屏编辑。可设置标签换行显示和最大打开数量，项目树支持拖拽移动文件与文件夹。
- 多光标、列选择、空选区复制整行、注释、折叠、函数与文档词补全。提供 EditorX、VS Code、IntelliJ IDEA、PyCharm、Notepad++、Sublime Text 和 EditPlus 快捷键预设，支持搜索和自定义。
- Alt+Shift+U 轮换大小写与命名格式，Alt+Shift+R 重命名项目文件或文件夹，Alt+Shift+D 插入包含时分秒的当前时间。文档工具还提供四则运算、日期和时间戳转换。
- 当前文件、选区、已打开文件及项目目录查找替换，支持正则、多行、结果预览和撤销。大文本支持分页浏览、完整编辑、全文查找和保存，运行中的日志可以跟随追加。
- JSON 格式化、压缩、键排序、转换和双栏对比。Markdown 支持分屏编辑预览、点击预览表格进入编辑、大纲、同步滚动、Obsidian 风格的标题链接与 Mermaid 图表，可导出 HTML、DOCX 和含中文字体的 PDF。
- 预览 HTML、PDF、XMind 和图片，编辑 CSV、TSV 与 Excel 工作簿。文本预览支持鼠标选择和复制，后台预览闲置后按需回收。
- 本地历史、文本差异与逐块合并、模板、宏、自定义本机工具，以及可选的 AI 翻译、离线中英翻译和图片文字识别。

[完整功能与当前范围](docs/features.md) · [使用指南和快捷键](docs/usage.md)

## EditorX IDE

IDE 提供多项目工作区、项目树、Git、终端、问题列表、测试结果、构建和调试面板。支持 Maven、Gradle 和 Go 构建任务，以及按项目保存的运行配置。

Git 视图汇总当前项目的仓库，提交前可审阅改动。提交、切分支和刷新时会按需更新相关仓库。

Java 通过原生源码索引提供补全、定义与实现跳转、查找引用、文件结构、Spring 接口查询和 MyBatis 双向导航。Ctrl+单击方法、字段或局部变量可跳到定义，再次 Ctrl+单击目标名称可返回调用处。直接打开 Service 文件时，Ctrl+单击方法声明可查找调用方，多处调用会列出候选。编辑与源码导航按需建立索引，显式构建和调试使用项目的 JDK。

Python 支持项目虚拟环境、Pyright 补全和导航、debugpy 断点与单步，以及脚本、模块、pytest 和 unittest 运行。前端项目可使用项目安装的 ESLint 与 Prettier。Git 支持文件和差异块暂存、提交、分支、贮藏、冲突处理、独立提交记录窗口，以及 AI 生成提交说明。

[IDE 使用说明](docs/usage.md#快速打开命令与快捷键预设)

## AI 助手与 Harness

在「设置 → AI」添加 API 服务或已登录的本机 CLI，再在对话输入框中选择模型、思考水平和附件。支持 OpenAI、Claude、Gemini、DeepSeek、通义千问等服务，也可配置兼容 API。自定义 Chat Completions 接口可填写基址或完整请求地址，支持本机及内网 HTTP 服务，并可设置模型上下文窗口。

新版 AI 页面提供 Ask 和 Agent 模式。Ask 用于问答、解释、摘要和审阅。新对话默认使用「Agent · 自动」，根据指令选择回答、修改文件、新建草稿或创建项目，也可手动指定任务。

Harness 任务循环根据任务需要列出、搜索和分页读取所附文件或文件夹，显示查阅进度并支持停止。文件较多时按需读取，上下文按模型配置控制。当前文件的小改动和新草稿通过校验后可直接应用并撤销，已有文件的多文件修改或较大改动进入差异审阅。应用修改前会核对原文，避免覆盖请求期间的新编辑。

「Agent · 创建项目」可根据需求生成包含多个文件的新项目。说明保存位置或附加一个目标文件夹后，助手规划文件清单、逐一生成并校验文本，将全部文件写入新目录；同名项目不会被覆盖。完成后可点击「打开项目」，或继续在对话中修改。生成过程不自动安装依赖、构建或运行项目。

任务循环、附件读取、结果校验、应用审批和新版页面均随源码提供。实现与验证说明见 [AI 助手的任务循环](docs/design.md#ai-助手的任务循环)。

## 密码本与 TodoX

密码本提供本地加密、主密码、闲置锁定、分组、收藏、搜索、文本与 Markdown 表格识别、重复导入处理、密码生成和本地密码体检。支持批量删除、最近删除与恢复、单条彻底删除、密码历史和加密备份。复制的敏感内容按设置自动从剪贴板清理。

在「设置 → 其他」启用「TodoX（内置版）」，可在 EditorX 或 IDE 管理待办。编辑区右键可创建关联待办，从任务详情跳回文件行。可以用拼音或首字母搜索待办，右键桌面浮球打开快捷菜单，为任务设置彩色分类、交付日期、多条提醒和专注计时。在待办设置中可以管理分类和进行中阶段、查看存储占用、压缩数据库。

内置版使用 EditorX 数据目录下的 `todox-embedded`，独立版在系统应用数据目录中单独保存。升级后首次打开内置版时会复制原来共用的待办，此后两个版本可独立运行。两边可互相导入导出的 TodoX ZIP 备份，导入会替换当前版本的待办和设置，并自动保留导入前的备份。

## 从源码构建

在 Windows 上可以构建 x64 和 ARM64 版本。准备 Go 1.26、PowerShell 7、Node.js 22.13 或更新版本及 npm。使用 GitHub 获取源码，在仓库根目录执行以下命令。

```powershell
git clone https://github.com/Yuands9/editorx.git
cd editorx
.\dev.ps1 -Action build -PublicRelease
.\dev.ps1 -Action test -PublicRelease
```

也可从 CNB 获取同一仓库。

```powershell
git clone https://cnb.cool/yuands9/editorx.git
```

默认构建本机架构。使用 `-Architecture amd64` 或 `-Architecture arm64` 可指定架构。公开构建在 `dist` 生成精简 EXE、完整离线 ZIP 和三个 `EditorX-component-*.zip`。发布精简版时应将这三个组件作为同一版本的 GitHub Release 附件上传。构建使用固定的 Go 依赖和前端锁文件，首次准备前端依赖需要访问 npm 源。Git、JDK、Maven、Gradle、Python 等工具按所用功能安装。

## 在 macOS 上构建

安装 Go 1.26、Xcode Command Line Tools、Python 3、Node.js 22.13 或更新版本以及 npm，在仓库根目录执行以下命令。

```sh
./dev-macos.sh test
./dev-macos.sh build     # 构建本机架构
./dev-macos.sh release   # 分别打包 Apple 芯片版和 Intel 版
```

发布包为 `dist/EditorX-macos-arm64.zip` 和 `dist/EditorX-macos-amd64.zip`，应用使用本地 ad-hoc 签名，未经 Apple 公证。详见 [macOS 使用和验证说明](docs/macos.md)。

| 目录 | 内容 |
| --- | --- |
| `cmd/editorx` | 应用入口 |
| `internal/editor` | 编辑器、IDE、AI 页面与任务循环、文档处理及测试 |
| `internal/todox` | 内置待办和桌面浮球 |
| `office-ui` | Excel、PDF 等内嵌页面的源文件与 npm 锁文件 |
| `vendor`、`patches` | 固定的 Go 依赖及 Viva 修改记录 |
| `tools`、`docs`、`examples` | 构建和验证工具、设计与使用说明、示例 |

## 技术栈与许可

| 层级 | 技术 | 用途 |
| --- | --- | --- |
| 桌面界面 | Go 1.26、Viva v0.6.6 | 原生窗口、菜单、编辑区、焦点与输入法、Markdown 渲染和差异视图 |
| 文本与图像 | Go 标准库、golang.org/x/text、golang.org/x/image | 结构化数据、编码转换和图像解码 |
| 文档预览与编辑 | WebView2 / WKWebView、Univer、Excelize、PDF.js | 内嵌 HTML、Excel 编辑与保存、PDF 阅读 |
| 项目工具 | Git、Windows ConPTY / macOS PTY、系统 shell、xterm.js | 版本控制和本地终端 |
| 可选离线组件 | 嵌入式 Python、Argos 模型、CTranslate2、Tesseract / Apple Vision | 按需安装的离线翻译和图片文字识别 |
| 构建 | PowerShell 7 / Bash、Node.js、npm、esbuild | 生成前端资源，打包 Windows EXE 和 macOS 通用应用 |

EditorX 采用 Apache-2.0 许可证。Viva 是 Go 原生桌面应用框架，仓库固定其版本并保留本地补丁。待办数据层和浮球来自 TodoX v0.2.24，发布目录包含相关依赖许可。[Viva 项目](https://github.com/vivaui/viva) · [Viva 补丁](patches) · [第三方组件与发布说明](docs/design.md#发布范围)

[使用指南](docs/usage.md) · [功能清单](docs/features.md) · [测试用例](docs/test-cases.md) · [问题反馈](https://github.com/Yuands9/editorx/issues) · [许可证](LICENSE)
