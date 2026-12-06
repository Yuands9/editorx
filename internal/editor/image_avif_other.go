//go:build !windows && (!darwin || !cgo)

package editor

import (
	"image"

	"github.com/vivaui/viva/gfx"
)

func decodeAVIFFile(string, image.Point) (gfx.Bitmap, error) {
	return gfx.Bitmap{}, errAVIFUnsupported()
}
