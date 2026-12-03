package todo

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const schemaVersion = 8
const applicationID = 0x54445831

const schema = `
CREATE TABLE task_stages (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL CHECK(length(trim(name)) > 0) COLLATE NOCASE UNIQUE,
    position INTEGER NOT NULL
);
CREATE TABLE tasks (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    title TEXT NOT NULL CHECK(length(trim(title)) > 0),
    notes TEXT NOT NULL, source TEXT NOT NULL, due TEXT NOT NULL,
    state INTEGER NOT NULL DEFAULT 0 CHECK(state BETWEEN 0 AND 3),
    stage_id INTEGER REFERENCES task_stages(id) ON DELETE SET NULL,
    repeat_rule INTEGER NOT NULL DEFAULT 0 CHECK(repeat_rule BETWEEN 0 AND 2),
    series_id INTEGER NOT NULL DEFAULT 0, occurrence TEXT NOT NULL DEFAULT '',
    created_at INTEGER NOT NULL, started_on TEXT NOT NULL DEFAULT '',
    completed_at INTEGER NOT NULL DEFAULT 0,
    reminder_at INTEGER NOT NULL DEFAULT 0, notified INTEGER NOT NULL DEFAULT 0,
    archived INTEGER NOT NULL DEFAULT 0,
    urgent INTEGER NOT NULL DEFAULT 0 CHECK(urgent IN (0, 1))
);
CREATE UNIQUE INDEX recurring_occurrence ON tasks(series_id, occurrence) WHERE series_id <> 0;
CREATE TABLE task_steps (
    task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    position INTEGER NOT NULL, title TEXT NOT NULL, done INTEGER NOT NULL,
    PRIMARY KEY(task_id, position)
);
CREATE TABLE attachments (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    name TEXT NOT NULL, data BLOB NOT NULL CHECK(length(data) <= 26214400)
);
CREATE INDEX attachments_by_task ON attachments(task_id);
CREATE TABLE settings (key TEXT PRIMARY KEY, value TEXT NOT NULL);
INSERT INTO task_stages(name, position) VALUES ('进行中', 0);
`

const taskFieldsV1 = `id,title,notes,source,due,state,stage_id,repeat_rule,series_id,occurrence,created_at,started_on,completed_at,reminder_at,notified,archived`
const taskFieldsV2 = taskFieldsV1 + ",urgent"
const taskFieldsV3 = taskFieldsV2 + ",project_id,project_phase_id,project_follow_up"
const taskFieldsV6 = taskFieldsV3 + ",category_id"
const taskFieldsV7 = taskFieldsV6 + ",repeat_days,repeat_interval,repeat_month_day,planned_on,deleted_at"
const taskFields = taskFieldsV7 + ",scheduled_at,duration_minutes,parent_id"

const taskPlanningSchema = `
ALTER TABLE tasks RENAME COLUMN repeat_rule TO legacy_repeat_rule;
ALTER TABLE tasks ADD COLUMN repeat_rule INTEGER NOT NULL DEFAULT 0 CHECK(repeat_rule BETWEEN 0 AND 6);
UPDATE tasks SET repeat_rule=legacy_repeat_rule;
ALTER TABLE tasks DROP COLUMN legacy_repeat_rule;
ALTER TABLE tasks ADD COLUMN repeat_days INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tasks ADD COLUMN repeat_interval INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tasks ADD COLUMN repeat_month_day INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tasks ADD COLUMN planned_on TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN deleted_at INTEGER NOT NULL DEFAULT 0;
`

const taskTimeBlockSchema = `
ALTER TABLE tasks ADD COLUMN scheduled_at TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN duration_minutes INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tasks ADD COLUMN parent_id INTEGER REFERENCES tasks(id) ON DELETE SET NULL;
CREATE INDEX task_children ON tasks(parent_id) WHERE parent_id IS NOT NULL;
`

