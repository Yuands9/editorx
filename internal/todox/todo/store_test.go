package todo

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

const removeTimeBlocksForLegacyFixture = `
DROP INDEX task_children;
ALTER TABLE tasks DROP COLUMN parent_id;
ALTER TABLE tasks DROP COLUMN duration_minutes;
ALTER TABLE tasks DROP COLUMN scheduled_at;
`

const removePlanningForLegacyFixture = removeTimeBlocksForLegacyFixture + `
ALTER TABLE tasks DROP COLUMN deleted_at;
ALTER TABLE tasks DROP COLUMN planned_on;
ALTER TABLE tasks DROP COLUMN repeat_month_day;
ALTER TABLE tasks DROP COLUMN repeat_interval;
ALTER TABLE tasks DROP COLUMN repeat_days;
`

func TestSharedEditorMigrationKeepsVersionSevenTaskData(t *testing.T) {
	ctx := context.Background()
	legacy := t.TempDir()
	source := filepath.Join(legacy, "todox.db")
	db, err := openDatabase(source, "rwc")
	if err != nil {
		t.Fatal(err)
	}
	legacyStore := &Store{db: db, Dir: legacy}
	now := time.Date(2026, 1, 31, 9, 0, 0, 0, time.UTC)
	_, err = db.Exec(schema + projectSchema + reminderSchema + categorySchema + categorySidebarSchema + taskPlanningSchema + `
		PRAGMA application_id=1413765169;
		PRAGMA user_version=7;
		INSERT INTO tasks(id,title,notes,source,due,created_at,repeat_rule,repeat_month_day,planned_on,reminder_at)
		VALUES (1,'Monthly task','','','2026-01-31',1,5,31,'2026-01-31',1769850000);
		INSERT INTO tasks(id,title,notes,source,due,created_at,deleted_at,reminder_at)
		VALUES (2,'Deleted task','','','',1,1,1);
		INSERT INTO task_reminders(task_id,due) VALUES (1,1769850000),(2,1);
		INSERT INTO task_steps(task_id,position,title,done) VALUES (1,0,'Keep this step',1);
		INSERT INTO attachments(task_id,name,data) VALUES (1,'note.txt',X'74657374');
	`)
	if err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := legacyStore.PrepareEditorLinks(); err != nil {
		db.Close()
		t.Fatal(err)
	}
	legacyBackup := filepath.Join(t.TempDir(), "version7.zip")
	if err := legacyStore.Backup(ctx, legacyBackup); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	embedded := t.TempDir()
	if copied, err := SnapshotSharedEditorData(ctx, source, filepath.Join(embedded, "todox.db")); err != nil || !copied {
		t.Fatalf("migration: copied=%t, err=%v", copied, err)
	}
	after, err := os.ReadFile(source)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("migration changed the original database: %v", err)
	}
	store, err := Open(embedded)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	checkTask := func() {
		t.Helper()
		tasks, err := store.Tasks()
		if err != nil || len(tasks) != 1 || tasks[0].Repeat != Monthly || tasks[0].PlannedOn != "2026-01-31" || !tasks[0].IsToday(now) {
			t.Fatalf("migrated tasks: %+v, %v", tasks, err)
		}
		task, err := store.Task(1)
		if err != nil || len(task.Steps) != 1 || !task.Steps[0].Done || len(task.Attachments) != 1 || len(task.Reminders) != 1 {
			t.Fatalf("migrated details: %+v, %v", task, err)
		}
		attachment, err := store.Attachment(1, task.Attachments[0].ID)
		if err != nil || string(attachment.Data) != "test" {
			t.Fatalf("migrated attachment: %+v, %v", attachment, err)
		}
		if reminder, err := store.NextReminder(0); err != nil || reminder.ID != 1 {
			t.Fatalf("migrated reminders: %+v, %v", reminder, err)
		}
		var deletedAt int64
		if err := store.db.QueryRow(`SELECT deleted_at FROM tasks WHERE id=2`).Scan(&deletedAt); err != nil || deletedAt != 1 {
			t.Fatalf("migrated trash record: %d, %v", deletedAt, err)
		}
	}
	checkTask()

	prepared, err := PrepareRestore(legacyBackup)
	if err != nil {
		t.Fatal(err)
	}
	defer prepared.Close()
	if err := store.ApplyRestore(ctx, prepared); err != nil {
		t.Fatal(err)
	}
	checkTask()
	task, err := store.Task(1)
	if err != nil {
		t.Fatal(err)
	}
	task.Notes = "Edited in EditorX"
	if _, err := store.Save(task, now); err != nil {
		t.Fatal(err)
	}
	if err := store.SetState(1, Done, 0, now); err != nil {
		t.Fatal(err)
	}
	next, err := store.Task(3)
	if err != nil || next.Due != "2026-02-28" || next.Repeat != Monthly || next.repeatMonthDay != 31 || next.Notes != task.Notes {
		t.Fatalf("next occurrence: %+v, %v", next, err)
	}
}

