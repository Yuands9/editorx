package editor

import (
	"errors"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
)

func TestWorkbenchBackgroundSelectionAndTransparency(t *testing.T) {
	m := newTestEditorWithDocument()
	m.dataDirectory = t.TempDir()
	m.setLightMode(false)
	m.showSettings(settingsAppearance)
	session := openTestSession(t, m)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(session.Resize(1360, 1100))
	path := filepath.Join(m.dataDirectory, "背景图.png")
	file, err := os.Create(path)
	check(err)
	picture := image.NewRGBA(image.Rect(0, 0, 32, 16))
	draw.Draw(picture, picture.Bounds(), image.NewUniform(color.RGBA{R: 220, G: 40, B: 20, A: 255}), image.Point{}, draw.Src)
	check(png.Encode(file, picture))
	check(file.Close())
	check(session.Driver().QueueOpenFiles([]string{path}, nil))
	check(session.ClickLabel("button:选择图片"))
	check(session.WaitFor(func(app.Snapshot) bool {
		return m.workbenchBackground.bitmap.Width == 32 && m.workbenchBackground.preferences.Path == path
	}, 3*time.Second))
	saved, err := readApplicationPreferences(m.dataDirectory)
	check(err)
	want := workbenchBackgroundPreferences{Path: path, Transparency: defaultBackgroundTransparency}
	if saved.WorkbenchBackground != want || saved.forMode(true).WorkbenchBackground.Path != "" {
		t.Fatal("the initial image and transparency should be saved for the active mode")
	}
	m.closeSettings()
	check(session.Frame())
	checkWallpaper := func(points ...image.Point) {
		t.Helper()
		labels := session.Snapshot().Labels
		index := slices.IndexFunc(labels, func(label app.Label) bool {
			return label.BitmapID == m.workbenchBackground.bitmap.ID
		})
		if index < 0 {
			t.Fatal("the window did not draw the selected wallpaper")
		}
		b := labels[index].Bounds
		bounds := image.Rect(int(b.X), int(b.Y), int(b.Right()), int(b.Bottom()))
		frame, err := session.Image()
		if err != nil && !errors.Is(err, headless.ErrNoRenderer) {
			t.Fatal(err)
		}
		for _, point := range points {
			if !point.In(bounds) {
				t.Fatalf("the wallpaper bounds %v do not cover %v", bounds, point)
			}
			if frame != nil {
				red, green, _, _ := frame.At(point.X, point.Y).RGBA()
				if red <= green+3000 {
					t.Fatalf("the configured image was not visible at %v", point)
				}
			}
		}
	}
	checkWallpaper(image.Pt(900, 550), image.Pt(100, 590), image.Pt(1340, 620))
	m.showSettings(settingsAppearance)
	check(session.Frame())
	checkWallpaper(image.Pt(100, 720), image.Pt(1230, 710))
	check(session.Driver().QueueOpenFiles([]string{filepath.Join(m.dataDirectory, "missing.png")}, nil))
	check(session.ClickLabel("button:选择图片"))
	check(session.WaitFor(func(app.Snapshot) bool { return m.workbenchBackground.problem != "" }, 3*time.Second))
	if m.workbenchBackground.preferences != want || m.workbenchBackground.bitmap.Width != 32 {
		t.Fatal("a failed image selection replaced the previously loaded image")
	}
	check(session.ClickLabel("slider:背景图透明度"))
	check(session.Driver().Key(gfx.KeyEnd, 0))
	check(session.Frame())
	saved, err = readApplicationPreferences(m.dataDirectory)
	check(err)
	if saved.WorkbenchBackground.Transparency != 100 {
		t.Fatal("keyboard changes to background transparency did not persist")
	}
	check(session.ClickLabel("button:移除图片"))
	check(session.Frame())
	saved, err = readApplicationPreferences(m.dataDirectory)
	check(err)
	if saved.WorkbenchBackground.Path != "" || m.workbenchBackground.bitmap.Width != 0 {
		t.Fatal("removing the background should clear its setting and cached pixels")
	}
}
