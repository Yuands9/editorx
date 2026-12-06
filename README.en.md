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

![EditorX showing side-by-side Markdown editing, preview, and outline](docs/images/editorx.png)

## Download and install

| System | Slim EXE | Complete ZIP |
| --- | --- | --- |
| Windows 10/11 · Intel or AMD (x64) | [Download EXE](https://github.com/Yuands9/editorx/releases/latest/download/EditorX.exe) | [Download offline ZIP](https://github.com/Yuands9/editorx/releases/latest/download/EditorX-windows-x64.zip) |
| Windows 11 · ARM64 | [Download EXE](https://github.com/Yuands9/editorx/releases/latest/download/EditorX-arm64.exe) | [Download offline ZIP](https://github.com/Yuands9/editorx/releases/latest/download/EditorX-windows-arm64.zip) |
| macOS 13 or later · Apple Silicon | — | [Download Apple Silicon ZIP](https://github.com/Yuands9/editorx/releases/latest/download/EditorX-macos-arm64.zip) |
| macOS 13 or later · Intel | — | [Download Intel ZIP](https://github.com/Yuands9/editorx/releases/latest/download/EditorX-macos-amd64.zip) |

- The **slim Windows EXE** downloads Excel editing, PDF viewing, and the Markdown PDF export font separately on first use. Installed components work offline.
- The **complete Windows ZIP** is ready for offline setup. Extract the whole archive and keep `document-components` beside the EXE. HTML, Excel, and PDF previews use the installed WebView2 runtime. Optional OCR and translation components use x64 emulation on Windows Arm.
- **macOS** bundles Excel, PDF, and the export font, with previews using the system WKWebView. Extract the ZIP for your Mac, then drag `EditorX.app` into Applications. [macOS installation](docs/macos.md)

On Windows, check System type under Settings → System → About. [GitHub releases](https://github.com/Yuands9/editorx/releases) · [CNB releases](https://cnb.cool/yuands9/editorx/-/releases)

<details>
<summary>First-use component download prompt</summary>

![EditorX prompting to download the Chinese PDF export font](docs/images/document-component.png)

</details>

## Getting started

Drop a file or folder into the window to open it. Use the editor for documents, logs, and data files. For multi-project navigation, tests, or debugging, select **IDE** in the top bar to open a dedicated development window.

Under Settings → Appearance, choose the interface language, theme, or a background image for the entire window. On Windows and macOS, the transparency slider adjusts the native frosted material across the title bar, window edges, panel gaps, and status bar. Settings → Updates lets you choose GitHub or CNB as the download source.

## Editing and documents

| Task | What you can do |
| --- | --- |
| Text and code | Work across tabs and split views with multiple cursors, column selection, folding, completion, and regular-expression find and replace. Compare files, merge individual changes, recover edits from local history, and customize shortcuts, macros, and tools. |
| Logs and large files | Open large text files in pages, search the full file, jump to a match, and save edits. Follow new entries as a log grows. |
| JSON and spreadsheets | View JSON source and formatted output side by side. Minify, sort keys, convert, or compare JSON, and edit CSV, TSV, and Excel workbooks. |
| Markdown | Write alongside a synchronized preview, navigate by heading, edit tables, and draw Mermaid diagrams. Export HTML, DOCX, or PDF with embedded Chinese fonts. |
| Document previews | Preview local HTML, PDF, XMind, and images in the editor. Optional components add image text recognition and offline Chinese–English translation. |

[Complete features and current limits](docs/features.md) · [Usage guide and shortcuts](docs/usage.md)

## EditorX IDE

Manage several projects in one workspace, switch between their file trees and run configurations, and search across files. Run commands in the terminal and navigate from diagnostics, test results, and build output to source.

- **Java** uses a native source index for completion, definitions, implementations, references, Spring endpoints, and navigation between MyBatis Java and XML files. Builds and debugging use the project JDK, with Maven and Gradle support.
- **Python, Go, and frontend projects** can use Python virtual environments, Pyright, debugpy, pytest, and unittest. Run Go build tasks and use the frontend project's installed ESLint and Prettier.
- **Git** supports multiple repositories, staging files or individual hunks, reviewing commits, branches, stashes, and conflict resolution. Open commit history in a separate window or ask the AI assistant to draft a message from the changes.

[IDE workspaces and tool windows](docs/usage.md#editorx-ide-工具窗口与-vs-code-项目)

## AI assistant

Connect an API service or an authenticated local CLI under Settings → AI. Attach files, directories, or a selection for explanations and code reviews. In Agent mode, the assistant can edit documents, create drafts, and generate multi-file projects. Providers include OpenAI, Claude, Gemini, DeepSeek, Qwen, and compatible APIs.

The assistant reads relevant files on demand. Apply and undo small edits to the current document or review diffs for larger and multi-file changes. EditorX checks the original content before applying a change so that edits made during the conversation are preserved. [AI task loop](docs/design.md#ai-助手的任务循环)

## Password vault and TodoX

- **Password vault** protects locally encrypted records with a master password. Group and search entries, generate passwords, configure idle locking, and create encrypted backups. Import from text or Markdown tables and recover records from password history or recently deleted items.
- **Built-in TodoX** is enabled by default. Open it from the editor or IDE sidebar to manage tasks. Create a task from a line of code and jump back to the source later. Tasks support categories, due dates, reminders, focus timers, and ZIP backups. The main switch is under Settings → Other.
- **Desktop floating widget** provides a task preview and quick actions. Adjust visibility, appearance, transparency, hover behavior, and click actions under Settings → Floating Widget.

Built-in tasks are stored in `todox-embedded` inside the EditorX data directory. Standalone TodoX has its own data directory. Use TodoX ZIP backups to transfer tasks between them.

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

The build defaults to the host architecture. Use `-Architecture amd64` or `-Architecture arm64` to select a target. A public build writes the slim EXE, the complete offline ZIP, and three `EditorX-component-*.zip` files to `dist`. Attach all three components to the same GitHub release as the slim EXE. The build uses pinned Go and frontend dependencies. Initial frontend setup requires access to npm. Install Git, a JDK, Maven, Gradle, Python, and other tools for the features you use.

## Building on macOS

Install Go 1.26, Xcode Command Line Tools, Python 3, Node.js 22.13 or newer, and npm. Run these commands from the repository root.

```sh
./dev-macos.sh test
./dev-macos.sh build     # Build for this Mac
./dev-macos.sh release   # Build and zip both CPU architectures
```

The release archives are `dist/EditorX-macos-arm64.zip` and `dist/EditorX-macos-amd64.zip`. The app has an ad-hoc signature. See the [Mac build and verification notes](docs/macos.md).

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
