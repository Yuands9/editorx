package editor

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	tododesktop "github.com/Yuands9/editorx/internal/todox/desktop"
	"github.com/Yuands9/editorx/internal/todox/todo"
	"github.com/vivaui/viva/app"
)

func TestTodoXWorkbenchCopiesPreviouslySharedDataOnce(t *testing.T) {
	ctx := context.Background()
	legacy, directory := t.TempDir(), filepath.Join(t.TempDir(), embeddedTodoXDirectory)
	standalone, releaseStandalone, err := openTodoXWorkbench(ctx, legacy, "")
	if err != nil {
		t.Fatal(err)
	}
	defer releaseStandalone()
	defer standalone.Close()
	now := time.Now()
	link := todo.EditorLink{Path: filepath.Join(legacy, "document.txt"), Line: 8}
	id, err := standalone.SaveEditorTask(todo.Task{
		Title: "旧共用任务", Attachments: []todo.Attachment{{Name: "data.txt", Data: []byte("data"), Size: 4}},
	}, link, now)
	if err != nil {
		t.Fatal(err)
	}
	// The standalone directory stays locked and its store stays open.
	builtIn, release, err := openTodoXWorkbench(ctx, directory, legacy)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := openTodoXWorkbench(ctx, directory, legacy); !errors.Is(err, errTodoXInUse) {
		t.Fatalf("second built-in owner error = %v", err)
	}
	if actual, err := builtIn.EditorLink(id); err != nil || actual != link {
		t.Fatalf("migrated link = %#v, %v", actual, err)
	}
	task, err := builtIn.Task(id)
	if err != nil || len(task.Attachments) != 1 {
		t.Fatalf("migrated task = %#v, %v", task, err)
	}
	if attachment, err := builtIn.Attachment(id, task.Attachments[0].ID); err != nil || string(attachment.Data) != "data" {
		t.Fatalf("migrated attachment = %#v, %v", attachment, err)
	}
	task.Title = "内置版修改"
	if _, err := builtIn.Save(task, now); err != nil {
		t.Fatal(err)
	}
	if err := builtIn.Close(); err != nil {
		t.Fatal(err)
	}
	release()

	if task, err := standalone.Task(id); err != nil || task.Title != "旧共用任务" {
		t.Fatalf("embedded edit changed standalone: %#v, %v", task, err)
	}
	if _, err := standalone.Save(todo.Task{Title: "独立版新增"}, now); err != nil {
		t.Fatal(err)
	}
	reopened, release, err := openTodoXWorkbench(ctx, directory, legacy)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	defer reopened.Close()
	tasks, err := reopened.Tasks()
	if err != nil || len(tasks) != 1 || tasks[0].Title != "内置版修改" {
		t.Fatalf("reopen should keep its independent list: %v, %v", tasks, err)
	}
}

func TestTodoXWorkbenchDoesNotCopyStandaloneOnlyData(t *testing.T) {
	legacy := t.TempDir()
	standalone, err := todo.Open(legacy)
	if err != nil {
		t.Fatal(err)
	}
	defer standalone.Close()
	if _, err := standalone.Save(todo.Task{Title: "仅独立版任务"}, time.Now()); err != nil {
		t.Fatal(err)
	}
	builtIn, release, err := openTodoXWorkbench(context.Background(), t.TempDir(), legacy)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	defer builtIn.Close()
	if tasks, err := builtIn.Tasks(); err != nil || len(tasks) != 0 {
		t.Fatalf("standalone-only data should stay independent: %v, %v", tasks, err)
	}
}

func TestTodoXFloatingBallFollowsActiveWindowTheme(t *testing.T) {
	editor, ide := newEditorApp(), newIDEEditorApp()
	desktop := &editorDesktop{
		preferences: applicationPreferences{Theme: themeDark, OpenMode: ideOpenMode, IDE: &modePreferences{Theme: themeLight}},
		store:       &sessionStore{windows: []*editorApp{editor, ide}},
		todoWorkbench: todoXWorkbench{current: &todoXSnapshot{
			settings: todo.Settings{BallMaterial: "pearl", BallEyes: "c"},
		}},
	}
	editor.desktop, ide.desktop = desktop, desktop
	light, appearance := desktop.todoXBallAppearance()
	if !light || appearance != tododesktop.ParseBallAppearance("pearl", "c") {
		t.Fatalf("startup should use the IDE theme and keep the saved ball style: %v, %#v", light, appearance)
	}
	desktop.lastActive = editor
	if light, _ := desktop.todoXBallAppearance(); light {
		t.Fatal("the ball should be dark with the text editor active")
	}
	desktop.lastActive = ide
	if light, _ := desktop.todoXBallAppearance(); !light {
		t.Fatal("the ball should be light with the IDE active")
	}
	preferences := desktop.preferences
	preferences.IDE = &modePreferences{Theme: themeDark}
	if err := ide.applyApplicationPreferences(preferences); err != nil {
		t.Fatal(err)
	}
	if light, _ := desktop.todoXBallAppearance(); light {
		t.Fatal("saving the IDE theme should update the ball palette")
	}
}

