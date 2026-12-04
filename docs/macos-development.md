# macOS development / macOS 开发

[简体中文 README](../README.md) · [English README](../README.en.md)

EditorX v0.54.1 includes embedded TodoX v0.2.24 and the editor, IDE, and AI project workflows. Use macOS 13 or later with Xcode Command Line Tools, Go 1.26, Python 3, Node.js 22.13 or later, and npm.

```sh
git clone https://github.com/Yuands9/editorx.git
cd editorx
git checkout v0.54.1
./dev-macos.sh test
./dev-macos.sh build
./dev-macos.sh release
```

The CNB mirror is available at [yuands9/editorx](https://cnb.cool/yuands9/editorx). The native build uses AppKit, Metal and WKWebView. The release script builds and signs the app for each architecture and writes `dist/EditorX-macos-arm64.zip` and `dist/EditorX-macos-amd64.zip`. Pass `arm64` or `amd64` to the release command to build one architecture. The signature is ad hoc. Unzip and drag the app to Applications to install it.

On Mac, settings, drafts and the embedded TodoX store live under `~/Library/Application Support/EditorX/data` by default. Use `VIVA_EDITOR_DATA_DIR` when testing with a separate data directory. On Windows use the PowerShell build documented in the README.

中文用户可查看 [macOS 使用说明、数据位置和实测记录](macos.md)。
