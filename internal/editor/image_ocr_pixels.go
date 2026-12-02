package editor

import (
	"context"
	"errors"
	"github.com/vivaui/viva/gfx"
	"sync"
)

var imageOCRComponentLock sync.Mutex

func imageOCRPixels(ctx context.Context, bitmap gfx.Bitmap) ([]byte, int, int, error) {
	const maxSide = 3500
	if !validImageBitmap(bitmap) {
		return nil, 0, 0, errors.New(uiText("图片像素数据不完整"))
	}

	width, height := bitmap.Width, bitmap.Height
	if longest := max(width, height); longest > maxSide {
		width = max(1, width*maxSide/longest)
		height = max(1, height*maxSide/longest)
	}
	pixels := make([]byte, width*height)
	for y := 0; y < height; y++ {
		if err := ctx.Err(); err != nil {
			return nil, 0, 0, err
		}
		row := bitmap.Pix[(y*bitmap.Height/height)*bitmap.Stride:]
		for x := 0; x < width; x++ {
			offset := (x * bitmap.Width / width) * 4
			blue, green, red, alpha := int(row[offset]), int(row[offset+1]), int(row[offset+2]), int(row[offset+3])
			// Preview pixels are premultiplied BGRA. Composite transparency against white.
			gray := ((29*blue + 150*green + 77*red + 128) >> 8) + 255 - alpha
			pixels[y*width+x] = byte(min(gray, 255))
		}
	}
	return pixels, width, height, nil
}
