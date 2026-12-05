//go:build !editorx_ondemand

package exportpdf

import _ "embed"

//go:embed font/NotoSansSC-Regular.ttf.zst
var compressedFont []byte

func BundledFont() ([]byte, error) {
	return DecodeBundledFont(compressedFont)
}
