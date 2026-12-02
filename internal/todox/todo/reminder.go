package todo

import (
	"database/sql"
	"errors"
)

// NextReminder looks up only the metadata the desktop scheduler needs. With a
// task ID, it checks whether an already displayed reminder is still actionable.
func (store *Store) NextReminder(id int64) (Task, error) {
	query := "SELECT id,title,reminder_at,project_follow_up FROM tasks WHERE reminder_at > 0 AND archived=0 AND state IN (0,1)"
	var row *sql.Row
	if id == 0 {
		row = store.db.QueryRow(query + " AND notified=0 ORDER BY reminder_at,id LIMIT 1")
	} else {
		row = store.db.QueryRow(query+" AND id=?", id)
	}
	var task Task
	err := row.Scan(&task.ID, &task.Title, &task.ReminderAt, &task.ProjectFollowUp)
	if errors.Is(err, sql.ErrNoRows) {
		return Task{}, nil
	}
	return task, err
}
