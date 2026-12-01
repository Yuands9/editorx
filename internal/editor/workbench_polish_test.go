package editor

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/text"
)

func TestRestoreJSONLazilyKeepsHiddenPaneState(t *testing.T) {
	const source = `{"nested":{"value":3}}`
	hiddenPane := paneSession{Selection: text.Range{Start: 3, End: 7}, Caret: 7, Scroll: gfx.Point{Y: 12}, Collapsed: map[int]bool{1: true}}
	saved := windowSession{
		Tabs: []tabSession{
			{Name: "visible.json", Source: paneSession{Content: source}},
			{Name: "hidden.json", Source: paneSession{Content: source}, Result: hiddenPane},
			{Name: "draft.json", Source: paneSession{Content: source}, Result: paneSession{Content: "personal note"}, JSONResultKind: "纯文本"},
		},
	}
	model := newEditorApp()
	model.dataDirectory = t.TempDir()
	model.restoreSession(saved)
	hidden, draft := model.tabs[1], model.tabs[2]
	if !model.active.resultReady || hidden.resultReady || hidden.jsonRestore == nil || hidden.result.text.String() != "" {
		t.Fatal("only the active JSON preview should be generated during restore")
	}
	if draft.result.text.String() != "personal note" || !draft.hasResultDraft() {
		t.Fatal("restoring a deferred preview lost a custom draft")
	}
	unopened := model.snapshotSession().Tabs[1].Result
	if unopened.Selection != hiddenPane.Selection || unopened.Scroll != hiddenPane.Scroll || !unopened.Collapsed[1] {
		t.Fatal("saving the session before opening the hidden tab lost its preview position")
	}
	session := openTestSession(t, model)
	if err := session.ClickLabel("button:hidden.json"); err != nil {
		t.Fatal(err)
	}
	if model.active != hidden || hidden.jsonRestore != nil || !hidden.resultReady ||
		hidden.result.text.Selection() != hiddenPane.Selection || !hidden.result.collapsed[1] {
		t.Fatalf("first activation did not restore the JSON preview, selection and folds: %v", hidden.result.text.Selection())
	}
}

func TestPolishedWorkbenchPalette(t *testing.T) {
	luminance := func(color gfx.Color) float64 {
		linear := func(channel float32) float64 {
			value := float64(channel)
			if value <= .04045 {
				return value / 12.92
			}
			return math.Pow((value+.055)/1.055, 2.4)
		}
		return .2126*linear(color.Red) + .7152*linear(color.Green) + .0722*linear(color.Blue)
	}
	for _, light := range []bool{false, true} {
		model := newIDEEditorApp()
		model.setLightMode(light)
		theme := model.theme
		if !light && (theme.Background != gfx.RGB(24, 24, 24) || theme.Card != gfx.RGB(29, 30, 32) || theme.CardElevated != gfx.RGB(47, 49, 54)) {
			t.Fatal("dark workbench should use the original black and gray surfaces")
		}
		for _, pair := range [][2]gfx.Color{
			{theme.Foreground, theme.Background}, {theme.MutedForeground, theme.Background},
			{theme.MutedForeground, theme.Card}, {theme.SecondaryForeground, theme.Secondary},
			{theme.PrimaryForeground, theme.Primary}, {theme.PopoverForeground, theme.Popover.Over(theme.Card)},
		} {
			fg, bg := luminance(pair[0]), luminance(pair[1])
			if contrast := (max(fg, bg) + .05) / (min(fg, bg) + .05); contrast < 4.5 {
				t.Fatalf("insufficient chrome contrast in light=%t: %.2f", light, contrast)
			}
		}
		if theme.Popover.Alpha <= .9 || theme.Popover.Alpha >= 1 {
			t.Fatal("floating surfaces should remain legible with subtle translucency")
		}
		if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
			model.dataDirectory = t.TempDir()
			model.addTab(document{saved: "{\n  \"project\": \"EditorX\",\n  \"mode\": \"workspace\"\n}", eol: "LF"}, "settings.json")
			session := openTestSession(t, model)
			name := "dark"
			if light {
				name = "light"
			}
			if err := session.Screenshot(filepath.Join(preview, "workbench-"+name+".png")); err != nil {
				t.Fatal(err)
			}
			if err := session.ClickLabel("button:设置"); err != nil {
				t.Fatal(err)
			}
			if err := session.Screenshot(filepath.Join(preview, "settings-"+name+".png")); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestWorkspaceDividersUseIdleGapsAndStillDrag(t *testing.T) {
	for _, ide := range []bool{false, true} {
		name := "editor"
		model := newEditorApp()
		if ide {
			name, model = "ide", newIDEEditorApp()
		}
		t.Run(name, func(t *testing.T) {
			model.dataDirectory = t.TempDir()
			model.setLightMode(false)
			model.addTab(document{saved: `{"example":true}`, eol: "LF"}, "settings.json")
			session := openTestSession(t, model)
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			project, err := session.Locate("slider:调整项目栏宽度")
			check(err)
			json, err := session.Locate("slider:Resize panes")
			check(err)
			for _, divider := range []struct {
				hit     gfx.Hit
				surface gfx.Color
			}{{project, model.theme.Card}, {json, model.theme.Background}} {
				x := divider.hit.Bounds.X + divider.hit.Bounds.Width/2
				y := divider.hit.Bounds.Y + divider.hit.Bounds.Height/2
				frame := session.Snapshot()
				var painted gfx.Color
				for i := len(frame.Primitives) - 1; i >= 0; i-- {
					shape := frame.Primitives[i]
					r := shape.Bounds
					if x >= r.X && x < r.X+r.Width && y >= r.Y && y < r.Y+r.Height && shape.Color.Alpha > 0 {
						painted = shape.Color
						break
					}
				}
				if painted != divider.surface {
					t.Fatalf("idle divider %q painted %v, want the surrounding surface %v", divider.hit.Label, painted, divider.surface)
				}
			}
			if preview := os.Getenv("VIVA_PREVIEW_DIR"); preview != "" {
				check(session.Screenshot(filepath.Join(preview, "black-"+name+".png")))
			}
			before := model.filesSplit.Pos
			x, y := project.Bounds.X+project.Bounds.Width/2, project.Bounds.Y+project.Bounds.Height/2
			check(session.Driver().Press(x, y, gfx.PointerButtonPrimary))
			check(session.Driver().Move(x+35, y))
			check(session.Driver().Release(x+35, y, gfx.PointerButtonPrimary))
			if model.filesSplit.Pos <= before {
				t.Fatal("project divider stopped responding to a drag")
			}
		})
	}
}