func TestUrgentMigrationAndBackup(t *testing.T) {
	ctx, root := context.Background(), t.TempDir()
	store, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	id, err := store.Save(Task{Title: "需要优先处理"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(removePlanningForLegacyFixture + `
		DROP TABLE task_reminders;
		DROP INDEX tasks_by_category;
		ALTER TABLE tasks DROP COLUMN category_id;
		DROP TABLE task_categories;
		DROP INDEX tasks_by_project;
		ALTER TABLE tasks DROP COLUMN project_follow_up;
		ALTER TABLE tasks DROP COLUMN project_phase_id;
		ALTER TABLE tasks DROP COLUMN project_id;
		DROP TABLE project_events;
		DROP TABLE project_phases;
		DROP TABLE projects;
		ALTER TABLE tasks DROP COLUMN urgent;
		PRAGMA user_version=1;
	`); err != nil {
		t.Fatal(err)
	}
	oldBackup := filepath.Join(root, "old.zip")
	if err := store.Backup(ctx, oldBackup); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	store = reopened
	check := func(urgent bool) {
		t.Helper()
		task, err := store.Task(id)
		if err != nil || task.Title != "需要优先处理" || task.Urgent != urgent {
			t.Fatalf("urgent=%t after loading task: %+v %v", urgent, task, err)
		}
	}
	check(false)
	if err := store.SetUrgent(id, true); err != nil {
		t.Fatal(err)
	}
	check(true)
	newBackup := filepath.Join(root, "new.zip")
	if err := store.Backup(ctx, newBackup); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		path   string
		urgent bool
	}{{oldBackup, false}, {newBackup, true}} {
		prepared, err := PrepareRestore(test.path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(prepared.Close)
		if err := store.ApplyRestore(ctx, prepared); err != nil {
			t.Fatal(err)
		}
		check(test.urgent)
	}
}

func TestCompactStorageReclaimsDeletedAttachmentPages(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now()
	data := bytes.Repeat([]byte("attachment"), 1<<16)
	id, err := store.Save(Task{Title: "保留任务", Attachments: []Attachment{{Name: "保留.txt", Data: data, Size: int64(len(data))}}}, now)
	if err != nil {
		t.Fatal(err)
	}
	toDelete, err := store.Save(Task{Title: "删除任务", Attachments: []Attachment{{Name: "删除.txt", Data: data, Size: int64(len(data))}}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(toDelete); err != nil {
		t.Fatal(err)
	}
	full, err := store.StorageDetails()
	if err != nil || full.Attachments != int64(len(data)) || full.Reclaimable == 0 {
		t.Fatalf("before compaction: %+v, %v", full, err)
	}
	if err := store.CompactStorage(context.Background()); err != nil {
		t.Fatal(err)
	}
	compact, err := store.StorageDetails()
	if err != nil || compact.Reclaimable != 0 || compact.Database >= full.Database || compact.Attachments != full.Attachments {
		t.Fatalf("after compaction: %+v, %v", compact, err)
	}
	task, err := store.Task(id)
	if err != nil || task.Title != "保留任务" || len(task.Attachments) != 1 {
		t.Fatalf("remaining task: %+v, %v", task, err)
	}
	attachment, err := store.Attachment(id, task.Attachments[0].ID)
	if err != nil || !bytes.Equal(attachment.Data, data) {
		t.Fatalf("remaining attachment does not match original, %v", err)
	}
}

func TestBackupAndRestoreScratchLifetime(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	store.SnapshotTempDir = t.TempDir()
	checkEmpty := func() {
		t.Helper()
		files, err := os.ReadDir(store.SnapshotTempDir)
		if err != nil || len(files) != 0 {
			t.Fatalf("temporary snapshots remain: %v (%v)", files, err)
		}
	}
	path := filepath.Join(t.TempDir(), "saved.zip")
	if err := store.Backup(context.Background(), path); err != nil {
		t.Fatal(err)
	}
	checkEmpty()
	prepared, err := store.PrepareRestore(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Dir(prepared.folder) != store.SnapshotTempDir {
		t.Fatalf("snapshot is outside its owner's directory: %s", prepared.folder)
	}
	prepared.Close()
	checkEmpty()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := store.PrepareRestore(ctx, path); !errors.Is(err, context.Canceled) {
		t.Fatalf("restore after cancellation: %v", err)
	}
	checkEmpty()
	if err := store.Backup(ctx, path); !errors.Is(err, context.Canceled) {
		t.Fatalf("backup after cancellation: %v", err)
	}
	checkEmpty()
	before, err := PrepareRestore(path)
	if err != nil {
		t.Fatalf("cancelled backup damaged existing archive: %v", err)
	}
	before.Close()
}

func TestUpdateStepWithoutReplacingTask(t *testing.T) {
	root := t.TempDir()
	now := time.Now()
	store, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	id, err := store.Save(Task{
		Title:       "确认交付",
		Steps:       []Step{{Title: "检查附件", Done: true}, {Title: "提交"}},
		Attachments: []Attachment{{Name: "交付.txt", Data: []byte("ready"), Size: 5}},
		ReminderAt:  now.Add(time.Hour).Unix(),
	}, now)
	if err != nil {
		t.Fatal(err)
	}
	task, err := store.Task(id)
	if err != nil {
		t.Fatal(err)
	}
	update := task.Steps[1]
	if err := store.SetStepDone(id, update.Position, true); err != nil {
		t.Fatal(err)
	}
	if err := store.SetStepDone(id, update.Position, true); err != nil {
		t.Fatal(err)
	}
	tasks, err := store.Tasks()
	if err != nil || len(tasks) != 1 {
		t.Fatalf("list tasks: %v %v", tasks, err)
	}
	if item := tasks[0]; item.StepCount != 2 || item.DoneStepCount != 2 || item.AttachmentCount != 1 {
		t.Fatalf("unexpected card counts: %#v", item)
	}
	updated, err := store.Task(id)
	if err != nil || updated.Steps[1].Title != update.Title || updated.ReminderAt != task.ReminderAt ||
		updated.Attachments[0].ID != task.Attachments[0].ID {
		t.Fatalf("step update changed task metadata: %#v %v", updated, err)
	}
	if err := store.SetStepDone(id, task.Steps[0].Position, false); err != nil {
		t.Fatal(err)
	}
	updated, err = store.Task(id)
	if err != nil || updated.Steps[0].Done || !updated.Steps[1].Done || updated.DoneStepCount != 1 {
		t.Fatalf("unexpected step state: %#v %v", updated, err)
	}
}

func TestRepeatSaveAndRestore(t *testing.T) {
	ctx := context.Background()
	root := filepath.Join(t.TempDir(), "待办 数据测试")
	now := time.Date(2026, time.November, 28, 13, 30, 0, 0, time.Local)
	store, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { store.Close() }()
	attachment := []byte("sample attachment")
	id, err := store.Save(Task{Title: "测试重复任务", Source: "工作", Notes: "测试备注", Repeat: Daily,
		Steps: []Step{{Title: "第一步", Done: true}}, Attachments: []Attachment{{Name: "测试.txt", Size: int64(len(attachment)), Data: attachment}}}, now)
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := store.SetState(id, Done, 0, now); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.SetState(id, Pending, 0, now); err != nil {
		t.Fatal(err)
	}
	if err := store.SetState(id, Done, 0, now); err != nil {
		t.Fatal(err)
	}
	tasks, err := store.Tasks()
	if err != nil || len(tasks) != 2 {
		t.Fatalf("two distinct recurring occurrences: %v, %#v", err, tasks)
	}
	var next Task
	for _, task := range tasks {
		if task.ID != id {
			next = task
		}
	}
	if next.Due != "2026-11-29" || next.State != Pending || next.SeriesID != id {
		t.Fatalf("unexpected future occurrence: %#v", next)
	}
	full, err := store.Task(next.ID)
	if err != nil || len(full.Steps) != 1 || full.Steps[0].Done || len(full.Attachments) != 1 {
		t.Fatalf("recurrence resets steps and copies attachments: %#v %v", full, err)
	}
	stored, err := store.Attachment(next.ID, full.Attachments[0].ID)
	if err != nil || !bytes.Equal(stored.Data, attachment) {
		t.Fatalf("unexpected attachment: %v %v", stored, err)
	}
	backup := filepath.Join(root, "测试备份.zip")
	if err := store.Backup(ctx, backup); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(id); err != nil {
		t.Fatal(err)
	}
	invalid := filepath.Join(root, "损坏.zip")
	if err := os.WriteFile(invalid, []byte("invalid backup"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := PrepareRestore(invalid); err == nil {
		t.Fatal("accepted invalid backup")
	}
	prepared, err := PrepareRestore(backup)
	if err != nil {
		t.Fatal(err)
	}
	defer prepared.Close()
	if prepared.Info.Tasks != 2 || prepared.Info.Attachments != 2 {
		t.Fatalf("unexpected backup preview: %#v", prepared.Info)
	}
	if err := store.ApplyRestore(ctx, prepared); err != nil {
		t.Fatal(err)
	}
	matches, err := filepath.Glob(filepath.Join(root, "backups", "todox-before-restore-*.zip"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("pre-restore backup: %v %v", matches, err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	tasks, err = store.Tasks()
	if err != nil || len(tasks) != 2 {
		t.Fatalf("restart after restore: %v %#v", err, tasks)
	}
	completed, err := store.Task(id)
	if err != nil || completed.State != Done || completed.CompletedAt != now.Unix() || completed.Title != "测试重复任务" {
		t.Fatalf("not fully restored: %#v %v", completed, err)
	}
}

func TestStagesKeepReferencesThroughRenameAndReorder(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	settings := DefaultSettings()
	stages, err := store.Stages()
	if err != nil || len(stages) != 1 {
		t.Fatalf("default stages: %v %v", stages, err)
	}
	firstID := stages[0].ID
	if err := store.SaveConfiguration(settings, append(stages, Stage{Name: "验收"})); err != nil {
		t.Fatal(err)
	}
	stages, err = store.Stages()
	if err != nil || len(stages) != 2 {
		t.Fatalf("two stages: %v %v", stages, err)
	}
	id, err := store.Save(Task{Title: "整理阶段"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetState(id, Active, firstID, time.Now()); err != nil {
		t.Fatal(err)
	}
	stages[0].Name, stages[1].Name = stages[1].Name, stages[0].Name
	if err := store.SaveConfiguration(settings, []Stage{stages[1], stages[0]}); err != nil {
		t.Fatal(err)
	}
	task, err := store.Task(id)
	if err != nil || task.StageID != firstID {
		t.Fatalf("stage identity changed: %#v %v", task, err)
	}
	for _, invalid := range [][]Stage{
		{{ID: firstID + 1000, Name: "过期阶段"}},
		{{ID: firstID, Name: "验收一"}, {ID: firstID, Name: "验收二"}},
	} {
		if err := store.SaveConfiguration(settings, invalid); err == nil {
			t.Fatalf("accepted stale or duplicate stage: %v", invalid)
		}
		current, err := store.Stages()
		if err != nil || len(current) != 2 || current[1].ID != firstID {
			t.Fatalf("invalid update changed original stages: %+v, %v", current, err)
		}
	}
}
