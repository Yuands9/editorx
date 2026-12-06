// Package macwindow inspects the actual AppKit window in macOS integration tests.
package macwindow

/*
#cgo LDFLAGS: -framework AppKit -framework QuartzCore -framework WebKit
#include "probe.h"
*/
import "C"

type Sample struct {
	Number                           int
	Layers, Active, Dark, Reduced    bool
	TrafficLights, CanvasHit, WebHit bool
}

func Inspect() Sample {
	s := C.sample_editor_window()
	return Sample{int(s.number), s.layers != 0, s.active != 0, s.dark != 0, s.reduced != 0,
		s.buttons != 0, s.canvasHit != 0, s.webHit != 0}
}
