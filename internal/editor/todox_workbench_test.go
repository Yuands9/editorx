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

func TestTodoXWorkbenchWakeConsumesUnpostedResult(t *testing.T) {
	m := newEditorApp()
	m.dataDirectory = t.TempDir()
	m.todoXEnabled = true
	preferences := defaultApplicationPreferences()
	preferences.TodoXEnabled, preferences.TodoXFloatingBall, preferences.TodoXBackground = true, false, false
	desktop := &editorDesktop{
		application:   &app.Application{}, // The application cannot deliver posted callbacks.
		preferences:   preferences,
		store:         &sessionStore{directory: m.dataDirectory, windows: []*editorApp{m}},
		todoWorkbench: todoXWorkbench{directory: filepath.Join(m.dataDirectory, embeddedTodoXDirectory)},
	}
	m.desktop = desktop
	t.Cleanup(desktop.todoWorkbench.close)
	m.openTodoXPanel()
	session := openTestSession(t, m)
	if err := session.WaitFor(func(app.Snapshot) bool {
		return len(desktop.todoWorkbench.pending) > 0
	}, 3*time.Second); err != nil {
		t.Fatal(err)
	}
	m.handleWindowWake()
	if err := session.Frame(); err != nil {
		t.Fatal(err)
	}
	if _, err := session.Locate("button:新建任务"); err != nil {
		t.Fatal(err)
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

func TestTodoXDisplayedReminderTracksCurrentTask(t *testing.T) {
	store, err := todo.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now()
	first := now.Unix()
	second := now.Add(time.Hour).Unix()
	id, err := store.Save(todo.Task{Title: "原任务", Reminders: []int64{first, second}}, now)
	if err != nil {
		t.Fatal(err)
	}
	displayed, err := store.NextReminder(0)
	if err != nil || displayed.ID != id || displayed.ReminderAt != first {
		t.Fatalf("first reminder = %+v, %v", displayed, err)
	}
	if err := store.MarkNotified(id, first); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Save(todo.Task{ID: id, Title: "任务已改名", Reminders: []int64{first, second}}, now); err != nil {
		t.Fatal(err)
	}
	d := &editorDesktop{todoDesktop: todoXDesktop{reminder: displayed}}
	data, err := readTodoXSnapshot(store, displayed)
	if err != nil {
		t.Fatal(err)
	}
	d.refreshTodoXReminder(&data)
	if d.todoDesktop.reminder.Title != "任务已改名" || d.todoDesktop.reminder.ReminderAt != first || data.nextReminder.ReminderAt != second {
		t.Fatalf("displayed=%+v, next=%+v", d.todoDesktop.reminder, data.nextReminder)
	}
	if err := store.SnoozeReminder(id, first, now.Add(2*time.Hour).Unix()); err != nil {
		t.Fatal(err)
	}
	data, err = readTodoXSnapshot(store, displayed)
	if err != nil {
		t.Fatal(err)
	}
	d.refreshTodoXReminder(&data)
	if d.todoDesktop.reminder.ID != 0 || data.nextReminder.ReminderAt != second {
		t.Fatalf("snooze changed the other reminder: displayed=%+v, next=%+v", d.todoDesktop.reminder, data.nextReminder)
	}
	d.todoDesktop.reminder = data.nextReminder
	d.refreshTodoXReminder(&data)
	if d.todoDesktop.reminder.ReminderAt != second {
		t.Fatal("checking an older occurrence cleared a newly displayed reminder")
	}
}

func TestTodoXPhoneticSearch(t *testing.T) {
	s := todoXSnapshot{tasks: []todo.Task{{ID: 1, Title: "发送周报", Source: "测试项目", Notes: "备注"}}}
	for _, q := range []string{"发送", "备注", "fszb", "fasongzhoubao", "csxm"} {
		if !s.matchesTodoXQuery(0, q, q) {
			t.Fatalf("did not match %s", q)
		}
	}
	if s.matchesTodoXQuery(0, "xss", "xss") {
		t.Fatal("matched unrelated task")
	}
}

func TestTodoXInterruptedExportCleanup(t *testing.T) {
	dir := t.TempDir()
	exportDir := t.TempDir()
	work := filepath.Join(dir, ".editorx-todox-work")
	if err := os.MkdirAll(work, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(work, "abandoned"), []byte("snapshot"), 0600); err != nil {
		t.Fatal(err)
	}
	store, release, err := openTodoXWorkbench(context.Background(), dir, "")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	defer store.Close()
	if entries, err := os.ReadDir(work); err != nil || len(entries) != 0 {
		t.Fatalf("abandoned snapshot: %v %v", entries, err)
	}
	f, cleanup, err := store.CreateExportFile(filepath.Join(exportDir, "task.txt"), ".todox-test-*")
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if filepath.Dir(filepath.Dir(f.Name())) != store.SnapshotTempDir {
		t.Fatalf("unexpected same-volume staging: %s", f.Name())
	}
	if err := os.MkdirAll(filepath.Join(dir, "backups"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, file := range []string{".editorx-todox-work/user.txt", "todox.db", "TODOX.DB-WAL", "todox.db-shm", "todox.db-journal", ".todox.lock", "backups/todox-auto-20301209-130000.zip", "backups/todox-before-restore-20301209-130000.000000000.zip"} {
		if checkTodoXExportDestination(store.Dir, filepath.Join(dir, file)) == nil {
			t.Fatalf("allowed export over managed path %s", file)
		}
	}
	for _, path := range []string{filepath.Join(exportDir, "todox.db"), filepath.Join(dir, "backups", "user.zip")} {
		if err := checkTodoXExportDestination(dir, path); err != nil {
			t.Fatalf("user destination: %v", err)
		}
	}
}
