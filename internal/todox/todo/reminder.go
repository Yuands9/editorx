package todo

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

const reminderSchema = `
CREATE TABLE task_reminders (
    task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    due INTEGER NOT NULL CHECK(due > 0),
    notified INTEGER NOT NULL DEFAULT 0 CHECK(notified IN (0,1)),
    PRIMARY KEY(task_id,due)
);
CREATE INDEX pending_task_reminders ON task_reminders(due,task_id) WHERE notified=0;
`

const seedTaskReminders = `
INSERT INTO task_reminders(task_id,due,notified)
SELECT id,reminder_at,notified FROM tasks WHERE reminder_at>0;`

type reminderReader interface {
	Query(string, ...any) (*sql.Rows, error)
}

func taskReminderTimes(db reminderReader, id int64) ([]int64, error) {
	rows, err := db.Query(`SELECT due FROM task_reminders WHERE task_id=? ORDER BY due`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	times := []int64{}
	for rows.Next() {
		var due int64
		if err := rows.Scan(&due); err != nil {
			return nil, err
		}
		times = append(times, due)
	}
	return times, rows.Err()
}

func replaceTaskReminders(tx *sql.Tx, id int64, times []int64) error {
	query := `DELETE FROM task_reminders WHERE task_id=?`
	parameters := []any{id}
	if len(times) > 0 {
		query += ` AND due NOT IN (?` + strings.Repeat(",?", len(times)-1) + ")"
		for _, at := range times {
			parameters = append(parameters, at)
		}
	}
	if _, err := tx.Exec(query, parameters...); err != nil {
		return err
	}
	for _, at := range times {
		if _, err := tx.Exec(`INSERT INTO task_reminders(task_id,due) VALUES (?,?) ON CONFLICT(task_id,due) DO NOTHING`, id, at); err != nil {
			return err
		}
	}
	return refreshTaskReminder(tx, id)
}

// Keep the summary columns pointed at the next pending entry, or the last
// delivered entry when no reminders are left. Scheduling reads individual rows.
func refreshTaskReminder(tx *sql.Tx, id int64) error {
	_, err := tx.Exec(`WITH next AS (
		SELECT due,notified FROM task_reminders WHERE task_id=?
		ORDER BY notified,CASE WHEN notified=0 THEN due ELSE -due END LIMIT 1
	)
	UPDATE tasks SET reminder_at=COALESCE((SELECT due FROM next),0),
		notified=COALESCE((SELECT notified FROM next),0) WHERE id=?`, id, id)
	return err
}

// NextReminder looks up the next pending reminder or checks a displayed occurrence.
func (store *Store) NextReminder(id int64, occurrence ...int64) (Task, error) {
	query := `SELECT t.id,t.title,r.due,t.project_follow_up FROM task_reminders r
		JOIN tasks t ON t.id=r.task_id WHERE t.archived=0 AND t.deleted_at=0 AND t.state IN (0,1)`
	var row *sql.Row
	if id == 0 {
		row = store.db.QueryRow(query + " AND r.notified=0 ORDER BY r.due,t.id LIMIT 1")
	} else if len(occurrence) > 0 && occurrence[0] != 0 {
		row = store.db.QueryRow(query+" AND t.id=? AND r.due=?", id, occurrence[0])
	} else {
		row = store.db.QueryRow(query+" AND t.id=? ORDER BY r.notified,r.due LIMIT 1", id)
	}
	var task Task
	err := row.Scan(&task.ID, &task.Title, &task.ReminderAt, &task.ProjectFollowUp)
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, nil
	}
	return task, err
}

func (store *Store) SetReminder(id, at int64) error {
	return store.changeReminder(id, 0, at)
}

func (store *Store) SnoozeReminder(id, occurrence, at int64) error {
	return store.changeReminder(id, occurrence, at)
}

func (store *Store) changeReminder(id, occurrence, at int64) error {
	tx, err := store.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var primary int64
	var followUp bool
	if err := tx.QueryRow(`SELECT reminder_at,project_follow_up FROM tasks WHERE id=? AND deleted_at=0`, id).Scan(&primary, &followUp); err != nil {
		return err
	}
	if at < 0 {
		return errors.New("提醒时间无效")
	}
	if at == 0 && followUp {
		return errors.New("项目跟进需要保留提醒时间")
	}
	if at == 0 {
		if err := replaceTaskReminders(tx, id, nil); err != nil {
			return err
		}
		return tx.Commit()
	}
	if occurrence != 0 {
		var exists bool
		if err := tx.QueryRow(`SELECT EXISTS(SELECT 1 FROM task_reminders WHERE task_id=? AND due=?)`, id, occurrence).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return errors.New("这条提醒已修改或移除")
		}
	} else {
		occurrence = primary
	}
	if _, err := tx.Exec(`DELETE FROM task_reminders WHERE task_id=? AND due=?`, id, occurrence); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO task_reminders(task_id,due) VALUES (?,?) ON CONFLICT(task_id,due) DO UPDATE SET notified=0`, id, at); err != nil {
		return err
	}
	if followUp {
		day := time.Unix(at, 0).In(time.Local).Format(DateLayout)
		if _, err := tx.Exec(`UPDATE tasks SET due=? WHERE id=?`, day, id); err != nil {
			return err
		}
	}
	if err := refreshTaskReminder(tx, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (store *Store) MarkNotified(id, due int64) error {
	tx, err := store.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE task_reminders SET notified=1 WHERE task_id=? AND due=?`, id, due); err != nil {
		return err
	}
	if err := refreshTaskReminder(tx, id); err != nil {
		return err
	}
	return tx.Commit()
}
