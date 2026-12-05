package windows

import (
	"bytes"
	"errors"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/internal/platform"
)

func TestSharedGridPictureSurvivesIdleTrim(t *testing.T) {
	clear := platform.Color{Alpha: 1}
	open := func() *Offscreen {
		t.Helper()
		window, err := NewOffscreen(208, 96, 2, clear)
		if errors.Is(err, platform.ErrNoGraphics) {
			t.Skip(err)
		}
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(window.Close)
		return window
	}
	shared, separate := open(), open()
	separate.renderer.noLabelPictures = true
	labels := []platform.TextLabel{
		{
			X: 5, Y: 3, Width: 116, Height: 18, FontSize: 14, CellWidth: 8, Mono: true,
			Value: "alpha=123", Color: platform.Color{Red: 1, Green: 1, Blue: 1, Alpha: 1},
			Runs: []gfx.TextRun{
				{Bytes: 6, Cells: 6, Color: gfx.Color{Green: 1, Alpha: 1}},
				{Column: 6, Bytes: 3, Cells: 3, Color: gfx.Color{Red: 1, Alpha: 1}, Underline: true},
			},
		},
		{X: 5, Y: 28},
	}
	labels[1] = labels[0]
	labels[1].Y = 28
	checkPixels := func() {
		t.Helper()
		for _, window := range []*Offscreen{shared, separate} {
			if err := window.Set(nil, labels); err != nil {
				t.Fatal(err)
			}
		}
		left, err := shared.Image()
		if err != nil {
			t.Fatal(err)
		}
		right, err := separate.Image()
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(left.Pix, right.Pix) {
			t.Fatal("sharing grid textures changed the rendered pixels")
		}
	}
	checkPixels()
	renderer := &shared.renderer
	first, second := &renderer.labels[renderer.labelFrame[0]], &renderer.labels[renderer.labelFrame[1]]
	if first.picture == nil || first.picture != second.picture || renderer.labelRebuilds != 1 {
		t.Fatalf("identical rows did not share a single upload: %d", renderer.labelRebuilds)
	}
	view, device := first.view, renderer.device
	renderer.trim()
	if renderer.direct != nil || renderer.device != device || first.view != view || second.view != view {
		t.Fatal("idle trim did not keep the active picture and release the rasterizer")
	}
	checkPixels()
	if renderer.direct != nil || renderer.labelRebuilds != 1 {
		t.Fatal("presenting the same labels recreated the rasterizer")
	}
	labels[0].Runs = append([]gfx.TextRun(nil), labels[0].Runs...)
	labels[0].Runs[1].Color = gfx.Color{Blue: 1, Alpha: 1}
	checkPixels()
	if first.texture == second.texture || renderer.direct == nil {
		t.Fatal("changing one row's colors did not generate its own texture")
	}
}
