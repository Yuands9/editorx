package editor

import (
	"bytes"
	"image"
	"image/color"
	"testing"
)

func TestJPEGOrientationAndPixels(t *testing.T) {
	// A JPEG APP1 segment with a little-endian EXIF orientation of 8.
	metadata := []byte{
		0xff, 0xd8, 0xff, 0xe1, 0, 34, 'E', 'x', 'i', 'f', 0, 0,
		'I', 'I', 42, 0, 8, 0, 0, 0, 1, 0, 0x12, 1, 3, 0, 1, 0, 0, 0, 8, 0, 0, 0, 0, 0, 0, 0,
	}
	if actual := jpegOrientation(bytes.NewReader(metadata)); actual != 8 {
		t.Fatalf("JPEG orientation = %d, want 8", actual)
	}
	if actual := jpegOrientation(bytes.NewReader(metadata[:24])); actual != 1 {
		t.Fatalf("truncated JPEG orientation = %d, want default", actual)
	}
	source := image.NewRGBA(image.Rect(0, 0, 2, 3))
	for y := 0; y < 3; y++ {
		for x := 0; x < 2; x++ {
			source.SetRGBA(x, y, color.RGBA{R: byte(2*y + x + 1), A: 255})
		}
	}
	for index, want := range [][6]byte{
		{1, 2, 3, 4, 5, 6}, {2, 1, 4, 3, 6, 5}, {6, 5, 4, 3, 2, 1}, {5, 6, 3, 4, 1, 2},
		{1, 3, 5, 2, 4, 6}, {5, 3, 1, 6, 4, 2}, {6, 4, 2, 5, 3, 1}, {2, 4, 6, 1, 3, 5},
	} {
		orientation := index + 1
		result := orientAndResizeImage(source, orientation, image.Point{})
		size := image.Pt(2, 3)
		if orientation >= 5 {
			size = image.Pt(3, 2)
		}
		if result.Bounds().Size() != size {
			t.Fatalf("orientation %d dimensions = %v, want %v", orientation, result.Bounds().Size(), size)
		}
		var actual [6]byte
		for y := 0; y < size.Y; y++ {
			for x := 0; x < size.X; x++ {
				red, _, _, _ := result.At(x, y).RGBA()
				actual[y*size.X+x] = byte(red >> 8)
			}
		}
		if actual != want {
			t.Fatalf("orientation %d pixels = %v, want %v", orientation, actual, want)
		}
	}
}
