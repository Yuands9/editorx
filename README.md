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

- **Windows 精简 EXE**直接运行。首次使用 Excel 编辑、PDF 预览或 Markdown 导出 PDF 时，分别提示下载安装所需组件，安装后可离线使用。
- **Windows 完整 ZIP**适合离线环境。完整解压，并保留 EXE 同目录的 `document-components` 文件夹。HTML、PDF 和 Excel 使用已安装的 Microsoft Edge WebView2。ARM64 上的可选离线 OCR 和翻译组件使用 Windows 的 x64 模拟。
- **macOS**解压对应芯片的 ZIP，将 `EditorX.app` 拖入「应用程序」。Excel、PDF 和中文导出字体随应用提供，预览使用系统 WKWebView。发布包使用 ad-hoc 签名。 [macOS 安装说明](docs/macos.md)

Windows 的「设置 → 系统 → 关于」会显示系统类型。 [GitHub 发布记录](https://github.com/Yuands9/editorx/releases) · [CNB 镜像发布页](https://cnb.cool/yuands9/editorx/-/releases)

<details>
<summary>首次下载组件的界面</summary>

![Markdown 导出中文 PDF 前的字体组件下载提示](docs/images/document-component.png)

</details>

## 开始使用

把文件或文件夹拖进窗口即可打开。日常改文档、查日志或整理数据，可以直接在编辑器中工作。要浏览多个项目、运行测试或调试程序，点击顶栏的「IDE」打开独立开发窗口。

「设置 → 外观」可切换中英文、选择主题或设置整窗背景图片。Windows 和 macOS 均支持原生磨砂，可同时调节标题栏、窗口边缘、面板间隙和状态栏的透明度。「设置 → 更新」可选择 GitHub 或 CNB 下载源。

## 编辑与文档

| 工作内容 | 可以做什么 |
| --- | --- |
| 文本与代码 | 多标签、分屏、多光标和列选择，支持折叠、补全、正则查找替换、差异对比和逐块合并。可从本地历史找回修改，自定义快捷键、宏和本机工具。 |
| 日志与大文件 | 分页打开大文本，全文查找并跳到匹配位置，编辑后保存。查看运行中的日志时，可跟随新增内容。 |
| JSON 与表格 | 并排查看 JSON 原文和格式化结果，压缩、排序键、转换或比较内容。CSV、TSV 和 Excel 工作簿可直接编辑。 |
| Markdown | 边写边预览，通过大纲跳转标题，编辑表格或绘制 Mermaid 图表。支持同步滚动，可导出 HTML、DOCX 和带中文字体的 PDF。 |
| 文件预览与识别 | 在编辑器里预览本地 HTML、PDF、XMind 和图片，可按需安装图片文字识别或离线中英翻译组件。 |

[完整功能与当前范围](docs/features.md) · [使用指南和快捷键](docs/usage.md)

## EditorX IDE

在一个工作区管理多个项目，切换项目树、文件和运行配置。可以跨文件查找实现、在终端运行命令，并从问题列表、测试结果和构建输出定位到源码。

- **Java** 使用原生源码索引提供补全、定义与实现跳转、引用查找、Spring 接口查询和 MyBatis Java/XML 双向导航。构建和调试使用项目的 JDK，支持 Maven 和 Gradle。
- **Python、Go 与前端** 支持 Python 虚拟环境、Pyright 导航、debugpy 调试、pytest 和 unittest。Go 项目可运行构建任务，前端项目可调用已安装的 ESLint 和 Prettier。
- **Git** 支持多仓库、按文件或差异块暂存、提交前审阅、分支、贮藏和冲突处理。提交历史可在独立窗口查看，也可让 AI 根据改动起草提交说明。

[IDE 工作区与工具窗口](docs/usage.md#editorx-ide-工具窗口与-vs-code-项目)

## AI 助手

在「设置 → AI」连接 API 服务或已登录的本机 CLI。可以附上文件、目录或选区，让助手解释代码、给出审阅意见，或在 Agent 模式下修改文档、创建草稿和多文件项目。支持 OpenAI、Claude、Gemini、DeepSeek、通义千问及兼容接口。

助手按需读取相关文件。当前文档的小改动可应用并撤销，较大或跨文件修改可逐项审阅差异。应用前会核对原文，保护对话期间手动编辑的内容。[AI 助手的任务循环](docs/design.md#ai-助手的任务循环)

## 密码本与 TodoX

- **密码本** 用主密码保护本地加密数据，支持分组、搜索、密码生成、闲置锁定和加密备份。可从文本或 Markdown 表格导入条目，在密码历史和最近删除中找回记录。
- **内置 TodoX** 默认开启。点击编辑器或 IDE 侧栏的 TodoX 即可管理待办，也可从代码行创建任务，之后从任务跳回原文。支持分类、截止日期、提醒、专注计时和 ZIP 备份。在「设置 → 其他」可调整总开关。
- **桌面浮球** 提供待办预览和快捷入口。「设置 → 浮球设置」可单独调整显示、外形、透明度，以及悬停和单击动作。

内置待办保存在 EditorX 数据目录的 `todox-embedded`，独立 TodoX 使用自己的数据目录。两者可通过 TodoX ZIP 备份迁移任务。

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
