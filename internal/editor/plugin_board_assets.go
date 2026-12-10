//go:build !editorx_ondemand

package editor

import "io/fs"

func pluginBoardAssets() (fs.FS, error) {
	return fs.Sub(officeAssets, officeAssetDirectory+"/excalidraw")
}
