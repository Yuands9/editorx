package editor

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Yuands9/editorx/internal/todox/todo"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
)

func TestWorkbenchBorderlessGitAndTodoXPanels(t *testing.T) {
	for _, light := range []bool{false, true} {
		name := "dark"
		if light {
			name = "light"
		}
		t.Run(name, func(t *testing.T) {
			m := newEditorApp()
			m.dataDirectory = t.TempDir()
			m.tools.gitOpen = true
			m.setLightMode(light)
			session := openTestSession(t, m)
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			applyLayout := func(style string) {
				m.workbenchStyle = style
				m.setLightMode(light)
				check(session.Frame())
			}
			frameCount := func() int {
				return workbenchFrameCount(session.Snapshot(), m.theme.Border, 200)
			}
			check(session.Frame())
			if frameCount() == 0 || !session.HasText("打开仓库中的文件或添加项目以查看 Git 状态") {
				t.Fatal("default Git sidebar header was not shown")
			}
			applyLayout(flushWorkbench)
			if frames := frameCount(); frames != 0 {
				t.Fatalf("borderless Git sidebar still paints %d panel edges", frames)
			}
			if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" && !light {
				check(session.Screenshot(filepath.Join(preview, "borderless-git.png")))
			}

			m.todoXEnabled = true
			m.localTodoWorkbench.current = &todoXSnapshot{tasks: []todo.Task{
				{ID: 1, Title: "测试待办", Due: time.Now().Format(todo.DateLayout)},
			}}
			m.openTodoXPanel()
			applyLayout("")
			if frameCount() < 2 {
				t.Fatal("default TodoX tab strip and task frame were not shown")
			}
			applyLayout(flushWorkbench)
			if frames := frameCount(); frames != 0 {
				t.Fatalf("borderless TodoX still paints %d panel edges", frames)
			}
			_, err := session.Locate("tab:列表")
			check(err)
			_, err = session.Locate("button:测试待办")
			check(err)
			if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" && !light {
				check(session.Screenshot(filepath.Join(preview, "borderless-todox.png")))
			}
		})
	}
}

func workbenchFrameCount(snapshot app.Snapshot, color gfx.Color, minimumWidth float32) int {
	count := 0
	for _, shape := range snapshot.Primitives {
		if shape.Color != color {
			continue
		}
		width := shape.Bounds.Width
		if shape.Kind == app.TrianglePrimitive {
			width = max(shape.Points[0].X, shape.Points[1].X, shape.Points[2].X) -
				min(shape.Points[0].X, shape.Points[1].X, shape.Points[2].X)
		}
		if width > minimumWidth {
			count++
		}
	}
	return count
}

func TestWorkbenchBorderlessSettingsFrames(t *testing.T) {
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	m.setLightMode(false)
	m.showSettings(settingsSidebar)
	session := openTestSession(t, m)
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	frameCount := func() int {
		return workbenchFrameCount(session.Snapshot(), m.theme.Border, 280)
	}
	if frameCount() == 0 {
		t.Fatal("default sidebar settings have no frames to compare")
	}
	m.appSettings.draft.WorkbenchStyle = flushWorkbench
	m.saveApplicationSettings()
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if frames := frameCount(); frames != 0 {
		t.Fatalf("borderless sidebar settings still paint %d frames", frames)
	}
	if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
		if err := session.Screenshot(filepath.Join(preview, "settings-borderless-sidebar.png")); err != nil {
			t.Fatal(err)
		}
	}
	for _, section := range []string{settingsAppearance, settingsEditor, settingsAbout} {
		if err := session.ClickLabel("button:" + section); err != nil {
			t.Fatal(err)
		}
		if frames := frameCount(); frames != 0 {
			t.Fatalf("borderless %s settings still paint %d frames", section, frames)
		}
	}
}

func TestWorkbenchFloatingLayoutKeepsFullEditorHeight(t *testing.T) {
	for _, ide := range []bool{false, true} {
		m := newEditorApp()
		if ide {
			m = newIDEEditorApp()
		}
		m.addTab(document{saved: "first line\nsecond line", eol: "LF"}, "sample.txt")
		session := openTestSession(t, m)
		before, err := session.Locate("textfield:代码编辑区")
		if err != nil {
			t.Fatal(err)
		}
		m.workbenchStyle = floatingWorkbench
		m.setLightMode(false)
		if err := session.Frame(); err != nil {
			t.Fatal(err)
		}
		after, err := session.Locate("textfield:代码编辑区")
		if err != nil {
			t.Fatal(err)
		}
		if after.Bounds.Height+2 < before.Bounds.Height {
			t.Fatalf("floating layout takes room below the editor: %v → %v", before.Bounds, after.Bounds)
		}
		if _, err := session.Locate("button:构建任务…"); err == nil {
			t.Fatal("floating layout still shows its extra build button")
		}
	}
}

