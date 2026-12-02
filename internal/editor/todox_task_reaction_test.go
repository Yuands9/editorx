package editor

import (
	"slices"
	"testing"

	tododesktop "github.com/Yuands9/editorx/internal/todox/desktop"
	"github.com/Yuands9/editorx/internal/todox/todo"
)

func TestTodoXTaskSaveReaction(t *testing.T) {
	done := todo.Step{Position: 3, Title: "已保存的步骤", Done: true}
	open := todo.Step{Position: 5, Title: "另一条步骤"}
	older := todo.Task{State: todo.Pending, Steps: []todo.Step{done, open}}
	newlyDone := open
	newlyDone.Done = true
	for _, tc := range []struct {
		name  string
		after todo.Task
		want  tododesktop.BallReaction
	}{
		{"started", todo.Task{State: todo.Active}, tododesktop.BallStarted},
		{"completed with a step", todo.Task{State: todo.Done, Steps: []todo.Step{newlyDone}}, tododesktop.BallCompleted},
		{"paused", todo.Task{State: todo.Paused}, tododesktop.BallPaused},
		{"step checked while another removed", todo.Task{Steps: []todo.Step{newlyDone}}, tododesktop.BallStepCompleted},
		{"new checked step", todo.Task{Steps: []todo.Step{{Position: -1, Title: "新增", Done: true}}}, tododesktop.BallStepCompleted},
		{"blank step", todo.Task{Steps: []todo.Step{{Position: -1, Title: " ", Done: true}}}, 0},
		{"unchecked", todo.Task{Steps: []todo.Step{open}}, 0},
		{"reordered and renamed", todo.Task{Steps: []todo.Step{open, {Position: done.Position, Title: "更名", Done: true}}}, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := todoXTaskSaveReaction(older, tc.after); got != tc.want {
				t.Errorf("got %d, want %d", got, tc.want)
			}
		})
	}
	for _, state := range []todo.State{todo.Pending, todo.Active, todo.Done, todo.Paused} {
		if todoXTaskStateReaction(state, state) != 0 {
			t.Fatalf("unchanged state %v played a reaction", state)
		}
	}
}

func TestTodoXQuickActionsPreserveDraftChanges(t *testing.T) {
	original := todo.Task{ID: 9, State: todo.Active, Steps: []todo.Step{{Position: 0, Title: "first"}, {Position: 1, Title: "second"}}}
	f := &todoXTaskForm{original: original, task: original}
	f.task.Steps = []todo.Step{{Position: -1, Title: "new"}, {Position: 1, Title: "renamed"}}
	f.title.SetText("draft title")
	other := &todoXTaskForm{original: todo.Task{ID: 10}}
	d := &editorDesktop{ide: &editorApp{todoPanel: &todoXPanel{detail: f}}, store: &sessionStore{windows: []*editorApp{{todoPanel: &todoXPanel{detail: other}}}}}
	d.syncTodoXStep(9, 1, true)
	if f.task.Steps[0].Done || !f.task.Steps[1].Done || f.task.Steps[1].Title != "renamed" || !f.original.Steps[1].Done || f.original.DoneStepCount != 1 {
		t.Fatalf("reconciled draft = %+v, baseline = %+v", f.task, f.original)
	}
	updated := todo.Task{ID: 9, State: todo.Done, CompletedAt: 42, SeriesID: 9, Occurrence: "2030-01-01"}
	d.syncTodoXState(9, []todo.Task{updated})
	if f.task.State != todo.Done || f.original.CompletedAt != 42 || f.original.SeriesID != 9 || f.original.Occurrence != updated.Occurrence || f.title.Text() != "draft title" || f.task.Steps[1].Title != "renamed" || other.original.State != todo.Pending {
		t.Fatal("external state action lost the draft")
	}
}

func TestTodoXTaskOrderingBreaksDateTies(t *testing.T) {
	tasks := []todo.Task{{ID: 1, CreatedAt: 1}, {ID: 3, CreatedAt: 1}, {ID: 2, CreatedAt: 3, State: todo.Done, CompletedAt: 7}, {ID: 4, CreatedAt: 3, State: todo.Done, CompletedAt: 7}, {ID: 5, CreatedAt: 1, Urgent: true}}
	slices.SortFunc(tasks, func(a, b todo.Task) int { return compareTodoXTaskOrder(a, b, true) })
	for i, id := range []int64{5, 3, 1, 4, 2} {
		if tasks[i].ID != id {
			t.Fatalf("ordered tasks = %+v", tasks)
		}
	}
}
