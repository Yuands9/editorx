package todo

import (
	"bytes"
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestProjectMigrationKeepsV2TasksIndependent(t *testing.T) {
	root := t.TempDir()
	database, err := openDatabase(filepath.Join(root, "todox.db"), "rwc")
	if err != nil {
		t.Fatal(err)
	}
	_, err = database.Exec(schema + `
		PRAGMA user_version=2;
		PRAGMA application_id=1413765169;
		INSERT INTO tasks(title,notes,source,due,created_at) VALUES ('修复接口','','个人开发','',1);
	`)
	closeErr := database.Close()
	if err != nil || closeErr != nil {
		t.Fatalf("creating v2 fixture: %v, %v", err, closeErr)
	}
	store, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	tasks, err := store.Tasks()
	if err != nil || len(tasks) != 1 || tasks[0].Title != "修复接口" || tasks[0].ProjectID != 0 {
		t.Fatalf("v2 task changed: %+v, %v", tasks, err)
	}
	projects, err := store.Projects()
	if err != nil || len(projects) != 0 {
		t.Fatalf("migration should not make projects from sources: %+v, %v", projects, err)
	}
}

func TestProjectHistoryPagesKeepOlderRecordsAfterNewEntry(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Now()
	id, err := store.SaveProject(Project{Name: "有长期跟进记录的项目"}, []string{"推进"}, now)
	if err != nil {
		t.Fatal(err)
	}
	for range ProjectEventsPageSize {
		if err := store.NoteProject(id, "进度已同步", now); err != nil {
			t.Fatal(err)
		}
	}
	newest, more, err := store.ProjectEvents(id, 0)
	if err != nil || !more || len(newest) != ProjectEventsPageSize {
		t.Fatalf("latest history: %d, %v, %v", len(newest), more, err)
	}
	if err := store.NoteProject(id, "分页期间新写入一条", now); err != nil {
		t.Fatal(err)
	}
	older, more, err := store.ProjectEvents(id, newest[len(newest)-1].ID)
	if err != nil || more || len(older) != 1 || older[0].Title != "创建项目" {
		t.Fatalf("older history has duplicates or gaps: %+v, %v, %v", older, more, err)
	}
}

func TestProjectWaitRescheduleAndRestore(t *testing.T) {
	store, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local)
	projectID, err := store.SaveProject(Project{Name: "交付门户"}, []string{"合同", "交付", "验收"}, now)
	if err != nil {
		t.Fatal(err)
	}
	projects, err := store.Projects()
	if err != nil || len(projects) != 1 || len(projects[0].Phases) != 3 {
		t.Fatalf("project phases: %+v, %v", projects, err)
	}
	contract, delivery, acceptance := projects[0].Phases[0], projects[0].Phases[1], projects[0].Phases[2]
	contract.WaitingFor, contract.PlanStart, contract.PlanEnd = "客户法务", "2026-12-05", "2026-12-15"
	if err := store.SaveProjectPhase(contract, "", now); err != nil {
		t.Fatal(err)
	}
	if status := contract.ScheduleStatus(now.AddDate(0, 0, 20)); status != "需复核排期" {
		t.Fatalf("estimate marked as %q", status)
	}
	followAt := now.AddDate(0, 0, 21)
	followID, err := store.Save(Task{Title: "确认红线版本", Notes: "等待客户回复", ProjectID: projectID,
		ProjectPhaseID: contract.ID, ProjectFollowUp: true, ReminderAt: followAt.Unix()}, now)
	if err != nil {
		t.Fatal(err)
	}
	follow, err := store.TaskSummary(followID)
	if err != nil || follow.IsToday(followAt.Add(-time.Minute)) || !follow.IsToday(followAt) || follow.Due != "2026-12-22" {
		t.Fatalf("follow-up timing: %+v, %v", follow, err)
	}
	if err := store.SetReminder(followID, 0); err == nil {
		t.Fatal("project follow-up silently lost its reminder")
	}
	if err := store.SetState(followID, Done, 0, followAt); err != nil {
		t.Fatal(err)
	}
	if err := store.SetState(followID, Done, 0, followAt); err != nil {
		t.Fatal(err)
	}
	projects, err = store.Projects()
	if err != nil || projects[0].CurrentPhase().ID != contract.ID {
		t.Fatalf("completing follow-up changed the stage: %+v, %v", projects, err)
	}
	if err := store.CompleteProjectPhase(projectID, delivery.ID, "", followAt); err == nil {
		t.Fatal("completed a later stage out of order")
	}
	if err := store.CompleteProjectPhase(projectID, contract.ID, "签署件已归档", followAt); err != nil {
		t.Fatal(err)
	}
	delivery.Deadline = "2027-01-15"
	if err := store.SaveProjectPhase(delivery, "", followAt); err != nil {
		t.Fatal(err)
	}
	delivery.Deadline = "2027-01-22"
	if err := store.SaveProjectPhase(delivery, "", followAt); err == nil {
		t.Fatal("changed a confirmed date without keeping a reason")
	}
	if err := store.SaveProjectPhase(delivery, "客户测试窗口顺延", followAt); err != nil {
		t.Fatal(err)
	}
	if status := delivery.ScheduleStatus(time.Date(2027, 1, 23, 9, 0, 0, 0, time.Local)); status != "已逾期" {
		t.Fatalf("confirmed deadline marked as %q", status)
	}

	evidence := []byte("验收纪要")
	taskID, err := store.Save(Task{Title: "汇总验收材料", ProjectID: projectID, ProjectPhaseID: acceptance.ID,
		Attachments: []Attachment{{Name: "验收.txt", Data: evidence, Size: int64(len(evidence))}}}, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteProjectPhase(projectID, delivery.ID, "", followAt); err != nil {
		t.Fatal(err)
	}
	if err := store.CompleteProjectPhase(projectID, acceptance.ID, "已确认验收", followAt); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "project.zip")
	if err := store.Backup(ctx, path); err != nil {
		t.Fatal(err)
	}
	backup, err := PrepareRestore(path)
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close()
	restored, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	if err := restored.ApplyRestore(ctx, backup); err != nil {
		t.Fatal(err)
	}
	projects, err = restored.Projects()
	if err != nil || len(projects) != 1 || projects[0].CurrentPhase().ID != 0 {
		t.Fatalf("restored project: %+v, %v", projects, err)
	}
	task, err := restored.Task(taskID)
	if err != nil || task.State != Pending || task.ProjectPhaseID != acceptance.ID || len(task.Attachments) != 1 {
		t.Fatalf("completing stages changed a linked task or its evidence: %+v, %v", task, err)
	}
	attachment, err := restored.Attachment(taskID, task.Attachments[0].ID)
	if err != nil || !bytes.Equal(attachment.Data, evidence) {
		t.Fatalf("restored evidence: %v", err)
	}
	events, _, err := restored.ProjectEvents(projectID, 0)
	if err != nil || !slices.ContainsFunc(events, func(event ProjectEvent) bool {
		return strings.Contains(event.Notes, "2027-01-15 → 2027-01-22") && strings.Contains(event.Notes, "客户测试窗口顺延")
	}) {
		t.Fatalf("lost project history: %+v, %v", events, err)
	}
	followEvents := 0
	for _, event := range events {
		if event.Title == "已跟进 · 确认红线版本" {
			followEvents++
		}
	}
	if followEvents != 1 {
		t.Fatalf("expected exactly one follow-up event, got %d", followEvents)
	}
}
