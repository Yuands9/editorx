package editor

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Yuands9/editorx/internal/editor/testdata/macwindow"
	"github.com/vivaui/viva/app"
)

func TestNativeMacWindowBackdrop(t *testing.T) {
	if os.Getenv("VIVA_NATIVE_SMOKE") != "1" {
		t.Skip("native AppKit backdrop test is opt-in")
	}
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	path := filepath.Join(m.dataDirectory, "material.xmind")
	writeMindMapFixture(t, path, "content.json", nativeMindMap)
	m.load(path)
	steps := []struct {
		style        string
		frame, light bool
		percent      int
	}{
		{"", false, false, 0}, {"", true, false, 0}, {"", true, false, 50},
		{"", true, true, 100}, {frostedWorkbench, false, false, 100}, {"", false, true, 100},
	}
	var failure error
	index := 0
	stop := make(chan struct{})
	defer close(stop)
	err := runNativeTestApplication(func(application *app.Application) error {
		if err := openEditorWindow(application, m); err != nil {
			return err
		}
		original, valid := m.nativeWindow.Frame()
		if !valid {
			return fmt.Errorf("cannot read the AppKit window frame")
		}
		windowNumber := 0
		applied, queried := false, false
		deadline := time.Now().Add(35 * time.Second)
		finish := func(err error) {
			failure = err
			m.releaseWindowState()
			application.Quit()
		}
		go func() {
			ticker := time.NewTicker(80 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-stop:
					return
				case <-ticker.C:
					application.Post(func() {
						if failure != nil || index == len(steps) {
							return
						}
						step := steps[index]
						probe := macwindow.Inspect()
						if time.Now().After(deadline) {
							finish(fmt.Errorf("step %+v, AppKit %+v, preview %+v", step, probe, m.active.preview.position))
							return
						}
						if !applied {
							m.translucentWindowFrame, m.windowFrameTransparency = step.frame, step.percent
							m.workbenchStyle = step.style
							m.setLightMode(step.light)
							m.invalidator.Invalidate()
							applied = true
							return
						}
						active := (step.frame || step.style == frostedWorkbench) && !probe.Reduced
						if !probe.Layers || !probe.TrafficLights || !probe.CanvasHit || !probe.WebHit ||
							probe.Active != active || m.backdropActive != active || (active && probe.Dark == step.light) {
							return
						}
						if windowNumber == 0 {
							windowNumber = probe.Number
						}
						frame, ok := m.nativeWindow.Frame()
						if !ok || frame != original || probe.Number != windowNumber {
							finish(fmt.Errorf("frame or window changed at %+v: %v -> %v", step, original, frame))
							return
						}
						wantAlpha := 1.0
						if active && step.frame {
							wantAlpha -= float64(step.percent) / 100
						} else if active {
							wantAlpha = .38
						}
						if math.Abs(float64(m.workbenchShell().Alpha)-wantAlpha) > .001 {
							finish(fmt.Errorf("step %+v, expected shell alpha %.2f", step, wantAlpha))
							return
						}
						preview := m.active.preview
						if !preview.ready {
							return
						}
						if index == 2 && !queried {
							preview.view.Eval("(() => {" + checkNativeMindMap + "})()")
							queried = true
							return
						}
						if index >= 2 && (preview.position.Sheet != "1" || preview.position.Zoom != 110) {
							return
						}
						t.Logf("frame=%t, frosted=%t, light=%t, transparency=%d%%, native material=%t, Reduce Transparency=%t", step.frame, step.style == frostedWorkbench, step.light, step.percent, probe.Active, probe.Reduced)
						index++
						applied = false
						if index == len(steps) {
							finish(nil)
						}
					})
				}
			}
		}()
		return nil
	})
	if err != nil || failure != nil || index != len(steps) {
		t.Fatalf("native macOS backdrop: %v, %v, completed %d/%d", err, failure, index, len(steps))
	}
}
