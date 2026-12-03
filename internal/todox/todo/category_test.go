package todo

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

const removeCategoriesForLegacyFixture = removePlanningForLegacyFixture + `
DROP INDEX tasks_by_category;
ALTER TABLE tasks DROP COLUMN category_id;
DROP TABLE task_categories;
`

func TestTaskCategoriesSurviveRecurrenceAndBackup(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.Local)
	categoryID, err := store.SaveCategory(Category{Name: "个人项目", Color: 0x318C96})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.SaveCategory(Category{Name: " 个人项目 ", Color: 0x318C96}); err == nil {
		t.Fatal("duplicate category was accepted")
	}
	taskID, err := store.Save(Task{Title: "每周整理", Due: now.Format(DateLayout), Repeat: Weekly, CategoryID: categoryID}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetState(taskID, Done, 0, now); err != nil {
		t.Fatal(err)
	}
	tasks, err := store.Tasks()
	if err != nil || len(tasks) != 2 || tasks[0].CategoryID != categoryID || tasks[1].CategoryID != categoryID {
		t.Fatalf("category did not carry to the next task: %+v, %v", tasks, err)
	}
	if _, err := store.SaveCategory(Category{ID: categoryID, Name: "个人计划", Color: 0x9776C6}); err != nil {
		t.Fatal(err)
	}
	ctx, archive := context.Background(), filepath.Join(t.TempDir(), "categories.zip")
	if err := store.Backup(ctx, archive); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteCategory(categoryID); err != nil {
		t.Fatal(err)
	}
	task, err := store.Task(taskID)
	if err != nil || task.CategoryID != 0 {
		t.Fatalf("category deletion should preserve the uncategorized task: %+v, %v", task, err)
	}
	backup, err := store.PrepareRestore(ctx, archive)
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	if err := store.ApplyRestore(ctx, backup); err != nil {
		t.Fatal(err)
	}
	categories, err := store.Categories()
	if err != nil || len(categories) != 4 || categories[3] != (Category{ID: categoryID, Name: "个人计划", Color: 0x9776C6}) {
		t.Fatalf("backup lost the category name or color: %+v, %v", categories, err)
	}
	task, err = store.Task(taskID)
	if err != nil || task.CategoryID != categoryID {
		t.Fatalf("backup lost the task category: %+v, %v", task, err)
	}
	task.CategoryID = 0
	if _, err := store.Save(task, now); err != nil {
		t.Fatal(err)
	}
	task, err = store.Task(taskID)
	if err != nil || task.CategoryID != 0 {
		t.Fatalf("editing did not clear the category: %+v, %v", task, err)
	}
}

func TestTaskCategoriesMigrateVersionFourWithoutChangingExistingTasks(t *testing.T) {
	root := t.TempDir()
	store, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	id, err := store.Save(Task{Title: "之前的待办", Source: "工作"}, time.Now())
	if err != nil {
		store.Close()
		t.Fatal(err)
	}
	_, err = store.db.Exec(removeCategoriesForLegacyFixture + `PRAGMA user_version=4;`)
	closeErr := store.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("creating v4 fixture: %v, %v", err, closeErr)
	}
	store, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	task, err := store.Task(id)
	if err != nil || task.Source != "工作" || task.CategoryID != 0 {
		t.Fatalf("migration changed the existing task: %+v, %v", task, err)
	}
}

func TestCategorySidebarOrderAndVisibilitySurviveBackup(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	initial, err := store.Categories()
	if err != nil || len(initial) != 3 {
		t.Fatalf("initial categories: %+v, %v", initial, err)
	}
	work, life, learning := initial[0], initial[1], initial[2]
	taskID, err := store.Save(Task{Title: "保留分类", CategoryID: work.ID}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := store.MoveCategory(work.ID, 0); err != nil {
		t.Fatal(err)
	}
	if err := store.MoveCategory(learning.ID, life.ID); err != nil {
		t.Fatal(err)
	}
	if err := store.SetCategoryHidden(work.ID, true); err != nil {
		t.Fatal(err)
	}
	// Editing the category only changes its name and color.
	if _, err := store.SaveCategory(work); err != nil {
		t.Fatal(err)
	}
	work.Hidden = true
	expected := []Category{learning, life, work}
	current, err := store.Categories()
	if err != nil || !slices.Equal(current, expected) {
		t.Fatalf("category preferences: got %+v, want %+v, err=%v", current, expected, err)
	}
	ctx, archive := context.Background(), filepath.Join(t.TempDir(), "sidebar.zip")
	if err := store.Backup(ctx, archive); err != nil {
		t.Fatal(err)
	}
	if err := store.DeleteCategory(work.ID); err != nil {
		t.Fatal(err)
	}
	backup, err := store.PrepareRestore(ctx, archive)
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	if err := store.ApplyRestore(ctx, backup); err != nil {
		t.Fatal(err)
	}
	current, err = store.Categories()
	if err != nil || !slices.Equal(current, expected) {
		t.Fatalf("restored preferences: got %+v, want %+v, err=%v", current, expected, err)
	}
	task, err := store.Task(taskID)
	if err != nil || task.CategoryID != work.ID {
		t.Fatalf("hidden category lost its task assignment: %+v, %v", task, err)
	}
}

func TestCategorySidebarMigratesVersionFive(t *testing.T) {
	root := t.TempDir()
	store, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	initial, err := store.Categories()
	if err != nil || len(initial) != 3 {
		store.Close()
		t.Fatalf("initial categories: %+v, %v", initial, err)
	}
	_, err = store.db.Exec(removePlanningForLegacyFixture + `ALTER TABLE task_categories DROP COLUMN hidden;
		ALTER TABLE task_categories DROP COLUMN position;
		PRAGMA user_version=5;`)
	ctx, archive := context.Background(), filepath.Join(t.TempDir(), "legacy-categories.zip")
	var backupErr error
	if err == nil {
		backupErr = store.Backup(ctx, archive)
	}
	closeErr := store.Close()
	if err != nil || backupErr != nil || closeErr != nil {
		t.Fatalf("creating v5 fixture: %v, %v, %v", err, backupErr, closeErr)
	}
	store, err = Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	categories, err := store.Categories()
	if err != nil || !slices.Equal(categories, initial) {
		t.Fatalf("migration changed category order or visibility: %+v, %v", categories, err)
	}
	if err := store.SetCategoryHidden(initial[0].ID, true); err != nil {
		t.Fatal(err)
	}
	if err := store.MoveCategory(initial[0].ID, 0); err != nil {
		t.Fatal(err)
	}
	backup, err := store.PrepareRestore(ctx, archive)
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	if err := store.ApplyRestore(ctx, backup); err != nil {
		t.Fatal(err)
	}
	categories, err = store.Categories()
	if err != nil || !slices.Equal(categories, initial) {
		t.Fatalf("legacy backup should restore all categories in their original order: %+v, %v", categories, err)
	}
}
