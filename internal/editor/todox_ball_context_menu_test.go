package editor

import (
	"slices"
	"testing"

	tododesktop "github.com/Yuands9/editorx/internal/todox/desktop"
)

func TestTodoXBallContextMenuProject(t *testing.T) {
	m := newEditorApp()
	m.todoPanel = &todoXPanel{page: "board"}
	items := todoXBallMenuItems(m.todoPanel, true)
	var actions []tododesktop.Action
	for _, item := range items {
		actions = append(actions, item.Action)
		if item.Disabled {
			t.Fatalf("unexpected disabled item: %s", item.Title)
		}
	}
	want := []tododesktop.Action{tododesktop.TogglePanel, tododesktop.NewTask, tododesktop.NewProject, tododesktop.OpenWorkbench, tododesktop.ToggleFocus, tododesktop.HideBall}
	if !slices.Equal(actions, want) || items[0].Title != uiText("收起快捷面板") || items[4].Title != uiText("结束专注") {
		t.Fatal(items)
	}
	m.openTodoXBallProject()
	p := m.todoPanel
	if p.page != "projects" || p.project == nil || p.project.id != 0 {
		t.Fatal("new project action did not open its form")
	}
	p.project.name.SetText("未保存的项目")
	m.openTodoXBallProject()
	if p.project.name.Text() != "未保存的项目" {
		t.Fatal("reopening the ball menu replaced a project draft")
	}
	for _, item := range todoXBallMenuItems(p, false) {
		wantDisabled := item.Action == tododesktop.TogglePanel || item.Action == tododesktop.NewTask || item.Action == tododesktop.NewProject
		if item.Disabled != wantDisabled {
			t.Fatalf("draft protection for %s: disabled=%v", item.Title, item.Disabled)
		}
	}
}
