package editor

import (
	"errors"
	"fmt"
	"image"
	"runtime"
	"syscall"
	"unsafe"

	"github.com/vivaui/viva/gfx"
	"golang.org/x/sys/windows"
)

var (
	imageOLE                   = windows.NewLazySystemDLL("ole32.dll")
	imageCOMInitialize         = imageOLE.NewProc("CoInitializeEx")
	imageCOMUninitialize       = imageOLE.NewProc("CoUninitialize")
	imageCOMCreateInstance     = imageOLE.NewProc("CoCreateInstance")
	wicConvertBitmapSource     = windows.NewLazySystemDLL("windowscodecs.dll").NewProc("WICConvertBitmapSource")
	wicImagingFactoryClass     = windows.GUID{Data1: 0xcacaf262, Data2: 0x9370, Data3: 0x4615, Data4: [8]byte{0xa1, 0x3b, 0x9f, 0x55, 0x39, 0xda, 0x4c, 0x0a}}
	wicImagingFactoryInterface = windows.GUID{Data1: 0xec5ec8a9, Data2: 0xc395, Data3: 0x4314, Data4: [8]byte{0x9c, 0x77, 0x54, 0xd7, 0xa9, 0x35, 0xff, 0x70}}
	wicPremultipliedBGRA       = windows.GUID{Data1: 0x6fddc324, Data2: 0x4e03, Data3: 0x4bfe, Data4: [8]byte{0xb1, 0x85, 0x3d, 0x77, 0x76, 0x8d, 0xc9, 0x10}}
)

const (
	wicRelease                   = 2
	wicCreateDecoderFromFilename = 3
	wicCreateBitmapScaler        = 11
	wicGetFrame                  = 13
	wicGetSize                   = 3
	wicCopyPixels                = 7
	wicInitializeScaler          = 8
)

func decodeAVIFFile(path string, target image.Point) (gfx.Bitmap, error) {
	filename, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return gfx.Bitmap{}, err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	status, _, _ := imageCOMInitialize.Call(0, 0)
	if int32(status) >= 0 {
		defer imageCOMUninitialize.Call()
	} else if uint32(status) != 0x80010106 { // The UI thread may already be initialized as STA.
		return gfx.Bitmap{}, imageWICError(status)
	}
	var factory, decoder, frame uintptr
	status, _, _ = imageCOMCreateInstance.Call(uintptr(unsafe.Pointer(&wicImagingFactoryClass)), 0, 1,
		uintptr(unsafe.Pointer(&wicImagingFactoryInterface)), uintptr(unsafe.Pointer(&factory)))
	if err := imageWICError(status); err != nil {
		return gfx.Bitmap{}, err
	}
	defer callImageWIC(factory, wicRelease)
	if err := callImageWIC(factory, wicCreateDecoderFromFilename, uintptr(unsafe.Pointer(filename)), 0, windows.GENERIC_READ, 0,
		uintptr(unsafe.Pointer(&decoder))); err != nil {
		return gfx.Bitmap{}, err
	}
	defer callImageWIC(decoder, wicRelease)
	if err := callImageWIC(decoder, wicGetFrame, 0, uintptr(unsafe.Pointer(&frame))); err != nil {
		return gfx.Bitmap{}, err
	}
	defer callImageWIC(frame, wicRelease)
	var width, height uint32
	if err := callImageWIC(frame, wicGetSize, uintptr(unsafe.Pointer(&width)), uintptr(unsafe.Pointer(&height))); err != nil {
		return gfx.Bitmap{}, err
	}
	if err := validateImageSize(int(width), int(height)); err != nil {
		return gfx.Bitmap{}, err
	}
	size := fitImageSize(image.Pt(int(width), int(height)), target)
	source := frame
	if size.X != int(width) || size.Y != int(height) {
		var scaler uintptr
		if err := callImageWIC(factory, wicCreateBitmapScaler, uintptr(unsafe.Pointer(&scaler))); err != nil {
			return gfx.Bitmap{}, err
		}
		defer callImageWIC(scaler, wicRelease)
		if err := callImageWIC(scaler, wicInitializeScaler, frame, uintptr(size.X), uintptr(size.Y), 3); err != nil {
			return gfx.Bitmap{}, err
		}
		source = scaler
	}
	var converted uintptr
	status, _, _ = wicConvertBitmapSource.Call(uintptr(unsafe.Pointer(&wicPremultipliedBGRA)), source, uintptr(unsafe.Pointer(&converted)))
	if err := imageWICError(status); err != nil {
		return gfx.Bitmap{}, err
	}
	defer callImageWIC(converted, wicRelease)
	stride := size.X * 4
	pixels := make([]byte, stride*size.Y)
	if err := callImageWIC(converted, wicCopyPixels, 0, uintptr(stride), uintptr(len(pixels)), uintptr(unsafe.Pointer(&pixels[0]))); err != nil {
		return gfx.Bitmap{}, err
	}
	return gfx.Bitmap{Pix: pixels, Width: size.X, Height: size.Y, Stride: stride}, nil
}

//go:uintptrescapes
func callImageWIC(object uintptr, index int, arguments ...uintptr) error {
	vtable := *(*uintptr)(unsafe.Pointer(object))
	method := *(*uintptr)(unsafe.Pointer(vtable + uintptr(index)*unsafe.Sizeof(object)))
	status, _, _ := syscall.SyscallN(method, append([]uintptr{object}, arguments...)...)
	return imageWICError(status)
}

func imageWICError(status uintptr) error {
	if int32(status) >= 0 {
		return nil
	}
	if code := uint32(status); code == 0x88982f50 || code == 0x88982f07 {
		return errors.New(uiText("当前 Windows 缺少可用的 AVIF 图像解码器。"))
	}
	return fmt.Errorf("Windows Imaging Component (0x%08X)", uint32(status))
}
