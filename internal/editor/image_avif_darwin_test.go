package editor

import (
	"image"
	"os"
	"path/filepath"
	"testing"
)

func TestMacOpensAVIFWallpaperWithJPEGExtension(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("testdata", "red-blue.avif"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "背景图片.jpg")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	picture, err := readImageAtSize(path, image.Pt(16, 16))
	if err != nil {
		t.Fatal(err)
	}
	bitmap := picture.bitmap
	if picture.kind != "AVIF" || bitmap.Width != 16 || bitmap.Height != 16 {
		t.Fatalf("decoded %s at %d × %d", picture.kind, bitmap.Width, bitmap.Height)
	}
	// Viva stores premultiplied BGRA pixels, with row zero at the top.
	top := bitmap.Pix[2*bitmap.Stride+8*4:]
	bottom := bitmap.Pix[13*bitmap.Stride+8*4:]
	if top[2] < 180 || top[0] > 70 || bottom[0] < 180 || bottom[2] > 70 {
		t.Fatalf("unexpected AVIF colors or orientation: top %v, bottom %v", top[:4], bottom[:4])
	}
}