type Store struct {
	db  *sql.DB
	Dir string
	// SnapshotTempDir is the parent for temporary SQLite copies during backup
	// and restore. Set it before first use, or leave it empty for the OS default.
	SnapshotTempDir string
	// NewExportTempDir optionally allocates an exclusive temporary directory
	// on the destination volume. The export removes it after publishing.
	NewExportTempDir func(destination string) (string, error)
}

func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	path, err := filepath.Abs(filepath.Join(dir, "todox.db"))
	if err != nil {
		return nil, err
	}
	db, err := openDatabase(path, "rwc")
	if err != nil {
		return nil, err
	}
	store := &Store{db: db, Dir: filepath.Dir(path)}
	if err := store.init(); err != nil {
		db.Close()
		return nil, err
	}
	return store, nil
}

func openDatabase(path, mode string) (*sql.DB, error) {
	path = filepath.ToSlash(path)
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "mode=" + mode + sqliteOptions}
	db, err := sql.Open(sqliteDriver, uri.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

func (store *Store) Close() error { return store.db.Close() }

func (store *Store) init() error {
	var version, appID int
	if err := store.db.QueryRow(`PRAGMA user_version`).Scan(&version); err != nil {
		return err
	}
	if err := store.db.QueryRow(`PRAGMA application_id`).Scan(&appID); err != nil {
		return err
	}
	if version == schemaVersion && appID == applicationID {
		return nil
	}
	if !(version == 0 && appID == 0 || version >= 1 && version < schemaVersion && appID == applicationID) {
		return fmt.Errorf("不支持的 TodoX 数据库版本 %d", version)
	}
	tx, err := store.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	switch version {
	case 0:
		if _, err := tx.Exec(schema); err != nil {
			return err
		}
	case 1:
		if _, err := tx.Exec(`ALTER TABLE tasks ADD COLUMN urgent INTEGER NOT NULL DEFAULT 0 CHECK(urgent IN (0, 1));`); err != nil {
			return err
		}
	}
	if version < 3 {
		if _, err := tx.Exec(projectSchema); err != nil {
			return err
		}
	}
	if version < 4 {
		if _, err := tx.Exec(reminderSchema + seedTaskReminders); err != nil {
			return err
		}
	}
	if version < 5 {
		if _, err := tx.Exec(categorySchema); err != nil {
			return err
		}
	}
	if version < 6 {
		if _, err := tx.Exec(categorySidebarSchema); err != nil {
			return err
		}
	}
	if version < 7 {
		if _, err := tx.Exec(taskPlanningSchema); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(taskTimeBlockSchema); err != nil {
		return err
	}
	if _, err := tx.Exec(fmt.Sprintf(`PRAGMA user_version=%d; PRAGMA application_id=%d`, schemaVersion, applicationID)); err != nil {
		return err
	}
	return tx.Commit()
}

type scanner interface{ Scan(...any) error }

func readTask(row scanner, includeCounts bool) (Task, error) {
	var task Task
	var stage, project, phase, category, parent sql.NullInt64
	fields := []any{&task.ID, &task.Title, &task.Notes, &task.Source, &task.Due, &task.State, &stage, &task.Repeat,
		&task.SeriesID, &task.Occurrence, &task.CreatedAt, &task.StartedOn, &task.CompletedAt, &task.ReminderAt, &task.Notified, &task.Archived, &task.Urgent,
		&project, &phase, &task.ProjectFollowUp, &category, &task.RepeatDays, &task.RepeatInterval, &task.repeatMonthDay, &task.PlannedOn, &task.DeletedAt,
		&task.ScheduledAt, &task.DurationMinutes, &parent}
	if includeCounts {
		fields = append(fields, &task.StepCount, &task.DoneStepCount, &task.AttachmentCount)
	}
	err := row.Scan(fields...)
	task.StageID = stage.Int64
	task.CategoryID = category.Int64
	task.ParentID = parent.Int64
	task.ProjectID, task.ProjectPhaseID = project.Int64, phase.Int64
	return task, err
}

const taskSummaries = `SELECT ` + taskFields + `,
    (SELECT count(*) FROM task_steps WHERE task_id=tasks.id),
    (SELECT count(*) FROM task_steps WHERE task_id=tasks.id AND done=1),
    (SELECT count(*) FROM attachments WHERE task_id=tasks.id)
    FROM tasks`

func (store *Store) TaskSummary(id int64) (Task, error) {
	return readTask(store.db.QueryRow(taskSummaries+` WHERE id=? AND deleted_at=0`, id), true)
}

func (store *Store) Sources() ([]string, error) {
	rows, err := store.db.Query("SELECT DISTINCT source FROM tasks WHERE deleted_at=0 AND source <> '' ORDER BY source COLLATE NOCASE")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sources := []string{}
	for rows.Next() {
		var source string
		if err := rows.Scan(&source); err != nil {
			return nil, err
		}
		sources = append(sources, source)
	}
	return sources, rows.Err()
}

func (store *Store) Tasks() ([]Task, error) {
	rows, err := store.db.Query(taskSummaries + ` WHERE deleted_at=0 ORDER BY created_at DESC, id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tasks []Task
	for rows.Next() {
		task, err := readTask(rows, true)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, task)
	}
	return tasks, rows.Err()
}

func (store *Store) Task(id int64) (Task, error) {
	task, err := readTask(store.db.QueryRow(`SELECT `+taskFields+` FROM tasks WHERE id=? AND deleted_at=0`, id), false)
	if err != nil {
		return task, err
	}
	task.Reminders, err = taskReminderTimes(store.db, id)
	if err != nil {
		return task, err
	}
	steps, err := store.db.Query(`SELECT position,title,done FROM task_steps WHERE task_id=? ORDER BY position`, id)
	if err != nil {
		return task, err
	}
	defer steps.Close()
	for steps.Next() {
		var step Step
		if err := steps.Scan(&step.Position, &step.Title, &step.Done); err != nil {
			return task, err
		}
		task.Steps = append(task.Steps, step)
		if step.Done {
			task.DoneStepCount++
		}
	}
	if err := steps.Err(); err != nil {
		return task, err
	}
	attachments, err := store.db.Query(`SELECT id,name,length(data) FROM attachments WHERE task_id=? ORDER BY id`, id)
	if err != nil {
		return task, err
	}
	defer attachments.Close()
	for attachments.Next() {
		var attachment Attachment
		if err := attachments.Scan(&attachment.ID, &attachment.Name, &attachment.Size); err != nil {
			return task, err
		}
		task.Attachments = append(task.Attachments, attachment)
	}
	task.StepCount, task.AttachmentCount = len(task.Steps), len(task.Attachments)
	return task, attachments.Err()
}

func (store *Store) SetStepDone(taskID int64, position int, done bool) error {
	result, err := store.db.Exec(`UPDATE task_steps SET done=? WHERE task_id=? AND position=?`, done, taskID, position)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err == nil && affected == 0 {
		return sql.ErrNoRows
	}
	return err
}

func (store *Store) CompleteNextStep(taskID int64) (int, bool, error) {
	var position int
	err := store.db.QueryRow(`UPDATE task_steps SET done=1
		WHERE task_id=? AND position=(
			SELECT MIN(position) FROM task_steps WHERE task_id=? AND done=0
		) RETURNING position`, taskID, taskID).Scan(&position)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, false, nil
	}
	return position, err == nil, err
}

func (store *Store) Attachment(taskID, id int64) (Attachment, error) {
	return store.AttachmentContext(context.Background(), taskID, id)
}

func (store *Store) AttachmentContext(ctx context.Context, taskID, id int64) (Attachment, error) {
	attachment := Attachment{ID: id}
	err := store.db.QueryRowContext(ctx, `SELECT name,data FROM attachments WHERE task_id=? AND id=?`, taskID, id).Scan(&attachment.Name, &attachment.Data)
	attachment.Size = int64(len(attachment.Data))
	return attachment, err
}

func (store *Store) Save(task Task, now time.Time) (int64, error) {
	return store.save(task, now, false, nil)
}

// SaveWithPriority updates the priority as part of the edit transaction.
func (store *Store) SaveWithPriority(task Task, now time.Time) (int64, error) {
	return store.save(task, now, true, nil)
}

func (store *Store) save(task Task, now time.Time, editPriority bool, editorLink *EditorLink) (int64, error) {
	if task.Reminders != nil {
		task.Reminders = slices.Clone(task.Reminders)
		slices.Sort(task.Reminders)
		task.Reminders = slices.Compact(task.Reminders)
		task.ReminderAt = 0
		if len(task.Reminders) > 0 {
			if task.Reminders[0] <= 0 {
				return 0, errors.New("提醒时间无效")
			}
			task.ReminderAt = task.Reminders[0]
		}
	}
	if task.ProjectFollowUp {
		if task.ProjectPhaseID == 0 || task.ReminderAt == 0 || task.Repeat != NoRepeat || len(task.Reminders) > 1 {
			return 0, errors.New("项目跟进需要选择阶段和一个提醒时间")
		}
		task.Due = time.Unix(task.ReminderAt, 0).In(now.Location()).Format(DateLayout)
	}
	if err := task.validate(now); err != nil {
		return 0, err
	}
	if task.Repeat == Monthly {
		date, _ := time.Parse(DateLayout, task.Due)
		task.repeatMonthDay = date.Day()
	}
	tx, err := store.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if task.CategoryID != 0 {
		var exists bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM task_categories WHERE id=?)`, task.CategoryID).Scan(&exists); err != nil {
			return 0, err
		}
		if !exists {
			return 0, errors.New("所选分类已不存在，请重新选择分类")
		}
	}
	if task.ProjectPhaseID != 0 {
		var projectID int64
		err := tx.QueryRow(`SELECT project_id FROM project_phases WHERE id=?`, task.ProjectPhaseID).Scan(&projectID)
		if errors.Is(err, sql.ErrNoRows) || err == nil && projectID != task.ProjectID {
			return 0, errors.New("所选阶段不属于当前项目")
		}
		if err != nil {
			return 0, err
		}
	}
	var previous int64
	if task.ID == 0 {
		result, err := tx.Exec(`INSERT INTO tasks(title,notes,source,due,repeat_rule,repeat_days,repeat_interval,repeat_month_day,created_at,reminder_at,urgent,project_id,project_phase_id,project_follow_up,category_id)
			VALUES (?,?,?,?,?,?,?,?,?,?,?,NULLIF(?,0),NULLIF(?,0),?,NULLIF(?,0))`,
			task.Title, task.Notes, task.Source, task.Due, task.Repeat, task.RepeatDays, task.RepeatInterval, task.repeatMonthDay, now.Unix(), task.ReminderAt, task.Urgent,
			task.ProjectID, task.ProjectPhaseID, task.ProjectFollowUp, task.CategoryID)
		if err != nil {
			return 0, err
		}
		task.ID, err = result.LastInsertId()
		if err != nil {
			return 0, err
		}
	} else {
		if err := tx.QueryRow(`SELECT reminder_at FROM tasks WHERE id=? AND deleted_at=0`, task.ID).Scan(&previous); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return 0, errors.New("任务已不存在")
			}
			return 0, err
		}
		result, err := tx.Exec(`UPDATE tasks SET title=?,notes=?,source=?,
			repeat_month_day=CASE WHEN repeat_rule=? AND repeat_month_day>0 THEN repeat_month_day ELSE ? END,
			due=?,repeat_rule=?,repeat_days=?,repeat_interval=?,
			urgent=CASE WHEN ? THEN ? ELSE urgent END, notified=CASE WHEN reminder_at=? THEN notified ELSE 0 END,reminder_at=?,
			project_id=NULLIF(?,0),project_phase_id=NULLIF(?,0),project_follow_up=?,category_id=NULLIF(?,0) WHERE id=?`,
			task.Title, task.Notes, task.Source, task.Repeat, task.repeatMonthDay,
			task.Due, task.Repeat, task.RepeatDays, task.RepeatInterval, editPriority, task.Urgent, task.ReminderAt, task.ReminderAt,
			task.ProjectID, task.ProjectPhaseID, task.ProjectFollowUp, task.CategoryID, task.ID)
		if err != nil {
			return 0, err
		}
		if affected, err := result.RowsAffected(); err != nil || affected != 1 {
			return 0, errors.New("任务已不存在")
		}
	}
	if task.Reminders != nil {
		if err := replaceTaskReminders(tx, task.ID, task.Reminders); err != nil {
			return 0, err
		}
	} else if task.ReminderAt != previous {
		if _, err := tx.Exec(`DELETE FROM task_reminders WHERE task_id=? AND due=?`, task.ID, previous); err != nil {
			return 0, err
		}
		if task.ReminderAt > 0 {
			if _, err := tx.Exec(`INSERT INTO task_reminders(task_id,due) VALUES (?,?) ON CONFLICT(task_id,due) DO NOTHING`, task.ID, task.ReminderAt); err != nil {
				return 0, err
			}
		}
		if err := refreshTaskReminder(tx, task.ID); err != nil {
			return 0, err
		}
	}
	if _, err := tx.Exec(`DELETE FROM task_steps WHERE task_id=?`, task.ID); err != nil {
		return 0, err
	}
	for position, step := range task.Steps {
		if strings.TrimSpace(step.Title) != "" {
			if _, err := tx.Exec(`INSERT INTO task_steps(task_id,position,title,done) VALUES (?,?,?,?)`, task.ID, position, strings.TrimSpace(step.Title), step.Done); err != nil {
				return 0, err
			}
		}
	}
	// Keep attachments whose IDs remain on the form, then insert new bytes.
	ids := []any{task.ID}
	for _, attachment := range task.Attachments {
		if attachment.ID != 0 {
			ids = append(ids, attachment.ID)
		}
	}
	deleteQuery := `DELETE FROM attachments WHERE task_id=?`
	if len(ids) > 1 {
		deleteQuery += ` AND id NOT IN (` + strings.Repeat(`?,`, len(ids)-2) + `?)`
	}
	if _, err := tx.Exec(deleteQuery, ids...); err != nil {
		return 0, err
	}
	for _, attachment := range task.Attachments {
		if attachment.ID == 0 {
			if _, err := tx.Exec(`INSERT INTO attachments(task_id,name,data) VALUES (?,?,?)`, task.ID, attachment.Name, attachment.Data); err != nil {
				return 0, err
			}
		}
	}
	if editorLink != nil {
		encoded, err := json.Marshal(editorLink)
		if err != nil {
			return 0, err
		}
		if _, err := tx.Exec(`INSERT INTO settings(key,value) VALUES (?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`,
			fmt.Sprintf("%s%d", editorLinkPrefix, task.ID), string(encoded)); err != nil {
			return 0, err
		}
	}
	return task.ID, tx.Commit()
}

