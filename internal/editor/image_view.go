package editor

import (
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"github.com/vivaui/viva/components"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/ui"
	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/tiff"
	_ "golang.org/x/image/webp"
)

var imageSequence atomic.Uint64

const imageFilePatterns = "*.png;*.jpg;*.jpeg;*.gif;*.bmp;*.webp;*.tif;*.tiff;*.avif"

type imageDocument struct {
	errorText        string
	bitmap           gfx.Bitmap
	kind             string
	bytes            int64
	zoom, scale      float32
	pan, lastPointer gfx.Point
	dragging         bool
	handlers         ui.Handlers
}

func isImageFile(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".bmp", ".webp", ".tif", ".tiff", ".avif":
		return true
	default:
		return false
	}
}

func readImage(path string) (*imageDocument, error) {
	return readImageAtSize(path, image.Point{})
}

func readImageAtSize(path string, target image.Point) (*imageDocument, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, err
	}
	picture, err := decodeImageAtSize(file, info.Size(), target)
	if !errors.Is(err, image.ErrFormat) || !isAVIFImage(file) {
		return picture, err
	}
	bitmap, err := decodeAVIFFile(path, target)
	if err != nil {
		return nil, fmt.Errorf(uiText("无法解码 AVIF 图片：%w"), err)
	}
	bitmap.ID, bitmap.Version = imageSequence.Add(1), 1
	return newImageDocument(bitmap, "avif", info.Size()), nil
}

func isAVIFImage(file *os.File) bool {
	var header [64]byte
	n, _ := file.ReadAt(header[:], 0)
	if n < 16 || string(header[4:8]) != "ftyp" {
		return false
	}
	major := string(header[8:12])
	if major == "avif" || major == "avis" {
		return true
	}
	end := min(n, int(binary.BigEndian.Uint32(header[:4])))
	for offset := 16; offset+4 <= end; offset += 4 {
		brand := string(header[offset : offset+4])
		if brand == "avif" || brand == "avis" {
			return true
		}
	}
	return false
}

func errAVIFUnsupported() error {
	return errors.New(uiText("系统没有可用的 AVIF 图像解码器。"))
}

func decodeImage(source io.ReadSeeker, size int64) (*imageDocument, error) {
	return decodeImageAtSize(source, size, image.Point{})
}

func decodeImageAtSize(source io.ReadSeeker, size int64, target image.Point) (*imageDocument, error) {
	config, kind, err := image.DecodeConfig(source)
	if err != nil {
		return nil, fmt.Errorf(uiText("无法识别图片或图片已损坏：%w"), err)
	}
	if err := validateImageSize(config.Width, config.Height); err != nil {
		return nil, err
	}
	if _, err = source.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	orientation := 1
	if kind == "jpeg" {
		orientation = jpegOrientation(source)
		if _, err := source.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
	}
	decoded, _, err := image.Decode(source)
	if err != nil {
		return nil, fmt.Errorf(uiText("图片解码失败：%w"), err)
	}
	return newImageDocument(imageToVivaBitmap(orientAndResizeImage(decoded, orientation, target)), kind, size), nil
}

func validateImageSize(width, height int) error {
	// Bound the decoded allocation and the size of the eventual GPU texture.
	if width <= 0 || height <= 0 || width > 16384 || height > 16384 || int64(width)*int64(height) > 40_000_000 {
		return fmt.Errorf(uiText("图片尺寸 %d × %d 超出查看范围（最多 4000 万像素，单边不超过 16384）"), width, height)
	}
	return nil
}

func fitImageSize(size, target image.Point) image.Point {
	if target.X <= 0 || target.Y <= 0 || size.X <= target.X && size.Y <= target.Y {
		return size
	}
	scale := min(float64(target.X)/float64(size.X), float64(target.Y)/float64(size.Y))
	return image.Pt(max(1, int(float64(size.X)*scale)), max(1, int(float64(size.Y)*scale)))
}

func newImageDocument(bitmap gfx.Bitmap, kind string, size int64) *imageDocument {
	picture := &imageDocument{
		bitmap: bitmap,
		kind:   strings.ToUpper(kind), bytes: size, scale: 1,
	}
	picture.handlers.Pointer = picture.pointer
	picture.handlers.Scroll = func(event gfx.ScrollEvent) gfx.EventResult {
		delta := event.StepY(48)
		if delta == 0 {
			return gfx.EventResult{}
		}
		factor := float32(1.2)
		if delta > 0 {
			factor = 1 / factor
		}
		picture.changeZoom(factor)
		return gfx.EventResult{Handled: true, Repaint: true}
	}
	return picture
}

// imageToVivaBitmap takes ownership of the decoded pixels and switches them to premultiplied BGRA.
func imageToVivaBitmap(decoded image.Image) gfx.Bitmap {
	size := decoded.Bounds().Size()
	pixels, ok := decoded.(*image.RGBA)
	if !ok {
		pixels = image.NewRGBA(image.Rect(0, 0, size.X, size.Y))
		draw.Draw(pixels, pixels.Bounds(), decoded, decoded.Bounds().Min, draw.Src)
	}
	for y := 0; y < size.Y; y++ {
		row := pixels.Pix[y*pixels.Stride : y*pixels.Stride+size.X*4]
		for x := 0; x < len(row); x += 4 {
			row[x], row[x+2] = row[x+2], row[x]
		}
	}
	return gfx.Bitmap{Pix: pixels.Pix, Width: size.X, Height: size.Y, Stride: pixels.Stride, ID: imageSequence.Add(1), Version: 1}
}

