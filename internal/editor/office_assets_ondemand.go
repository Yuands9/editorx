//go:build editorx_ondemand

package editor

import "embed"

// Kept empty in the download-enabled executable.
var officeAssets embed.FS

const officeAssetDirectory = "assets"

const externalDocumentComponents = true
