package editor

import (
	"runtime/debug"
	"sync"
	"time"

	"github.com/vivaui/viva/app"
)

var editorMemoryReclaim struct {
	sync.Mutex
	timer *time.Timer
}

const closedTextCollectionThreshold = 512 << 10

func (m *editorApp) releaseClosedTabText(tab *editorTab) {
	if m.nativeWindow == nil ||
		tab.largeText == nil && tab.source.text.RuneCount()+tab.result.text.RuneCount()+tab.comparison.text.RuneCount() < closedTextCollectionThreshold {
		return
	}
	releaseUnusedEditorMemory()
}

func releaseUnusedEditorMemory() {
	if engine, ok := app.PlatformTextEngine().(interface{ TrimLongTextLayouts() }); ok {
		engine.TrimLongTextLayouts()
	}
	// Coalesce closures and let the old frame and cancelled effects release their references.
	editorMemoryReclaim.Lock()
	defer editorMemoryReclaim.Unlock()
	if editorMemoryReclaim.timer == nil {
		editorMemoryReclaim.timer = time.AfterFunc(500*time.Millisecond, debug.FreeOSMemory)
	} else {
		editorMemoryReclaim.timer.Reset(500 * time.Millisecond)
	}
}