func TestWorkbenchStylesShareAccentAcrossModes(t *testing.T) {
	store, err := openSessionStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	preferences, err := readApplicationPreferences(store.directory)
	if err != nil {
		t.Fatal(err)
	}
	preferences.ShowTrayIcon = false
	desktop := &editorDesktop{store: store, preferences: preferences}
	editor, ide := newEditorApp(), newIDEEditorApp()
	for _, window := range []*editorApp{editor, ide} {
		store.attach(window)
		window.desktop = desktop
		window.applyModePreferences(preferences.forMode(window.ide != nil))
	}
	session := openTestSession(t, editor)
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	click := func(label string) {
		t.Helper()
		check(session.ClickLabel(label))
	}
	check(session.Resize(1300, 850))
	click("button:设置")
	for _, style := range workbenchStyles[1:] {
		click("combobox:界面布局")
		click("option:" + workbenchStyleLabel(style))
		if editor.workbenchStyle != style || ide.workbenchStyle != style {
			t.Fatalf("style %q was not applied to both windows", style)
		}
	}
	click("combobox:整窗配色")
	click("option:星夜蓝")
	click("青绿")
	wantPreset := gfx.RGB(34, 139, 114)
	if editor.theme.Primary != wantPreset || ide.theme.Primary != wantPreset {
		t.Fatal("preset accent was not applied to both windows")
	}
	click("button:自定义")
	click("textfield:自定义强调色")
	check(session.Type("oops"))
	click("button:应用强调色")
	if !editor.appSettings.accentField.Invalid || desktop.preferences.WorkbenchAccent != "#228B72" {
		t.Fatal("invalid custom color replaced the saved accent")
	}
	editor.appSettings.accentField.SetText("#4d2a90")
	check(session.Frame())
	click("button:应用强调色")
	saved, err := readApplicationPreferences(store.directory)
	check(err)
	wantCustom := gfx.RGB(77, 42, 144)
	if saved.WorkbenchStyle != classicWorkbench || saved.WorkbenchAccent != "#4D2A90" ||
		saved.WorkbenchPalette != "midnight-blue" || saved.IDE.WorkbenchPalette != "" ||
		editor.theme.Primary != wantCustom || ide.theme.Primary != wantCustom ||
		saved.Theme != themeSystem || saved.IDE.Theme != themeSystem {
		t.Fatalf("unexpected restored appearance: %q, %q, %q, %q", saved.WorkbenchStyle, saved.WorkbenchAccent, saved.Theme, saved.IDE.Theme)
	}
	click("button:浅色")
	if !editor.light || editor.theme != styledWorkbenchTheme(classicWorkbench, "midnight-blue", "#4D2A90", true) {
		t.Fatal("changing the appearance changed the layout, color scheme, or accent")
	}
	click("button:默认配色")
	if editor.workbenchAccent != "" || ide.workbenchAccent != "" ||
		editor.theme != styledWorkbenchTheme(classicWorkbench, "midnight-blue", "", true) {
		t.Fatal("resetting the accent did not restore the selected palette's accent")
	}
	click("button:关闭设置")
	editor.load(filepath.Join(store.directory, "draft.md"))
	check(session.Frame())
	if _, err := session.Locate("button:新建"); err != nil {
		t.Fatalf("classic toolbar missing: %v", err)
	}
}

