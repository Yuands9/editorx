//go:build windows || darwin

package editor

import (
	"errors"
	"image"
	"testing"

	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
)

func TestFrostedPanelsKeepReadingSurfacesSolid(t *testing.T) {
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	m.workbenchStyle = frostedWorkbench
	m.setLightMode(false)
	m.addTab(document{saved: "{\"value\": 12}", eol: "LF"}, "sample.json")
	m.ai.open = true
	backdrop := gfx.RGB(30, 46, 95)
	page := ui.NewPage(ui.PageConfig{View: m.page, Theme: &m.theme, Styles: &editorControlStyles, Background: &backdrop})
	const width, height = 1440, 800
	s, err := headless.Open(ui.Configure(page, app.Config{Width: width, Height: height}), nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	render := func(color gfx.Color) *image.RGBA {
		t.Helper()
		backdrop = color
		if err := s.Frame(); err != nil {
			t.Fatal(err)
		}
		picture, err := s.Image()
		if errors.Is(err, headless.ErrNoRenderer) {
			t.Skip("the macOS pixel check uses the vivahead build tag")
		}
		if err != nil {
			t.Fatal(err)
		}
		return picture
	}
	for _, active := range []bool{false, true} {
		m.backdropActive = active
		cool := render(gfx.RGB(30, 46, 95))
		warm := render(gfx.RGB(210, 86, 35))
		check := func(name string, x, y int, glass bool) {
			t.Helper()
			difference := int(warm.RGBAAt(x, y).R) - int(cool.RGBAAt(x, y).R)
			if glass && difference < 12 || !glass && difference != 0 {
				t.Errorf("%s at (%d,%d), backdrop=%t: %v -> %v", name, x, y, active, cool.RGBAAt(x, y), warm.RGBAAt(x, y))
			}
		}
		bounds := func(label string) gfx.Rect {
			t.Helper()
			hit, err := s.Locate(label)
			if err != nil {
				t.Fatal(err)
			}
			return hit.Bounds
		}
		prompt := bounds("textfield:AI 指令")
		check("assistant", int(prompt.X+26), int(prompt.Y-72), active)
		check("status bar", 180, height-12, active)
		compare := bounds("button:对比")
		check("JSON toolbar", int(compare.X+3), int(compare.Y+3), active)
		for _, label := range []string{"textfield:代码编辑区", "textfield:JSON 处理结果"} {
			editor := bounds(label)
			check(label, int(editor.X+editor.Width/2), int(editor.Y+editor.Height*.8), false)
		}
	}

	m.showFiles = true
	m.ai.open = false
	for _, light := range []bool{false, true} {
		for _, style := range workbenchStyles {
			m.workbenchStyle = style
			m.setLightMode(light)
			for _, step := range []struct {
				available, frame, transparentRail bool
				percent                           int
			}{
				{frame: true, percent: 100},
				{available: true},
				{available: true, frame: true},
				{available: true, frame: true, percent: 50},
				{available: true, frame: true, percent: 100},
				{available: true, frame: true, transparentRail: true, percent: 100},
			} {
				m.translucentWindowFrame = step.frame
				m.windowFrameTransparency = step.percent
				m.backdropActive = step.available && (style == frostedWorkbench || step.frame)
				m.sidebarPrefs.Transparent = step.transparentRail
				m.sidebarPrefs.Transparency = 100
				shellGlass := m.backdropActive && (!step.frame || step.percent > 0)
				panelGlass := shellGlass && style == frostedWorkbench
				cool := render(gfx.RGB(30, 46, 95))
				warm := render(gfx.RGB(210, 86, 35))
				for _, target := range []struct {
					name  string
					x, y  int
					glass bool
				}{
					{"project sidebar", 24, height / 2, panelGlass},
					{"tool rail", width - 5, height / 2, panelGlass || shellGlass && step.transparentRail},
					{"status bar", 180, height - 12, shellGlass},
				} {
					difference := int(warm.RGBAAt(target.x, target.y).R) - int(cool.RGBAAt(target.x, target.y).R)
					if (difference > 0) != target.glass {
						t.Errorf("%s with layout %q, light=%t, step %+v: backdrop contribution %d, want glass=%t",
							target.name, style, light, step, difference, target.glass)
					}
				}
			}
		}
	}
}

func TestWindowFrameTransparencySetting(t *testing.T) {
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	m.backdropActive = true
	m.showSettings(settingsAppearance)
	page := m.newWindowPage()
	const width, height = 1440, 900
	session, err := headless.Open(ui.Configure(page, app.Config{Width: width, Height: height}), nil, headless.Options{Scale: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer session.Close()
	const toggle = "半透明窗口边框"
	const label = "窗口边框透明度"
	controls := []string{toggle, "slider:" + label, "界面布局", "整窗配色", "搜索设置"}
	initial := make(map[string]gfx.Hit)
	for _, name := range controls {
		hit, err := session.Locate(name)
		if err != nil {
			t.Fatal(err)
		}
		initial[name] = hit
	}
	checkLayout := func() {
		t.Helper()
		for _, name := range controls {
			hit, err := session.Locate(name)
			if err != nil || hit.ID != initial[name].ID || hit.Bounds != initial[name].Bounds {
				t.Fatalf("%s changed identity or bounds after toggling the frame: %v -> %v, %v", name, initial[name].Bounds, hit.Bounds, err)
			}
		}
	}
	if !initial["slider:"+label].Disabled {
		t.Fatal("the slider should be disabled until the frame is enabled")
	}
	if err := session.ClickLabel(toggle); err != nil {
		t.Fatal(err)
	}
	checkLayout()
	slider, err := session.Locate("slider:" + label)
	if err != nil || slider.Disabled {
		t.Fatalf("enabling the frame should enable its slider: %v", err)
	}
	if err := session.Click(slider.Bounds.X+slider.Bounds.Width*.25, slider.Bounds.Y+slider.Bounds.Height/2); err != nil {
		t.Fatal(err)
	}
	preferences, err := readApplicationPreferences(m.dataDirectory)
	if err != nil || !preferences.TranslucentWindowFrame || preferences.WindowFrameTransparency >= 40 || preferences.WindowFrameTransparency <= 10 {
		t.Fatalf("the slider did not save the chosen percentage: %d, %v", preferences.WindowFrameTransparency, err)
	}
	tint := m.workbenchShell()
	bands := 0
	workspace := gfx.Rect{X: editorWindowEdge, Y: editorTitlebarHeight, Width: width - 2*editorWindowEdge, Height: height - editorTitlebarHeight - editorWindowEdge}
	var tintedWorkspace bool
	for _, shape := range session.Snapshot().Primitives {
		if shape.Color != tint {
			continue
		}
		if shape.Bounds == workspace {
			tintedWorkspace = true
		}
		if shape.Bounds.Width == editorWindowEdge || shape.Bounds.Height == editorWindowEdge || shape.Bounds.Height == editorTitlebarHeight {
			bands++
		}
	}
	if bands != 4 || !tintedWorkspace {
		t.Fatalf("expected the frame and workspace to share alpha %.2f, got %d frame bands, workspace tinted=%v", tint.Alpha, bands, tintedWorkspace)
	}
	if session.Snapshot().Focused != slider.ID {
		t.Fatal("the slider should retain focus after adjustment")
	}
	for _, key := range []string{"Home", "End"} {
		if err := session.Keys(key); err != nil {
			t.Fatal(err)
		}
		saved, err := readApplicationPreferences(m.dataDirectory)
		want := 0
		if key == "End" {
			want = 100
		}
		if err != nil || saved.WindowFrameTransparency != want || saved.forMode(true).WindowFrameTransparency != want {
			t.Fatalf("%s should save %d%% for both modes, got %d%%, %v", key, want, saved.WindowFrameTransparency, err)
		}
	}
	if err := session.ClickLabel(toggle); err != nil {
		t.Fatal(err)
	}
	checkLayout()
	slider, err = session.Locate("slider:" + label)
	if err != nil || !slider.Disabled || slider.Range.Now != 100 {
		t.Fatalf("disabling the frame should retain the chosen percentage: %+v, %v", slider.Range, err)
	}
}

func TestWindowFrameTransparencyDefaults(t *testing.T) {
	for _, fixture := range []struct {
		json string
		want int
	}{
		{`{"translucentWindowFrame":true}`, defaultApplicationPreferences().WindowFrameTransparency},
		{`{"windowFrameTransparency":-1}`, 0},
		{`{"windowFrameTransparency":101}`, 100},
	} {
		preferences, err := decodeApplicationPreferences([]byte(fixture.json))
		if err != nil || preferences.WindowFrameTransparency != fixture.want {
			t.Fatalf("decoding %s got %d, %v, want %d", fixture.json, preferences.WindowFrameTransparency, err, fixture.want)
		}
	}
}

func TestFrostedTitlebarSharesShellTint(t *testing.T) {
	m := newEditorApp()
	m.workbenchStyle, m.backdropActive = frostedWorkbench, true
	for _, light := range []bool{false, true} {
		m.setLightMode(light)
		page := m.newWindowPage()
		session, err := headless.Open(ui.Configure(page, app.Config{Width: 1000, Height: 640}), nil, headless.Options{Scale: 1})
		if err != nil {
			t.Fatal(err)
		}
		title, body := false, false
		for _, shape := range session.Snapshot().Primitives {
			if shape.Bounds.X == 0 && shape.Bounds.Y == 0 && shape.Bounds.Width == 1000 && shape.Bounds.Height == 640 && shape.Color.Alpha == 1 {
				t.Fatalf("opaque full-window background hides the native material, light=%v", light)
			}
			if shape.Color == m.workbenchShell() {
				title = title || (shape.Bounds.Width == 1000 && shape.Bounds.Y == 0 && shape.Bounds.Height == editorTitlebarHeight)
				body = body || (shape.Bounds.Width == 1000-2*editorWindowEdge && shape.Bounds.Y == editorTitlebarHeight && shape.Bounds.Height > 500)
			}
		}
		session.Close()
		if !title || !body {
			t.Fatalf("title bar and shell should share the frosted tint, light=%v title=%v body=%v", light, title, body)
		}
	}
}
