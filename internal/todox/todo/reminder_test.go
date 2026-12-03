package todo

import (
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestNextReminderExcludesDeliveredAndInactiveTasks(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now()
	first, err := store.Save(Task{Title: "先提醒", ReminderAt: 10}, now)
	if err != nil {
		t.Fatal(err)
	}
	second, err := store.Save(Task{Title: "后提醒", ReminderAt: 20}, now)
	if err != nil {
		t.Fatal(err)
	}
	check := func(id, want int64) {
		t.Helper()
		got, err := store.NextReminder(id)
		if err != nil || got.ID != want {
			t.Fatalf("NextReminder(%d) = %+v, %v; want ID %d", id, got, err, want)
		}
	}
	check(0, first)
	if err := store.MarkNotified(first, 10); err != nil {
		t.Fatal(err)
	}
	check(0, second)
	check(first, first)
	if err := store.SetState(first, Done, 0, now); err != nil {
		t.Fatal(err)
	}
	check(first, 0)
	if err := store.Archive(second, true); err != nil {
		t.Fatal(err)
	}
	check(0, 0)
}

func TestMultipleRemindersAreDeliveredAndSnoozedIndependently(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now().Truncate(time.Minute)
	first, second, third := now.Add(time.Hour).Unix(), now.Add(2*time.Hour).Unix(), now.Add(3*time.Hour).Unix()
	id, err := store.Save(Task{Title: "三次提醒", Due: now.Format(DateLayout), Repeat: Weekly, Reminders: []int64{third, first, second, third}}, now)
	if err != nil {
		t.Fatal(err)
	}
	checkNext := func(want int64) {
		t.Helper()
		if task, err := store.NextReminder(0); err != nil || task.ReminderAt != want {
			t.Fatalf("next reminder = %d, %v; want %d", task.ReminderAt, err, want)
		}
	}
	checkNext(first)
	if err := store.MarkNotified(id, first); err != nil {
		t.Fatal(err)
	}
	checkNext(second)
	rescheduled := third + 3600
	if err := store.SnoozeReminder(id, first, rescheduled); err != nil {
		t.Fatal(err)
	}
	checkNext(second)
	task, err := store.Task(id)
	if err != nil || !slices.Equal(task.Reminders, []int64{second, third, rescheduled}) {
		t.Fatalf("reminders = %v, %v", task.Reminders, err)
	}
	task.Notes = "保留提醒"
	if _, err := store.Save(task, now); err != nil {
		t.Fatal(err)
	}
	if err := store.MarkNotified(id, second); err != nil {
		t.Fatal(err)
	}
	checkNext(third)
	archive := filepath.Join(t.TempDir(), "tasks.zip")
	if err := store.Backup(t.Context(), archive); err != nil {
		t.Fatal(err)
	}
	if err := store.SetReminder(id, 0); err != nil {
		t.Fatal(err)
	}
	checkNext(0)
	backup, err := PrepareRestore(archive)
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	if err := store.ApplyRestore(t.Context(), backup); err != nil {
		t.Fatal(err)
	}
	checkNext(third)
	if err := store.SetState(id, Done, 0, now); err != nil {
		t.Fatal(err)
	}
	tasks, err := store.Tasks()
	if err != nil || len(tasks) != 2 {
		t.Fatalf("recurring tasks = %v, %v", tasks, err)
	}
	var nextID int64
	for _, item := range tasks {
		if item.ID != id {
			nextID = item.ID
		}
	}
	next, err := store.Task(nextID)
	var expected []int64
	for _, at := range []int64{second, third, rescheduled} {
		expected = append(expected, time.Unix(at, 0).In(now.Location()).AddDate(0, 0, 7).Unix())
	}
	if err != nil || !slices.Equal(next.Reminders, expected) {
		t.Fatalf("next task reminders = %v, %v; want %v", next.Reminders, err, expected)
	}
}

func TestReminderMigrationKeepsExistingDeliveryState(t *testing.T) {
	dir := t.TempDir()
	store, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	at := now.Add(time.Hour).Unix()
	id, err := store.Save(Task{Title: "旧版提醒", ReminderAt: at}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.MarkNotified(id, at); err != nil {
		t.Fatal(err)
	}
	if _, err := store.db.Exec(removeCategoriesForLegacyFixture + `DROP TABLE task_reminders; PRAGMA user_version=3;`); err != nil {
		t.Fatal(err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	task, err := store.Task(id)
	if err != nil || !task.Notified || !slices.Equal(task.Reminders, []int64{at}) {
		t.Fatalf("migrated reminder = %+v, %v", task, err)
	}
	if pending, err := store.NextReminder(0); err != nil || pending.ID != 0 {
		t.Fatalf("delivered reminder was scheduled again: %+v, %v", pending, err)
	}
}