func TestTodoXWorkbenchSidebarQuickEntryAndFileLink(t *testing.T) {
	for _, mode := range []string{"EditorX", "EditorX IDE"} {
		t.Run(mode, func(t *testing.T) {
			m := newEditorApp()
			if mode == "EditorX IDE" {
				m = newIDEEditorApp()
			}
			m.menuLanguage, m.dataDirectory = menuChinese, t.TempDir()
			m.todoXEnabled = true
			m.sidebarPrefs.ShowTodoX = true
			directory := filepath.Join(t.TempDir(), "TodoX")
			m.localTodoWorkbench.directory = directory
			t.Cleanup(m.localTodoWorkbench.close)
			session := openTestSession(t, m)
			check := func(err error) {
				t.Helper()
				if err != nil {
					t.Fatal(err)
				}
			}
			check(session.Resize(1240, 780))
			if _, err := os.Stat(directory); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("TodoX directory should not be opened on startup: %v", err)
			}
			check(session.ClickLabel("button:TodoX"))
			wait := func(ready func() bool) {
				t.Helper()
				check(session.WaitFor(func(app.Snapshot) bool { return ready() }, 4*time.Second))
			}
			service := m.todoWorkbench()
			wait(func() bool { return service.current != nil && service.pending == nil })
			p := m.todoPanel
			check(session.ClickLabel("button:新建任务"))
			p.detail.title.SetText("今天 完成待办验证")
			check(session.Frame())
			check(session.ClickLabel("button:保存任务"))
			wait(func() bool { return len(service.current.tasks) == 1 })
			if service.current.tasks[0].Title != "完成待办验证" {
				t.Fatalf("quick entry saved %q", service.current.tasks[0].Title)
			}
			check(session.ClickLabel("checkbox:切换完成状态 · 完成待办验证"))
			wait(func() bool { return service.current.tasks[0].State == todo.Done })
			check(session.ClickLabel("button:已完成"))
			check(session.ClickLabel("button:完成待办验证"))
			wait(func() bool { return p.detail != nil })
			check(session.ClickLabel("button:返回待办"))
			file := filepath.Join(t.TempDir(), "source.txt")
			check(os.WriteFile(file, []byte("alpha\nprivate line\ngamma\n"), 0600))
			m.loadTextFile(file, "", nil)
			wait(func() bool { return m.active != nil && m.active.doc.path == file })
			check(m.revealTextLine(m.active, 2))
			m.todoXTaskFromFile(m.active)
			check(session.Frame())
			check(session.ClickLabel("button:保存任务"))
			wait(func() bool { return len(service.current.tasks) == 2 && p.detail == nil })
			var linked todo.Task
			for _, task := range service.current.tasks {
				if task.Title == "source.txt" {
					linked = task
				}
			}
			if linked.ID == 0 || linked.Notes != "" {
				t.Fatalf("source link copied content: %#v", linked)
			}
			m.todoXOpenTask(p, linked.ID, todoXTaskContentTab)
			wait(func() bool { return p.detail != nil })
			if link := p.detail.link; link.Path != file || link.Line != 2 {
				t.Fatalf("wrong source link: %#v", link)
			}
			check(m.revealTextLine(m.active, 1))
			check(session.ClickLabel("button:source.txt:2"))
			wait(func() bool {
				editor := m.active.source.text
				return lspPositionAt(editor.CommittedString(), editor.ByteOffset(editor.Caret())).Line == 1
			})
			if output := os.Getenv("VIVA_PREVIEW_DIR"); output != "" {
				check(session.Screenshot(filepath.Join(output, mode+"-TodoX.png")))
			}
		})
	}
}
