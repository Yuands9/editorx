//go:build editorx_ondemand

package exportpdf

func BundledFont() ([]byte, error) {
	return nil, ErrFontRequired
}
