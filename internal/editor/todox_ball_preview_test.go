package editor

import (
	"os"
	"path/filepath"

	"strings"

	"testing"

	tododesktop "github.com/Yuands9/editorx/internal/todox/desktop"
	"github.com/Yuands9/editorx/internal/todox/todo"
	"github.com/vivaui/viva/app"
	"github.com/vivaui/viva/gfx"
	"github.com/vivaui/viva/headless"
	"github.com/vivaui/viva/ui"
)

func TestTodoXPreviewStaysBesideBallOnSecondMonitor(t *testing.T) {
	anchor := tododesktop.Anchor{
		Bounds: tododesktop.Rect{Left: -170, Top: 120, Right: -62, Bottom: 228},
		Work:   tododesktop.Rect{Left: -1920, Top: 0, Right: 0, Bottom: 1050}, DPI: 192,
	}
	bounds := todoXPreviewBounds(anchor, 472, 112, false)
	if bounds.Right != anchor.Bounds.Right || bounds.Top != anchor.Bounds.Bottom+12 {
		t.Fatalf("preview should align under the right-side ball: %+v", bounds)
	}
	anchor.Bounds.Top, anchor.Bounds.Bottom = 922, 1030
	bounds = todoXPreviewBounds(anchor, 472, 112, false)
	if bounds.Right != anchor.Bounds.Right || bounds.Bottom != anchor.Bounds.Top-12 {
		t.Fatalf("preview should open above a ball near the bottom edge: %+v", bounds)
	}
}

func TestTodoXPreviewMenuAlignment(t *testing.T) {
	anchor := tododesktop.Anchor{
		Bounds: tododesktop.Rect{Left: -500, Top: 120, Right: -28, Bottom: 232},
		Work:   tododesktop.Rect{Left: -1920, Top: 0, Right: 0, Bottom: 1050}, DPI: 192,
	}
	width, height := int32(todoXPreviewMenuWidth*2), int32(todoXPreviewMenuHeight*2)
	bounds := todoXPreviewBounds(anchor, width, height, true)
	if bounds.Right != anchor.Bounds.Right-14 || bounds.Top != anchor.Bounds.Bottom+10 {
		t.Fatalf("menu should align under the right edge of the card: %+v", bounds)
	}
	anchor.Bounds.Top, anchor.Bounds.Bottom = 800, 912
	bounds = todoXPreviewBounds(anchor, width, height, true)
	if bounds.Right != anchor.Bounds.Right-14 || bounds.Bottom != anchor.Bounds.Top-10 {
		t.Fatalf("menu should open above a card near the bottom edge: %+v", bounds)
	}
}

func TestTodoXPreviewMenuRowsAndDeleteConfirmation(t *testing.T) {
	task := todo.Task{ID: 1, Title: "整理发布清单", StepCount: 1}
	preview := todoXBallPreview{theme: editorTheme(), tasks: []todo.Task{task}}
	menu := &todoXPreviewMenu{taskID: task.ID}
	d := &editorDesktop{}
	session := todoXPreviewTestPage(t, todoXPreviewMenuWidth, todoXPreviewMenuHeight, 2, &preview.theme,
		func(c ui.C) { d.todoXPreviewMenuView(c, &preview, menu) })
	var previous gfx.Rect
	for _, label := range []string{"完成", "加急", "查看步骤", "搁置", "删除"} {
		row, err := session.Locate("button:" + label)
		if err != nil {
			t.Fatal(err)
		}
		if row.Bounds.Height != 31 || row.Bounds.Bottom() > todoXPreviewMenuHeight ||
			previous.Width != 0 && (row.Bounds.X != previous.X || row.Bounds.Width != previous.Width || row.Bounds.Y < previous.Bottom()) {
			t.Fatalf("misaligned menu row %s: %+v", label, row.Bounds)
		}
		previous = row.Bounds
	}
	for _, label := range session.Snapshot().Texts {
		if label.Value == "删除" && label.Style.Color != preview.theme.Danger {
			t.Fatal("delete text should use the danger color")
		}
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		if err := session.Screenshot(filepath.Join(output, "TodoX-More-Menu.png")); err != nil {
			t.Fatal(err)
		}
	}
	if err := session.ClickLabel("button:删除"); err != nil || !menu.confirmDelete {
		t.Fatalf("delete did not show its confirmation: %v", err)
	}
	if err := session.ClickLabel("button:取消"); err != nil || menu.confirmDelete {
		t.Fatalf("cancel did not return to the menu: %v", err)
	}
}

func TestTodoXPreviewActionsStayVisibleBesideLongTitle(t *testing.T) {
	task := todo.Task{ID: 1, Title: strings.Repeat("很长的待办任务名称", 12), StepCount: 1, State: todo.Pending, Due: "2030-12-09"}
	stage := todo.Stage{ID: 1}
	preview := todoXBallPreview{theme: editorTheme(), tasks: []todo.Task{task}, snapshot: &todoXSnapshot{stages: []todo.Stage{stage}}}
	d := &editorDesktop{}
	session := todoXPreviewTestPage(t, 236, 56, 2, &preview.theme, func(c ui.C) { d.todoXPreviewView(c, &preview) })
	start, err := session.Locate("button:开始任务")
	if err != nil {
		t.Fatal(err)
	}
	more, err := session.Locate("button:更多任务操作")
	if err != nil {
		t.Fatal(err)
	}
	title, err := session.Locate("button:" + task.Title)
	if err != nil {
		t.Fatal(err)
	}
	if title.Bounds.Right() > start.Bounds.X || start.Bounds.Right() > more.Bounds.X || more.Bounds.Right() > 236 ||
		start.Bounds.Width < 20 || more.Bounds.Width < 20 || start.Bounds.Y != more.Bounds.Y {
		t.Fatalf("title and actions overlap or clip: %v %v %v", title.Bounds, start.Bounds, more.Bounds)
	}
	if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
		if err := session.Screenshot(filepath.Join(output, "TodoX-Floating-Long-Title.png")); err != nil {
			t.Fatal(err)
		}
	}
}

func todoXPreviewTestPage(t *testing.T, width, height int, scale float64, theme *gfx.Theme, view func(ui.C)) *headless.Session {
	t.Helper()
	page := ui.NewPage(ui.PageConfig{View: view, Theme: theme, Styles: &editorControlStyles})
	session, err := headless.Open(ui.Configure(page, app.Config{Width: width, Height: height}), nil, headless.Options{Scale: scale})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(session.Close)
	return session
}
