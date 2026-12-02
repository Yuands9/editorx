package todo

import (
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
