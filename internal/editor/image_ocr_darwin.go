package editor

/*
#cgo LDFLAGS: -framework Vision -framework CoreGraphics
#include <stdlib.h>
void *editorOCRRequest(void);
char *editorOCR(void *request, const unsigned char *pixels, int width, int height, int *failed);
void editorCancelOCR(void *request);
void editorReleaseOCR(void *request);
*/
import "C"
import (
	"context"
	"errors"
	"github.com/vivaui/viva/gfx"
	"time"
	"unsafe"
)

func recognizeImageText(ctx context.Context, _ string, bitmap gfx.Bitmap) (string, error) {
	pixels, w, h, err := imageOCRPixels(ctx, bitmap)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	request := C.editorOCRRequest()
	if request == nil {
		return "", errors.New("无法初始化系统文字识别")
	}
	defer C.editorReleaseOCR(request)
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { C.editorCancelOCR(request); close(done) })
	var failed C.int
	result := C.editorOCR(request, (*C.uchar)(unsafe.Pointer(&pixels[0])), C.int(w), C.int(h), &failed)
	if !stop() {
		<-done
	}
	defer C.free(unsafe.Pointer(result))
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if failed != 0 || result == nil {
		return "", errors.New("系统文字识别失败：" + C.GoString(result))
	}
	return C.GoString(result), nil
}