func TestWorkbenchStyleColorsAndNativeMaterial(t *testing.T) {
	for _, light := range []bool{false, true} {
		theme := styledWorkbenchTheme("", "", "", light)
		for _, color := range []gfx.Color{theme.Background, theme.Card, theme.CardElevated, theme.Muted, theme.Popover, theme.Border, theme.Hover} {
			if color.Red != color.Green || color.Green != color.Blue {
				t.Fatalf("default workbench surface is tinted, light=%t: %+v", light, color)
			}
		}
		blue := styledWorkbenchTheme("", "midnight-blue", "", light).Card
		if blue.Blue <= blue.Red {
			t.Fatalf("Midnight Blue lost its blue tint, light=%t: %+v", light, blue)
		}
		for _, palette := range workbenchPaletteIDs {
			theme := styledWorkbenchTheme("", palette, "", light)
			closed := dropdownRecipe(theme, gfx.State{}, false)
			hover := dropdownRecipe(theme, gfx.State{Hovered: true}, false)
			opened := dropdownRecipe(theme, gfx.State{Open: true, Hovered: true}, false)
			focused := dropdownRecipe(theme, gfx.State{FocusVisible: true}, false)
			borderContrast := workbenchContrast(closed.Surface.Border, closed.Surface.Fill)
			if closed.Surface.Fill.Alpha != 1 || borderContrast < 1.4 || borderContrast >= 2.5 ||
				workbenchContrast(hover.Surface.Border, hover.Surface.Fill) <= borderContrast ||
				workbenchContrast(closed.Chevron, closed.Surface.Fill) < 4.5 ||
				opened.Surface.Border != theme.Ring || focused.Surface.Border != theme.Ring {
				t.Fatalf("unexpected dropdown contrast %.2f, palette=%q light=%t", borderContrast, palette, light)
			}
		}
	}
	for _, style := range workbenchStyles {
		for _, light := range []bool{false, true} {
			for _, accent := range []string{"#000000", "#FFFFFF", "#22AA70"} {
				theme := styledWorkbenchTheme(style, "", accent, light)
				if workbenchContrast(theme.Primary, theme.PrimaryForeground) < 4.5 ||
					workbenchContrast(theme.Selection, theme.SelectionForeground) < 4.5 ||
					workbenchContrast(theme.Ring, theme.Background) < 4.5 || workbenchContrast(theme.Ring, theme.Card) < 4.5 {
					t.Fatalf("unreadable contrast: %q, light=%v, %s", style, light, accent)
				}
			}
		}
	}
	m := newEditorApp()
	m.workbenchStyle = frostedWorkbench
	m.setLightMode(true)
	if m.workbenchBackdrop() != (app.BackdropStyle{Kind: app.BackdropAcrylic}) || m.workbenchShell().Alpha != 1 {
		t.Fatal("frosted style must request a light native material and paint a solid fallback")
	}
	m.setLightMode(false)
	m.backdropActive = true
	if m.workbenchBackdrop() != (app.BackdropStyle{Kind: app.BackdropAcrylic, Dark: true}) ||
		m.workbenchShell().Alpha >= 1 || m.theme.Background.Alpha != 1 {
		t.Fatal("native Acrylic must show through the shell while the document background stays opaque")
	}
	m.workbenchStyle = flushWorkbench
	if m.workbenchBackdrop().Kind != app.BackdropNone || m.workbenchShell().Alpha != 1 {
		t.Fatal("switching styles must restore a solid shell and release Acrylic")
	}
	m.workbenchStyle = ""
	m.translucentWindowFrame = true
	m.windowFrameTransparency = 60
	opacity := 1 - float32(m.windowFrameTransparency)/100
	backdrop := app.BackdropAcrylic
	if usesMacGlass {
		opacity = .4 + .6*(opacity*opacity)
		backdrop = app.BackdropMacTranslucent
	}
	if m.workbenchBackdrop() != (app.BackdropStyle{Kind: backdrop, Dark: true}) ||
		m.nativeGlassActive() || m.workbenchShell() != m.theme.Card.WithAlpha(opacity) || m.workbenchWindowBorder().Alpha != 0 {
		t.Fatal("the frame transparency should expose the platform material through the default workspace")
	}
	m.backdropActive = false
	if m.workbenchWindowBorder().Alpha != 1 || m.workbenchShell() != m.theme.Card {
		t.Fatal("the frame and workspace should use the solid palette when Acrylic is unavailable")
	}
}

func TestWorkbenchFrostedNavigationPaint(t *testing.T) {
	for _, light := range []bool{false, true} {
		m := newEditorApp()
		m.dataDirectory = t.TempDir()
		m.workbenchStyle = frostedWorkbench
		m.setLightMode(light)
		m.showSettings(settingsAppearance)
		session := openTestSession(t, m)
		for _, active := range []bool{false, true} {
			m.backdropActive = active
			if err := session.Frame(); err != nil {
				t.Fatal(err)
			}
			glass, solid := false, false
			for _, shape := range session.Snapshot().Primitives {
				glass = glass || shape.Shaded && shape.Color.Alpha > 0 && shape.Color.Alpha < 1 &&
					shape.Shade[0].Alpha != shape.Shade[1].Alpha
				solid = solid || shape.Kind != app.TrianglePrimitive && shape.Bounds.Width > 500 && shape.Color == m.theme.Background
			}
			if glass != active || !solid {
				t.Fatalf("unexpected settings surfaces, light=%t, backdrop=%t, glass=%t, solid=%t", light, active, glass, solid)
			}
		}
	}
}