func validImageBitmap(bitmap gfx.Bitmap) bool {
	return bitmap.Width > 0 && bitmap.Height > 0 && bitmap.Width <= 16384 && bitmap.Height <= 16384 &&
		bitmap.Stride >= bitmap.Width*4 && bitmap.Stride <= len(bitmap.Pix)/bitmap.Height
}

func (picture *imageDocument) changeZoom(factor float32) {
	zoom := picture.zoom
	if zoom == 0 {
		zoom = picture.scale
	}
	picture.zoom = max(0.05, min(16, zoom*factor))
}

func (picture *imageDocument) pointer(event gfx.PointerEvent) gfx.EventResult {
	switch event.Kind {
	case gfx.PointerDown:
		if event.Button != gfx.PointerButtonPrimary {
			return gfx.EventResult{}
		}
		picture.dragging = true
		picture.lastPointer = gfx.Point{X: event.X, Y: event.Y}
	case gfx.PointerMove:
		if !picture.dragging {
			return gfx.EventResult{}
		}
		picture.pan.X += event.X - picture.lastPointer.X
		picture.pan.Y += event.Y - picture.lastPointer.Y
		picture.lastPointer = gfx.Point{X: event.X, Y: event.Y}
	case gfx.PointerUp:
		picture.dragging = false
	default:
		return gfx.EventResult{}
	}
	return gfx.EventResult{Handled: true, Repaint: true}
}

func (m *editorApp) imageView(c ui.C, t *editorTab, blocked bool) {
	picture := t.picture
	if picture.errorText != "" {
		ui.Text(c, picture.errorText).FillWidth().Pad(24)
		return
	}
	ui.Row(c).FillWidth().Height(44).PadX(12).Gap(8).Items(ui.Center).Children(func() {
		if ui.Button(c, uiText("适应窗口")).Ghost().Height(28).FontSize(12).Clicked() {
			picture.zoom = 0
			picture.pan = gfx.Point{}
		}
		if ui.Button(c, uiText("原始尺寸")).Ghost().Height(28).FontSize(12).Tooltip(uiText("100% · 一个图片像素对应一个屏幕像素")).Clicked() {
			picture.zoom = 1
			picture.pan = gfx.Point{}
		}
		if ui.Button(c, uiText("缩小图片")).Icon(minusIcon).IconOnly().Ghost().Width(28).Height(28).Clicked() {
			picture.changeZoom(1 / 1.2)
		}
		label := "适应窗口"
		if picture.zoom > 0 {
			label = fmt.Sprintf("%.0f%%", picture.zoom*100)
		}
		ui.Text(c, label).FontSize(12).Muted().Width(68)
		if ui.Button(c, uiText("放大图片")).Icon(plusIcon).IconOnly().Ghost().Width(28).Height(28).Clicked() {
			picture.changeZoom(1.2)
		}
		ui.Slot(c).Grow(1)
		if ui.Button(c.Part("image-ocr"), uiText("识别文字")).Outline().Height(28).FontSize(12).Disabled(blocked).Clicked() {
			c.After(m.showImageOCR)
		}
		if ui.Button(c.Part("image-ai"), uiText("AI 识图")).Icon(aiIcon).Outline().Height(28).FontSize(12).Disabled(blocked).Clicked() {
			c.After(m.openImageAI)
		}
		ui.Text(c, uiText("滚轮缩放 · 拖动查看")).FontSize(12).Muted()
	})
	m.imageViewport(c.Part("viewport"), picture)
}

func (m *editorApp) imageViewport(c ui.C, picture *imageDocument) {
	control := ui.Control(c, uiText("图片查看区"), &picture.handlers).FillWidth().Grow(1).MinHeight(0)
	cursor := gfx.PointerCursorHand
	if picture.dragging {
		cursor = gfx.PointerCursorGrabbing
	}
	control.HitWith(control.N().ID, uiText("图片查看区"), gfx.HitOptions{Role: gfx.RoleGroup, Cursor: cursor})
	control.Draw(func(d *ui.DrawContext) {
		zoom := picture.zoom
		if zoom == 0 {
			zoom = min(1, min(d.Rect.Width/float32(picture.bitmap.Width), d.Rect.Height/float32(picture.bitmap.Height))*d.Canvas.PixelScale())
		}
		geometry := components.PaintImageView(d.Canvas, m.theme, d.Rect, components.ImageViewOptions{Bitmap: picture.bitmap, Zoom: zoom, Pan: picture.pan})
		picture.scale = geometry.Scale * d.Canvas.PixelScale()
		picture.pan = gfx.Point{X: geometry.Image.X + (geometry.Image.Width-d.Rect.Width)/2 - d.Rect.X, Y: geometry.Image.Y + (geometry.Image.Height-d.Rect.Height)/2 - d.Rect.Y}
	})
}

func (m *editorApp) imageStatus(c ui.C, t *editorTab) {
	picture := t.picture
	secondary := m.glassChromeSecondaryColor()
	ui.Slot(c).FillWidth().Height(1).Background(m.workbenchEdge())
	m.statusBarRow(c, m.theme.Card).Children(func() {
		ui.Text(c, uiText("图片 · 只读查看")).FontSize(12).Color(secondary).Grow(1)
		if picture.kind == "GIF" {
			ui.Text(c, uiText("GIF 首帧")).FontSize(12).Color(secondary)
		}
		ui.Text(c, fmt.Sprintf("%d × %d px", picture.bitmap.Width, picture.bitmap.Height)).FontSize(12).Color(secondary)
		ui.Text(c, fmt.Sprintf("%.1f KB", float64(picture.bytes)/1024)).FontSize(12).Color(secondary)
		ui.Text(c, picture.kind).FontSize(12).Color(secondary)
	})
}
