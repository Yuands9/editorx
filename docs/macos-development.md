# macOS development / macOS 开发

[简体中文 README](../README.md) · [English README](../README.en.md)

EditorX v0.52.0 packages the v0.51.1 editor and AI project workflows for Windows and macOS, with embedded TodoX v0.2.23. Use macOS 13 or later with Xcode Command Line Tools, Go 1.26, Python 3, Node.js 22.13 or later, and npm.

```sh
git clone https://github.com/Yuands9/editorx.git
cd editorx
git checkout v0.52.0
./dev-macos.sh test
./dev-macos.sh build
./dev-macos.sh release
```

The CNB mirror is available at [yuands9/editorx](https://cnb.cool/yuands9/editorx). The native build uses AppKit, Metal and WKWebView. The release script builds arm64 and x86_64, combines them into one executable, signs the app and writes `dist/EditorX-macOS-universal.zip`. The signature is ad hoc. Unzip and drag the app to Applications to install it.

On Mac, settings, drafts and the embedded TodoX store live under `~/Library/Application Support/EditorX/data` by default. Use `VIVA_EDITOR_DATA_DIR` when testing with a separate data directory. On Windows use the PowerShell build documented in the README.

中文用户可查看 [macOS 使用说明、数据位置和实测记录](macos.md)。
