# EditorX 插件开发与发布

在「插件中心 → 开发者 → 开发指南」可离线查看 API、权限和本地安装步骤，并复制可运行示例。

用 AI Agent 开发时，在指南里点击「保存 AI 开发文档」，把保存的 Markdown 和插件功能需求一起交给 Agent。也可以直接使用仓库中的[插件开发交接文档](../internal/editor/assets/plugin-agent-guide.md)。

使用「插件中心 → 开发者 → 加载插件目录」选择 `plugins/examples/selection-prefix`。确认权限后，选中文本，在插件详情、右键「插件命令」或命令面板运行「为选区添加行前缀」。结果可预览、复制或在新标签中打开。编辑插件后，在「已安装」点「重新加载」。从「插件设置」可以调整示例使用的前缀。

## 插件目录

每个插件有一个 `manifest.json`。`id` 采用 `publisher.plugin` 格式，`editorx.` 保留给内置插件。首版 `apiVersion` 为 1，版本采用三段数字。每个命令声明一份 UTF-8 JavaScript 入口。TypeScript 项目应先打包为单个脚本，在脚本中保留 `run(input)`。

插件只接收当前选区和自己的设置。返回值是预览中显示的字符串。要让用户在预览中确认替换选区，清单需另外声明 `selection.write`。脚本进程提供 JavaScript 内建对象，文件、网络、剪贴板和进程访问由宿主隔离。每次运行有两秒时限，选区和返回值上限各 256 KiB，包大小上限 2 MiB。

在「开发者 → 更多 → 打包插件」选择插件目录。生成的 `.editorx-plugin` 或 ZIP 可通过插件中心顶部的「从文件安装」试用，也可以把单个 `.editorx-plugin` 文件直接拖到插件中心。确认权限后才会安装。开发目录的文件修改在确认重新加载后生效。

在「已安装」可以检查市场插件更新，并筛选「可更新」或「已禁用」的插件。选择更新时，确认窗口展示版本变化及新增权限。

## 提交市场

在「开发者 → 更多」点击「在 GitHub 提交插件」，提供源码和许可证、候选包或 GitHub Release 链接及 SHA-256。本机打包时可选 ZIP，便于作为 GitHub 附件上传。每个已发布的版本对应固定字节。对已上架插件进行修改时，递增版本后重新提交。

维护者核对候选包和清单、功能、权限及提交记录，审核通过后在默认分支手动运行 `Publish reviewed EditorX plugin`。工作流验证 SHA-256 和包清单，通过 GitHub Releases 保存已审核的包并推送签名目录到 `plugin-market` 分支。桌面端用内置公钥验证目录，再按目录中的大小、哈希和清单核对下载包。

首次发布前，在 `plugin-market-signing` 环境中配置审核保护和 `EDITORX_PLUGIN_SIGNING_KEY`。值为与 `internal/editor/plugin-market-public-key.txt` 配对的 Ed25519 PKCS#8 PEM 私钥。私钥保存在受保护的密钥存储中。中文界面和英文界面都可使用同一目录。

## 内置 Excalidraw

在「插件中心 → 已安装 → Excalidraw」可以打开默认白板、继续当前白板，或从最近列表重开已有的 `.excalidraw` 文件。从插件中心打开的白板保存后可以直接返回插件中心。默认白板也可以从命令面板打开，自动保存在应用数据目录的 `plugins/data/excalidraw.excalidraw`，并支持另存副本。白板资源和字体随应用打包。白板使用开源 [Excalidraw](https://github.com/excalidraw/excalidraw) 组件。
