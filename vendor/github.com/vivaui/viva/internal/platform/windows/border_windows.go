package windows

import (
	"math"
	"unsafe"

	"github.com/vivaui/viva/internal/platform"
)

const (
	// dwmBorderColor is DWMWA_BORDER_COLOR, Windows 11 21H2 (build 22000) and
	// later. The system draws a window's border in this color; without one it
	// blends the border with what is behind the window.
	dwmBorderColor  = 34
	dwmCaptionColor = 35
	dwmTextColor    = 36
	// dwmColorDefault is DWMWA_COLOR_DEFAULT: the system's own border color.
	dwmColorDefault = 0xFFFFFFFF
	dwmColorNone    = 0xFFFFFFFE
)

// colorRef is a color as the COLORREF DwmSetWindowAttribute takes, a
// 0x00BBGGRR word. Components outside 0..1 clamp to the nearest byte.
func colorRef(color platform.Color) uint32 {
	channel := func(value float64) uint32 {
		return uint32(math.Round(min(max(value, 0), 1) * 255))
	}
	return channel(color.Red) | channel(color.Green)<<8 | channel(color.Blue)<<16
}

// applyBorderColor keeps the submitted window edge and any native caption
// continuous. Material-backed and high-contrast windows keep system colors.
func (state *windowState) applyBorderColor() {
	if state.window == 0 {
		return
	}
	titled := state.config.WindowMode == platform.WindowTitled && !state.customTitlebar
	systemColors := state.backdropActive || state.backdropPolicy.highContrast
	value, colored := windowBorderColor(state.config, state.customFrame(), systemColors)
	drawnEdge := state.customTitlebar || (state.customFrame() && state.backdropActive && state.config.WindowBorderColor != nil)
	if drawnEdge && !state.backdropPolicy.highContrast {
		// The application draws this edge with the same tint as its caption.
		value, colored = dwmColorNone, true
	}
	if !colored && !state.borderColored {
		return
	}
	if state.borderColored == colored && state.borderColor == value {
		return
	}
	state.borderColored, state.borderColor = colored, value
	dwmSetWindowAttribute.Call(state.window, dwmBorderColor, uintptr(unsafe.Pointer(&value)), unsafe.Sizeof(value))
	if titled {
		text := uint32(dwmColorDefault)
		if colored {
			text = captionTextColor(value)
		}
		dwmSetWindowAttribute.Call(state.window, dwmCaptionColor, uintptr(unsafe.Pointer(&value)), unsafe.Sizeof(value))
		dwmSetWindowAttribute.Call(state.window, dwmTextColor, uintptr(unsafe.Pointer(&text)), unsafe.Sizeof(text))
	}
}

func windowBorderColor(config platform.Config, customFrame, systemColors bool) (uint32, bool) {
	if systemColors || !customFrame && (config.WindowMode != platform.WindowTitled || config.WindowBorderColor == nil) {
		return dwmColorDefault, false
	}
	color := config.ClearColor
	if config.WindowBorderColor != nil {
		color = config.WindowBorderColor()
	}
	if color.Alpha < 1 {
		return dwmColorDefault, false
	}
	return colorRef(color), true
}

func captionTextColor(color uint32) uint32 {
	linear := func(value uint8) float64 {
		channel := float64(value) / 255
		if channel <= .04045 {
			return channel / 12.92
		}
		return math.Pow((channel+.055)/1.055, 2.4)
	}
	luminance := .2126*linear(uint8(color)) + .7152*linear(uint8(color>>8)) + .0722*linear(uint8(color>>16))
	if luminance >= .179 {
		return 0x00000000
	}
	return 0x00FFFFFF
}
