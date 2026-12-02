# macOS 开发准备 / macOS development

[中文 README](../README.md) · [English README](../README.en.md)

## 中文

v0.51.1 的发布产物是 Windows x64 的 EditorX.exe。此标签包含编辑器、IDE、内置 TodoX、Harness 式 AI 任务循环、新版 AI 页面、AI 多文件项目创建、前端源码、锁文件及 Viva 本地补丁。macOS 桌面移植仍需完成下面的平台适配。

### 获取相同源码

从 GitHub 或 CNB 选择一个地址克隆，然后切到发布标签。

~~~sh
git clone https://github.com/Yuands9/editorx.git
# CNB 镜像
# git clone https://cnb.cool/yuands9/editorx.git
cd editorx
git checkout v0.51.1
~~~

安装 Go 1.26、Node.js 22.13 或更新版本，以及 Xcode Command Line Tools。Viva 的 macOS 原生窗口使用 cgo、Cocoa、CoreText 和 Metal，需要在 Mac 上编译。

~~~sh
xcode-select --install
npm --prefix office-ui ci
node tools/web-assets.mjs --public-release
~~~

资源脚本从锁定的前端依赖生成 office-public/packed 和 compressed 内嵌资源，作用与 Windows 发布构建的资源准备步骤一致。普通开发构建可省略 --public-release，生成 office/packed。构建输出、node_modules 和本机数据由各自开发环境生成。

vendor 包含锁定版本的 Viva macOS 后端，以及 SQLite、libc 等 Darwin arm64 和 amd64 所需源码。用 -mod=vendor 保留 patches 中对应的本地修改。更新 vendor 时应先保存并核对 Viva 补丁。

### 移植入口

| 范围 | 当前代码入口 | macOS 工作 |
| --- | --- | --- |
| 原生窗口与渲染 | vendor/github.com/vivaui/viva/internal/platform/darwin | 复用 Cocoa/Metal 后端，核对 EditorX 对 Viva 公共接口的补丁 |
| 文件操作与会话 | internal/editor/session_windows.go、document_save_windows.go、project_rename_windows.go、project_delete_windows.go、data_location_windows.go | 实现实例锁、原子保存、移动与废纸篓、Mac 数据目录 |
| AI 凭据与 CLI | internal/editor/ai_key_windows.go、ai_cli_windows.go、ai_codex_windows.go、ai_additional_cli_windows.go | 接入 Keychain，适配命令查找、环境和进程控制 |
| AI 项目创建 | internal/editor/ai_project.go、ai_project_destination.go、ai_project_files.go | 目录识别和发布仅支持 Windows 本地盘符，需适配 POSIX 绝对路径；用 macOS 实现替换 Win32 目录句柄、重解析点检查与不覆盖目标的目录发布 |
| IDE、Git 和终端 | internal/editor/project_git_windows.go、ide_tool_windows.go、ide_build_process_windows.go、terminal_windows.go | 适配 POSIX 进程、PTY、shell、子进程取消 |
| TodoX 桌面 | internal/todox/desktop、internal/editor/todox_*_windows.go | 移植浮球、快捷键、窗口交互及桌面入口。todo 包为共享数据层 |
| 剪贴板与系统集成 | internal/editor/password_clipboard_windows.go、activation_windows.go、open_with_windows.go | 适配剪贴板保护、锁屏事件、文件关联及菜单快捷键 |
| 文档与扩展工具 | internal/editor/office.go、image_ocr_windows.go、offline_translation_windows.go | 验证 WKWebView 的 Excel/PDF 桥接，适配 OCR 和离线翻译组件安装 |
| 测试 | internal/editor/native_*_test.go、各 Windows 专项测试 | 将 Win32 原生测试与共享逻辑测试分开，增加 Mac 窗口与输入验证 |

AI 任务循环位于 ai_task.go、ai_task_files.go、ai_task_finish.go。新版界面入口包括 ai_welcome.go、ai_view.go、ai_controls.go、ai_approval.go。相关测试和语言资源一并保留。Harness 调度在 Go 中实现，现有构建通过这些文件编入应用。

### 验证

可先在 Mac 编译共享 TodoX 数据层，检查当前架构的 SQLite 依赖。

~~~sh
CGO_ENABLED=0 go build -mod=vendor ./internal/todox/todo
~~~

完成平台适配后，使用 Mac 工具链编译桌面应用。

~~~sh
CGO_ENABLED=1 go build -mod=vendor -tags editorx_public -o dist/EditorX ./cmd/editorx
~~~

当前完整应用仍会在平台适配处报错，例如 TodoX desktop 只有 Windows 实现。Windows 上的依赖检查与交叉编译不能验证 Cocoa、Metal、WKWebView、中文输入法或签名公证。Mac 发布前需本机验证以上功能，并准备 .app、图标、签名、公证及 Mac 更新包。

## English

The v0.51.1 release ships a Windows x64 executable. The tag includes the editor, IDE, embedded TodoX, the Go AI task loop, the redesigned AI interface, multi-file AI project creation, frontend sources, lockfiles and local Viva patches. The macOS desktop port still requires the platform work listed above.

Clone either repository, check out v0.51.1, and install Go 1.26, Node.js 22.13 or newer, and Xcode Command Line Tools. Run the commands in the source and asset preparation sections above. Viva's macOS backend uses cgo with Cocoa, CoreText and Metal and must be compiled with a Mac toolchain.

node tools/web-assets.mjs --public-release regenerates the embedded office-public/packed and compressed assets from the locked frontend dependencies. Omit --public-release for the regular office/packed assets. Use -mod=vendor to retain the local Viva patches. The vendor directory includes the locked Darwin arm64 and amd64 dependencies for SQLite and libc.

Start by building ./internal/todox/todo with CGO_ENABLED=0 to verify the shared data layer. The complete application still needs macOS implementations for the Windows-specific session and file operations, AI credentials and CLI processes, Git and PTY terminal, TodoX desktop windows, clipboard protection, system integration, OCR and offline translation. The table identifies the corresponding source files.

AI project creation lives in ai_project.go, ai_project_destination.go and ai_project_files.go. Destination parsing and publishing currently require Windows local drive letters. Port these to POSIX absolute paths and replace the Win32 directory handles, reparse-point checks and no-overwrite directory publishing with macOS equivalents.

The AI task loop lives in ai_task.go, ai_task_files.go and ai_task_finish.go. The updated UI includes ai_welcome.go, ai_view.go, ai_controls.go and ai_approval.go, with their tests and localization included in this release.

Once the platform implementations are complete, build ./cmd/editorx with CGO_ENABLED=1 and the editorx_public tag as shown above. Validate Cocoa/Metal rendering, WKWebView document integration, keyboard shortcuts, IME input, storage paths and process cleanup on a Mac. Prepare the .app bundle, icons, signing, notarization and platform-specific updates before distributing a macOS release.
