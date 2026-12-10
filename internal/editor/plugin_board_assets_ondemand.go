//go:build editorx_ondemand

package editor

import (
	"embed"
	"io/fs"
)

//go:embed assets/office-public/packed/excalidraw
var embeddedPluginBoard embed.FS

func pluginBoardAssets() (fs.FS, error) {
	return fs.Sub(embeddedPluginBoard, "assets/office-public/packed/excalidraw")
}
