<div align="center">
  <picture>
    <source media="(prefers-color-scheme: light)" srcset="internal/editor/assets/icon-light.png">
    <img src="internal/editor/assets/icon.png" width="64" height="64" alt="EditorX icon">
  </picture>
  <h1>EditorX</h1>
  <p>A text editor and lightweight IDE built with Go and Viva for text, configuration files, logs, and common document formats.</p>
  <p><a href="README.md">简体中文</a> · English</p>
  <p><a href="#download-and-install"><strong>Downloads</strong></a></p>
  <p><a href="https://github.com/Yuands9/editorx">GitHub</a> · <a href="https://cnb.cool/yuands9/editorx/-/releases">CNB downloads</a> · <a href="https://github.com/Yuands9/editorx/releases">Releases</a></p>
</div>

![EditorX editing a memo with configuration and text files open](docs/images/editorx.png)

## Download and install

| System | Latest stable GitHub download |
| --- | --- |
| Windows 10/11 · Intel or AMD (x64) | [EditorX.exe](https://github.com/Yuands9/editorx/releases/latest/download/EditorX.exe) · [EditorX-windows-x64.zip](https://github.com/Yuands9/editorx/releases/latest/download/EditorX-windows-x64.zip) |
| Windows 11 · ARM64 | [EditorX-arm64.exe](https://github.com/Yuands9/editorx/releases/latest/download/EditorX-arm64.exe) · [EditorX-windows-arm64.zip](https://github.com/Yuands9/editorx/releases/latest/download/EditorX-windows-arm64.zip) |
| macOS 13 or later · Apple Silicon | [EditorX-macos-arm64.zip](https://github.com/Yuands9/editorx/releases/latest/download/EditorX-macos-arm64.zip) |
| macOS 13 or later · Intel | [EditorX-macos-amd64.zip](https://github.com/Yuands9/editorx/releases/latest/download/EditorX-macos-amd64.zip) |

On Windows, check System type under Settings → System → About. If you download from CNB, choose the matching filename in its latest stable release. [CNB releases](https://cnb.cool/yuands9/editorx/-/releases)

## Getting started

On Windows 10 or 11 on an Intel or AMD PC, run `EditorX.exe`. On Windows 11 on Arm, run `EditorX-arm64.exe`. HTML, PDF and Excel use Microsoft Edge WebView2. The optional offline OCR and translation components use Windows x64 emulation on Arm. On macOS 13 or later, unzip the archive for your processor and drag `EditorX.app` into Applications. Drop files or folders into the window. Use Ctrl+O to open a file, Ctrl+Shift+O to add a project, Ctrl+P to find a file, or Ctrl+Shift+P for the command palette. On Mac, use ⌘ for these shortcuts. The welcome page can open files from URLs, and the IDE button opens a project development window.

The interface supports Simplified Chinese and English, with immediate switching under Settings → Appearance → Interface language. The sidebar shows available updates. Settings → Updates also provides manual checks and a choice of GitHub or CNB downloads. Windows uses Microsoft Edge WebView2 for HTML, PDF and Excel. Mac uses the system WKWebView. On Mac, open the selected release page to download and replace the application.

The standalone Windows EXE offers to download separate components the first time you edit Excel, preview a PDF, or export Markdown to PDF. Installed components work offline. For offline setup, extract the full Windows ZIP and keep the `document-components` folder alongside the EXE. Excel and PDF preview still require an existing WebView2 installation on Windows.

## Editing and documents

- Tabs, tab groups, multiple windows, and split editing. Configure wrapped tab rows and a maximum number of open files. Move files and folders by dragging them in the project tree.
- Multiple cursors, column selection, copying the current line with an empty selection, comments, folding, and function and document-word completion. Choose EditorX, VS Code, IntelliJ IDEA, PyCharm, Notepad++, Sublime Text, or EditPlus keyboard presets, then search and customize individual shortcuts.
- Alt+Shift+U cycles through case and naming formats, Alt+Shift+R renames a project file or folder, and Alt+Shift+D inserts the current date and time, including seconds. Document tools also provide arithmetic, date conversion, and timestamp conversion.
- Find and replace in the current file, selection, open files, or project directories, with regular expressions, multiline input, result previews, and undo. Convert common encodings and line endings, browse large files in pages, and follow growing logs.
- Format, minify, sort keys, convert, and compare JSON. Open or close either JSON pane independently. Markdown provides split preview, an outline, synchronized scrolling, and Obsidian-style links to headings in the current document.
- Preview HTML, PDF, XMind, and images, and edit CSV, TSV, and Excel workbooks. Select and copy text in document previews. Idle background previews release their renderers and reload when needed.
- Local history, text diffs and individual change merging, templates, macros, custom local tools, and optional AI translation, offline Chinese–English translation, and image text recognition.

[Complete features and current limits](docs/features.md) · [Usage guide and shortcuts](docs/usage.md)

## EditorX IDE

The IDE provides workspaces with multiple projects, a project tree, Git, terminals, diagnostics, test results, builds, and debugging panels. It supports Maven, Gradle, and Go build tasks, with project-specific run configurations.

Java uses a native source index for completion, definition and implementation navigation, references, file structure, Spring endpoint lookup, and navigation between MyBatis Java and XML files. Ctrl-click a method, field, or local variable to open its definition, then Ctrl-click the destination name again to return to the call site. When a Service file is opened directly, Ctrl-click its method declaration to find callers, with a list of candidates when there are several. Editing and source navigation build indexes as needed. Explicit builds and debugging use the project's JDK.

Python supports project virtual environments, Pyright completion and navigation, debugpy breakpoints and stepping, and running scripts, modules, pytest, and unittest. Frontend projects can use their installed ESLint and Prettier. Git provides file and diff-hunk staging, commits, branches, stashes, conflict handling, separate commit-history windows, and AI-generated commit messages.

[IDE usage](docs/usage.md#快速打开命令与快捷键预设)

## AI assistant and Harness

Add an API service or an authenticated local CLI under Settings → AI, then choose the model, reasoning level, and attachments in the conversation composer. Providers include OpenAI, Claude, Gemini, DeepSeek, Qwen, and compatible APIs. A custom Chat Completions connection accepts either a base URL or a full request URL, supports HTTP on local and private-network addresses, and has a configurable model context window.

The updated AI page provides Ask and Agent modes. Ask offers questions and answers, explanations, summaries, and reviews. New conversations default to Agent · Auto, which selects an answer, file edit, new draft, or project creation based on the instruction. Tasks can also be selected explicitly.

The Harness task loop lists, searches, and reads attached files or folders in pages as needed, shows progress, and supports stopping. Larger collections are read on demand within the configured context window. Validated small edits to the current file and new drafts can be applied directly and undone. Edits to multiple existing files or larger edits open for diff review. Before applying a change, the editor checks the original content to detect edits made while the request was running.

Agent · Create project generates a new project with multiple files from a request. Specify a save location or attach one destination folder; the assistant plans the file list, generates and validates the text files one by one, and writes them to a new directory without overwriting an existing project. When finished, select Open project or continue editing through the conversation. Generation does not automatically install dependencies, build, or run the project.

The source includes the task loop, attachment reading, result validation, approval handling, and updated AI page. See [AI task-loop design and verification](docs/design.md#ai-助手的任务循环).

## Password vault and TodoX

The password vault provides local encryption, a master password, idle locking, groups, favorites, search, recognition of text and Markdown tables, duplicate-import handling, password generation, and local password-health checks. It supports bulk deletion, recently deleted items and restoration, permanent deletion of individual items, password history, and encrypted backups. Copied sensitive content is cleared from the clipboard according to the configured timeout.

Enable TodoX (built-in) under Settings → Other to manage tasks in EditorX or the IDE. Create linked tasks from the editor's context menu and return to the source file and line from task details. Search tasks by pinyin or initials, right-click the floating widget for quick actions, and set color-coded categories, due dates, multiple reminders, and focus timers. Manage task categories and workflow stages, view disk usage, and compact the database from TodoX settings.

The built-in version uses `todox-embedded` within the EditorX data directory. Standalone TodoX keeps its own data in the system application data directory. On its first launch after upgrading, the built-in version copies previously shared tasks, after which the two versions run independently. Both versions can import and export TodoX ZIP backups. Importing replaces the current version's tasks and settings and automatically keeps a backup of the previous state.

## Building from source

Build Windows x64 and ARM64 on a Windows machine. Install Go 1.26, PowerShell 7, Node.js 22.13 or newer, and npm. Clone from GitHub and run the following commands from the repository root.

```powershell
git clone https://github.com/Yuands9/editorx.git
cd editorx
.\dev.ps1 -Action build -PublicRelease
.\dev.ps1 -Action test -PublicRelease
```

The same repository is available from CNB.

```powershell
git clone https://cnb.cool/yuands9/editorx.git
```

The build defaults to the host architecture. Use `-Architecture amd64` or `-Architecture arm64` to choose between `dist/EditorX.exe` and `dist/EditorX-arm64.exe`. The script uses `-mod=vendor`, installs locked frontend dependencies from `office-ui/package-lock.json`, and generates embedded assets. Initial frontend setup requires access to the npm registry. Install Git, a JDK, Maven, Gradle, Python, and other tools for the features you use.

## Building on macOS

Install Go 1.26, Xcode Command Line Tools, Python 3, Node.js 22.13 or newer, and npm. Run these commands from the repository root.

```sh
./dev-macos.sh test
./dev-macos.sh build     # Build for this Mac
./dev-macos.sh release   # Build and zip both CPU architectures
```

The release archives are `dist/EditorX-macos-arm64.zip` and `dist/EditorX-macos-amd64.zip`. The app has an ad-hoc signature and has not been notarized by Apple. See the [Mac build and verification notes](docs/macos-development.md).

| Directory | Contents |
| --- | --- |
| `cmd/editorx` | Application entry point |
| `internal/editor` | Editor, IDE, AI page and task loop, document handling, and tests |
| `internal/todox` | Built-in tasks and desktop floating widget |
| `office-ui` | Embedded Excel and PDF page sources and npm lockfile |
| `vendor`, `patches` | Pinned Go dependencies and Viva changes |
| `tools`, `docs`, `examples` | Build and verification tools, design and usage documentation, and examples |

## Technology and licensing

| Layer | Technology | Purpose |
| --- | --- | --- |
| Desktop interface | Go 1.26, Viva v0.6.6 | Native windows, menus, editing, focus and IME, Markdown rendering, and diffs |
| Text and images | Go standard library, golang.org/x/text, golang.org/x/image | Structured data, encoding conversion, and image decoding |
| Document preview and editing | WebView2 / WKWebView, Univer, Excelize, PDF.js | Embedded HTML, Excel editing and saving, and PDF reading |
| Project tools | Git, Windows ConPTY / macOS PTY, system shell, xterm.js | Version control and local terminals |
| Optional offline components | Embedded Python, Argos models, CTranslate2, Tesseract / Apple Vision | On-demand offline translation and image text recognition |
| Build | PowerShell 7 / Bash, Node.js, npm, esbuild | Frontend assets, Windows EXE, and macOS app packaging |

EditorX is licensed under Apache-2.0. Viva is a native Go desktop framework, pinned in this repository with local patches. The task data layer and floating widget originate from TodoX v0.2.24, and the release directory includes the relevant dependency licenses. [Viva project](https://github.com/vivaui/viva) · [Viva patches](patches) · [Third-party components and release scope](docs/design.md#发布范围)

[Usage guide](docs/usage.md) · [Feature list](docs/features.md) · [Test cases](docs/test-cases.md) · [Report an issue](https://github.com/Yuands9/editorx/issues) · [License](LICENSE)
