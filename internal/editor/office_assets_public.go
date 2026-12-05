//go:build editorx_public && !editorx_ondemand

package editor

import "embed"

const (
	officeAssetDirectory = "assets/office-public/packed"
)

//go:embed assets/office-public/packed
var officeAssets embed.FS

const externalDocumentComponents = false