func (store *Store) SetState(id int64, state State, stageID int64, now time.Time) error {
	tx, err := store.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	task, err := readTask(tx.QueryRow(`SELECT `+taskFields+` FROM tasks WHERE id=? AND deleted_at=0`, id), false)
	if err != nil {
		return err
	}
	if task.State == Done && state == Done {
		return nil
	}
	started := task.StartedOn
	if state == Active && task.State != Active {
		started = now.Format(DateLayout)
	}
	if state == Pending {
		started = ""
	}
	var completed int64
	if state == Done {
		completed = now.Unix()
	}
	if state == Pending {
		stageID = 0
	} else if state != Active {
		stageID = task.StageID
	}
	if _, err := tx.Exec(`UPDATE tasks SET state=?,stage_id=NULLIF(?,0),started_on=?,completed_at=? WHERE id=?`, state, stageID, started, completed, id); err != nil {
		return err
	}
	if state == Done && task.Repeat != NoRepeat {
		if err := nextOccurrence(tx, task, now); err != nil {
			return err
		}
	}
	if state == Done && task.ProjectFollowUp {
		if err := addProjectEvent(tx, task.ProjectID, task.ProjectPhaseID, "已跟进 · "+task.Title, task.Notes, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func nextOccurrence(tx *sql.Tx, task Task, now time.Time) error {
	actual, err := time.Parse(DateLayout, task.Due)
	if err != nil {
		actual, _ = time.Parse(DateLayout, now.Format(DateLayout))
	}
	date := actual
	// The scheduled occurrence, rather than a subsequent manual date edit, keeps retries idempotent.
	if original, err := time.Parse(DateLayout, task.Occurrence); err == nil {
		date = original
	}
	if task.Repeat == Monthly && task.repeatMonthDay == 0 {
		task.repeatMonthDay = date.Day()
	}
	next := task.nextDue(date)
	nextDate := next.Format(DateLayout)
	series := task.SeriesID
	if series == 0 {
		series = task.ID
		if _, err := tx.Exec(`UPDATE tasks SET series_id=?,occurrence=? WHERE id=?`, series, date.Format(DateLayout), task.ID); err != nil {
			return err
		}
	}
	days := int((next.Unix() - actual.Unix()) / 86400)
	scheduled := task.ScheduledAt
	if start, err := time.Parse(TimestampLayout, scheduled); err == nil {
		scheduled = start.AddDate(0, 0, days).Format(TimestampLayout)
	}
	result, err := tx.Exec(`INSERT INTO tasks(title,notes,source,due,repeat_rule,repeat_days,repeat_interval,repeat_month_day,series_id,occurrence,created_at,project_id,project_phase_id,category_id,scheduled_at,duration_minutes,parent_id)
        VALUES (?,?,?,?,?,?,?,?,?,?,?,NULLIF(?,0),NULLIF(?,0),NULLIF(?,0),?,?,NULLIF(?,0)) ON CONFLICT(series_id,occurrence) WHERE series_id <> 0 DO NOTHING`,
		task.Title, task.Notes, task.Source, nextDate, task.Repeat, task.RepeatDays, task.RepeatInterval, task.repeatMonthDay,
		series, nextDate, now.Unix(), task.ProjectID, task.ProjectPhaseID, task.CategoryID, scheduled, task.DurationMinutes, task.ParentID)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil || affected == 0 {
		return err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return err
	}
	times, err := taskReminderTimes(tx, task.ID)
	if err != nil {
		return err
	}
	for index, at := range times {
		times[index] = time.Unix(at, 0).In(now.Location()).AddDate(0, 0, days).Unix()
	}
	if len(times) > 0 {
		if err := replaceTaskReminders(tx, id, times); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`INSERT INTO task_steps(task_id,position,title,done) SELECT ?,position,title,0 FROM task_steps WHERE task_id=?`, id, task.ID); err != nil {
		return err
	}
	_, err = tx.Exec(`INSERT INTO attachments(task_id,name,data) SELECT ?,name,data FROM attachments WHERE task_id=?`, id, task.ID)
	return err
}

func (store *Store) Schedule(id int64, date string) error {
	if date != "" {
		if _, err := time.Parse(DateLayout, date); err != nil {
			return err
		}
	}
	result, err := store.db.Exec(`UPDATE tasks SET due=? WHERE id=? AND project_follow_up=0 AND deleted_at=0`, date, id)
	if err != nil {
		return err
	}
	if changed, err := result.RowsAffected(); err == nil && changed == 0 {
		return errors.New("项目跟进请通过提醒时间改期")
	}
	return nil
}

func (store *Store) Archive(id int64, archived bool) error {
	_, err := store.db.Exec(`UPDATE tasks SET archived=? WHERE id=?`, archived, id)
	return err
}

func (store *Store) SetUrgent(id int64, urgent bool) error {
	result, err := store.db.Exec(`UPDATE tasks SET urgent=? WHERE id=?`, urgent, id)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err == nil && affected == 0 {
		return errors.New("任务已不存在")
	}
	return err
}

func (store *Store) Delete(id int64) error {
	_, err := store.db.Exec(`DELETE FROM tasks WHERE id=?`, id)
	return err
}

func (store *Store) Stages() ([]Stage, error) {
	rows, err := store.db.Query(`SELECT id,name FROM task_stages ORDER BY position,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var stages []Stage
	for rows.Next() {
		var stage Stage
		if err := rows.Scan(&stage.ID, &stage.Name); err != nil {
			return nil, err
		}
		stages = append(stages, stage)
	}
	return stages, rows.Err()
}

func (store *Store) SaveConfiguration(settings Settings, stages []Stage) error {
	return store.saveStages(stages, &settings)
}

func (store *Store) SaveStages(stages []Stage) error {
	return store.saveStages(stages, nil)
}

func (store *Store) saveStages(stages []Stage, settings *Settings) error {
	if len(stages) == 0 {
		return errors.New("至少保留一个进行中阶段")
	}
	names := make([]string, 0, len(stages))
	for _, stage := range stages {
		name := strings.ToLower(strings.TrimSpace(stage.Name))
		if name == "" || len([]rune(name)) > 30 || strings.ContainsRune(name, '\x01') {
			return errors.New("阶段名称需为 1 到 30 个字符")
		}
		if slices.Contains(names, name) {
			return errors.New("阶段名称不能重复")
		}
		names = append(names, name)
	}
	tx, err := store.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Temporary names allow swapping two existing names in the same transaction.
	if _, err := tx.Exec(`UPDATE task_stages SET name=char(1)||hex(randomblob(16))`); err != nil {
		return err
	}
	for position, stage := range stages {
		if stage.ID == 0 {
			_, err = tx.Exec(`INSERT INTO task_stages(name,position) VALUES (?,?)`, strings.TrimSpace(stage.Name), position)
		} else {
			err = tx.QueryRow(`UPDATE task_stages SET name=?,position=? WHERE id=? AND substr(name,1,1)=char(1) RETURNING id`,
				strings.TrimSpace(stage.Name), position, stage.ID).Scan(&stage.ID)
			if errors.Is(err, sql.ErrNoRows) {
				return errors.New("阶段列表已变更，请重新打开设置")
			}
		}
		if err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM task_stages WHERE substr(name,1,1)=char(1)`); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE tasks SET stage_id=(SELECT id FROM task_stages ORDER BY position,id LIMIT 1) WHERE state=1 AND stage_id IS NULL`); err != nil {
		return err
	}
	if settings != nil {
		config, err := json.Marshal(settings)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO settings(key,value) VALUES ('app',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, string(config)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (store *Store) Settings() (Settings, error) {
	return store.SettingsWithDefaults(DefaultSettings())
}

func (store *Store) SettingsWithDefaults(settings Settings) (Settings, error) {
	err := store.GetJSON("app", &settings)
	return settings, err
}

func (store *Store) SaveSettings(settings Settings) error {
	config, err := json.Marshal(settings)
	if err != nil {
		return err
	}
	_, err = store.db.Exec(`INSERT INTO settings(key,value) VALUES ('app',?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, string(config))
	return err
}

func (store *Store) GetJSON(key string, value any) error {
	var content string
	err := store.db.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&content)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal([]byte(content), value)
}

func (store *Store) SetJSON(key string, value any) error {
	content, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = store.db.Exec(`INSERT INTO settings(key,value) VALUES (?,?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, string(content))
	return err
}

func (store *Store) Snapshot(ctx context.Context, path string) error {
	_, err := store.db.ExecContext(ctx, `VACUUM INTO ?`, path)
	return err
}
