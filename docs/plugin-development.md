# EditorX 插件开发与发布

在「插件中心 → 开发者 → 开发指南」可离线查看 API、权限和本地安装步骤，并复制可运行示例。

用 AI Agent 开发时，在指南里点击「保存 AI 开发文档」，把保存的 Markdown 和插件功能需求一起交给 Agent。也可以直接使用仓库中的[插件开发交接文档](../internal/editor/assets/plugin-agent-guide.md)。

使用「插件中心 → 开发者 → 加载插件目录」选择 `plugins/examples/selection-prefix`。确认权限后，选中文本，在插件详情、右键「插件命令」或命令面板运行「为选区添加行前缀」。结果可预览、复制或在新标签中打开。编辑插件后，在「已安装」点「重新加载」。从「插件设置」可以调整示例使用的前缀。

## 插件目录

每个插件有一个 `manifest.json`。`id` 采用 `publisher.plugin` 格式，`editorx.` 保留给内置插件。首版 `apiVersion` 为 1，版本采用三段数字。每个命令声明一份 UTF-8 JavaScript 入口。TypeScript 项目应先打包为单个脚本，在脚本中保留 `run(input)`。

插件只接收当前选区和自己的设置。返回值是预览中显示的字符串。要让用户在预览中确认替换选区，清单需另外声明 `selection.write`。脚本进程提供 JavaScript 内建对象，文件、网络、剪贴板和进程访问由宿主隔离。每次运行有两秒时限，选区和返回值上限各 256 KiB，包大小上限 2 MiB。

在「开发者 → 更多 → 打包插件」选择插件目录。生成的 `.editorx-plugin` 或 ZIP 可通过插件中心顶部的「从文件安装」试用，也可以把单个 `.editorx-plugin` 文件直接拖到插件中心。确认权限后才会安装。开发目录的文件修改在确认重新加载后生效。

在「已安装」可以检查市场插件更新，并筛选「可更新」或「已禁用」的插件。选择更新时，确认窗口展示版本变化及新增权限。

## 扩展来源

在「插件中心 → 扩展来源」默认加载 [Open VSX](https://open-vsx.org/) 的首批 12 个扩展。浏览和搜索结果可以翻页，列表显示图标、发布者和评分，点插件可查看开发者、版本和下载次数。也可切换到 [Boop](https://github.com/IvanMathy/Boop)，查看并安装四个选区处理脚本。Boop 下载按上游提交和校验值固定。插件安装后可以离线使用。

打开 Open VSX 插件详情后，EditorX 检查该版本的 VSIX 并显示可导入内容。检查期间和不兼容时不可安装。如果只找到代码片段，详情和安装确认都会标明只导入片段。选区命令的检查在隔离运行环境中启动扩展并核对命令注册，使用空选区，期间不会调用扩展命令。

在「已安装」可启用 Open VSX 主题的界面配色和 SVG 文件图标。代码片段通过插件命令在光标处插入，保留简单占位符的默认值。每个扩展导入最多 12 条代码片段或选区命令。

功能扩展支持单文件 CommonJS 入口中的选区命令，例如 [Sort Lines](https://open-vsx.org/extension/Tyriar/sort-lines) 的普通升序排序。运行环境在第一次执行命令时单独下载并校验。命令只读取和编辑选区对应的临时文档，修改应用前会显示预览。当前支持命令注册、行和选区读取、编辑及部分设置默认值，完整 VS Code 工作区、终端和调试 API 尚未接入。

Windows 和 macOS 的发布构建会分别生成 `EditorX-component-extension-host-<系统>-<架构>-<校验值>.zip`。从 v0.56.10 起，运行组件与其他按需组件一起发布到 `components-v<版本号>`，程序按内置校验值下载和缓存组件。

## Theia 扩展工作台试用

从 v0.56.11 起，Windows x64 版可以从「插件中心 → 扩展来源 → Open VSX → Theia 扩展工作台（试用）」启动独立窗口。在该窗口打开项目，并通过扩展面板安装 Open VSX 扩展或本地 VSIX。Theia 的扩展、配置和会话保存到 EditorX 数据目录下的 theia/profile。已安装的离线扩展可以断网使用，插件自身需要的语言运行时和网络服务由插件决定。

Windows x64 发布构建通过 `tools/theia-runtime.ps1` 从 Eclipse 获取并校验固定版本，再通过 `dev.ps1` 的 `TheiaRuntimeDirectory` 参数生成组件 ZIP。EXE 记录组件大小和 SHA-256，首次打开时从组件发布页下载。本地试用也可将组件 ZIP 放在 EXE 旁的 document-components 目录。

## 提交市场

在「开发者 → 更多」点击「在 GitHub 提交插件」，提供源码和许可证、候选包或 GitHub Release 链接及 SHA-256。本机打包时可选 ZIP，便于作为 GitHub 附件上传。每个已发布的版本对应固定字节。对已上架插件进行修改时，递增版本后重新提交。

维护者核对候选包和清单、功能、权限及提交记录，审核通过后在默认分支手动运行 `Publish reviewed EditorX plugin`。工作流验证 SHA-256 和包清单，通过 GitHub Releases 保存已审核的包并推送签名目录到 `plugin-market` 分支。桌面端用内置公钥验证目录，再按目录中的大小、哈希和清单核对下载包。

首次发布前，在 `plugin-market-signing` 环境中配置审核保护和 `EDITORX_PLUGIN_SIGNING_KEY`。值为与 `internal/editor/plugin-market-public-key.txt` 配对的 Ed25519 PKCS#8 PEM 私钥。私钥保存在受保护的密钥存储中。中文界面和英文界面都可使用同一目录。

## 内置 Excalidraw

在「插件中心 → 已安装 → Excalidraw」可以打开默认白板、继续当前白板，或从最近列表重开已有的 `.excalidraw` 文件。从插件中心打开的白板保存后可以直接返回插件中心。默认白板也可以从命令面板打开，自动保存在应用数据目录的 `plugins/data/excalidraw.excalidraw`，并支持另存副本。Windows 安装包附带白板和中文字体，缺少对应版本的组件时会在首次打开提示下载。白板使用开源 [Excalidraw](https://github.com/excalidraw/excalidraw) 组件。

## 内置 Ctool

在「插件中心 → 已安装 → Ctool」打开加解密、哈希、编解码和格式转换工具。Windows 安装包随包提供组件，缺少对应版本的组件时会在首次打开提示下载并校验。工作区只加载本地资源，在线 IP 查询等依赖外部服务的功能在面板内不可用。

发布构建以固定提交构建 [Ctool Web 版](https://github.com/baiy/Ctool)，生成 `EditorX-component-ctool-<校验值>.zip`。组件发布页按版本提供 Windows 和 macOS 所需的压缩包。
