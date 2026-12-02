package editor

import (
	"context"
	"slices"
	"strings"

	tododesktop "github.com/Yuands9/editorx/internal/todox/desktop"
	"github.com/Yuands9/editorx/internal/todox/todo"
)

func todoXTaskStateReaction(before, after todo.State) tododesktop.BallReaction {
	if before != after {
		switch after {
		case todo.Active:
			return tododesktop.BallStarted
		case todo.Done:
			return tododesktop.BallCompleted
		case todo.Paused:
			return tododesktop.BallPaused
		}
	}
	return 0
}

func todoXTaskSaveReaction(before, after todo.Task) tododesktop.BallReaction {
	if reaction := todoXTaskStateReaction(before.State, after.State); reaction != 0 {
		return reaction
	}
	if len(after.Steps) == 0 {
		return 0
	}
	// Editors retain each stored position until save, including when a row
	// before it is removed. New rows have no stored position.
	done := make(map[int]bool, len(before.Steps))
	for _, step := range before.Steps {
		if step.Position >= 0 {
			done[step.Position] = step.Done
		}
	}
	for _, step := range after.Steps {
		if step.Done && !done[step.Position] && strings.TrimSpace(step.Title) != "" {
			return tododesktop.BallStepCompleted
		}
	}
	return 0
}

func (d *editorDesktop) reactTodoX(reaction tododesktop.BallReaction) {
	if d != nil && reaction != 0 && d.todoDesktop.ballVisible && d.todoDesktop.ball != nil {
		d.todoDesktop.ball.React(reaction)
	}
}

func (action todoXTaskAction) apply(task todo.Task, d *editorDesktop, submit func(func(context.Context, *todo.Store) error, func(error)) bool) {
	run := action.run(task.ID)
	var position int
	var advanced bool
	if action.step {
		run = func(_ context.Context, store *todo.Store) (err error) {
			position, advanced, err = store.CompleteNextStep(task.ID)
			return err
		}
	}
	submit(run, func(err error) {
		if err != nil {
			return
		}
		if action.step {
			if advanced {
				d.syncTodoXStep(task.ID, position, true)
				d.reactTodoX(tododesktop.BallStepCompleted)
			}
			return
		}
		if d != nil && d.todoWorkbench.current != nil {
			d.syncTodoXState(task.ID, d.todoWorkbench.current.tasks)
		}
		reaction := todoXTaskStateReaction(task.State, action.state)
		if reaction == 0 && action.state == todo.Active && task.StageID != action.stage {
			reaction = tododesktop.BallProgress
		}
		d.reactTodoX(reaction)
	})
}

func (d *editorDesktop) eachTodoXDraft(id int64, update func(*todoXTaskForm)) {
	if d == nil {
		return
	}
	syncWindow := func(window *editorApp) {
		if window == nil || window.todoPanel == nil {
			return
		}
		f := window.todoPanel.detail
		if f == nil || f.original.ID != id {
			return
		}
		update(f)
	}
	if d.store != nil {
		for _, window := range d.store.windows {
			syncWindow(window)
		}
	}
	syncWindow(d.ide)
}

func (d *editorDesktop) syncTodoXState(id int64, tasks []todo.Task) {
	d.eachTodoXDraft(id, func(f *todoXTaskForm) {
		i := slices.IndexFunc(tasks, func(task todo.Task) bool { return task.ID == id })
		if i < 0 {
			return
		}
		updated := tasks[i]
		// Completing a repeating task also assigns its series and first occurrence.
		for _, t := range []*todo.Task{&f.original, &f.task} {
			t.State, t.StageID = updated.State, updated.StageID
			t.StartedOn, t.CompletedAt = updated.StartedOn, updated.CompletedAt
			t.SeriesID, t.Occurrence = updated.SeriesID, updated.Occurrence
		}
	})
}

func (d *editorDesktop) syncTodoXStep(id int64, position int, done bool) {
	d.eachTodoXDraft(id, func(f *todoXTaskForm) {
		// A draft can reorder or remove persisted steps, and append new ones.
		// Reconcile by stored position so an external click cannot overwrite those edits.
		for _, task := range []*todo.Task{&f.original, &f.task} {
			i := slices.IndexFunc(task.Steps, func(s todo.Step) bool { return s.Position == position })
			if i >= 0 && task.Steps[i].Done != done {
				task.Steps[i].Done = done
				if done {
					task.DoneStepCount++
				} else {
					task.DoneStepCount--
				}
			}
		}
	})
}
