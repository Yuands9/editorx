//go:build darwin && cgo

package editor

/*
#cgo LDFLAGS: -framework CoreFoundation -framework CoreGraphics -framework ImageIO
#include <CoreFoundation/CoreFoundation.h>
#include <CoreGraphics/CoreGraphics.h>
#include <ImageIO/ImageIO.h>
#include <stdlib.h>
#include <string.h>

static CGImageSourceRef editorxOpenAVIF(const char *path) {
    CFURLRef url = CFURLCreateFromFileSystemRepresentation(NULL, (const UInt8 *)path, strlen(path), false);
    if (!url) return NULL;
    CGImageSourceRef source = CGImageSourceCreateWithURL(url, NULL);
    CFRelease(url);
    return source;
}

static bool editorxAVIFSize(CGImageSourceRef source, int *width, int *height) {
    CFDictionaryRef props = CGImageSourceCopyPropertiesAtIndex(source, 0, NULL);
    if (!props) return false;
    CFNumberRef w = CFDictionaryGetValue(props, kCGImagePropertyPixelWidth);
    CFNumberRef h = CFDictionaryGetValue(props, kCGImagePropertyPixelHeight);
    bool valid = w && h && CFNumberGetValue(w, kCFNumberIntType, width) && CFNumberGetValue(h, kCFNumberIntType, height);
    CFRelease(props);
    return valid;
}

static CGImageRef editorxAVIFThumbnail(CGImageSourceRef source, int edge) {
    CFNumberRef pixelLimit = CFNumberCreate(NULL, kCFNumberIntType, &edge);
    if (!pixelLimit) return NULL;
    const void *keys[] = {kCGImageSourceCreateThumbnailFromImageAlways, kCGImageSourceCreateThumbnailWithTransform, kCGImageSourceThumbnailMaxPixelSize};
    const void *values[] = {kCFBooleanTrue, kCFBooleanTrue, pixelLimit};
    CFDictionaryRef options = CFDictionaryCreate(NULL, keys, values, 3, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
    CFRelease(pixelLimit);
    if (!options) return NULL;
    CGImageRef result = CGImageSourceCreateThumbnailAtIndex(source, 0, options);
    CFRelease(options);
    return result;
}

static bool editorxDrawAVIF(CGImageRef image, void *pixels, size_t width, size_t height, size_t stride) {
    CGColorSpaceRef space = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
    if (!space) return false;
    CGContextRef context = CGBitmapContextCreate(pixels, width, height, 8, stride, space,
                                                kCGBitmapByteOrder32Little | kCGImageAlphaPremultipliedFirst);
    CGColorSpaceRelease(space);
    if (!context) return false;
    CGContextDrawImage(context, CGRectMake(0, 0, width, height), image);
    CGContextRelease(context);
    return true;
}
*/
import "C"

import (
	"image"
	"unsafe"

	"github.com/vivaui/viva/gfx"
)

func decodeAVIFFile(path string, target image.Point) (gfx.Bitmap, error) {
	file := C.CString(path)
	defer C.free(unsafe.Pointer(file))
	source := C.editorxOpenAVIF(file)
	if source == 0 {
		return gfx.Bitmap{}, errAVIFUnsupported()
	}
	defer C.CFRelease(C.CFTypeRef(source))
	var rawWidth, rawHeight C.int
	if !C.editorxAVIFSize(source, &rawWidth, &rawHeight) {
		return gfx.Bitmap{}, errAVIFUnsupported()
	}
	width, height := int(rawWidth), int(rawHeight)
	if err := validateImageSize(width, height); err != nil {
		return gfx.Bitmap{}, err
	}
	edge := max(width, height)
	if target.X > 0 && target.Y > 0 {
		edge = min(edge, target.X, target.Y)
	}
	thumbnail := C.editorxAVIFThumbnail(source, C.int(edge))
	if thumbnail == 0 {
		return gfx.Bitmap{}, errAVIFUnsupported()
	}
	defer C.CGImageRelease(thumbnail)
	width, height = int(C.CGImageGetWidth(thumbnail)), int(C.CGImageGetHeight(thumbnail))
	if err := validateImageSize(width, height); err != nil {
		return gfx.Bitmap{}, err
	}
	stride := width * 4
	pixels := make([]byte, stride*height)
	if !C.editorxDrawAVIF(thumbnail, unsafe.Pointer(&pixels[0]), C.size_t(width), C.size_t(height), C.size_t(stride)) {
		return gfx.Bitmap{}, errAVIFUnsupported()
	}
	return gfx.Bitmap{Pix: pixels, Width: width, Height: height, Stride: stride}, nil
}
