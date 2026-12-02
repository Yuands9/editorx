//go:build !editorx_public

package editor

import "embed"

const (
	officeAssetDirectory = "assets/office/packed"
)

//go:embed assets/office/packed
var officeAssets embed.FS
