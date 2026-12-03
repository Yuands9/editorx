package todo

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"time"
)

// Links live in the existing settings table so standalone TodoX backups and
// restores preserve them without changing the database schema version.
type EditorLink struct {
	Path string `json:"path"`
	Line int    `json:"line"`
}

const editorLinkPrefix = "editorx.file."
const editorLinkCleanupTrigger = "editorx_delete_task_link"

func (store *Store) PrepareEditorLinks() error {
	_, err := store.db.Exec(`CREATE TRIGGER IF NOT EXISTS ` + editorLinkCleanupTrigger + ` AFTER DELETE ON tasks
BEGIN
    DELETE FROM settings WHERE key = '` + editorLinkPrefix + `' || OLD.id;
END`)
	return err
}

// SnapshotSharedEditorData copies the old database only if EditorX previously
// opened it. The source may still be open by standalone TodoX.
func SnapshotSharedEditorData(ctx context.Context, source, destination string) (bool, error) {
	db, err := openDatabase(source, "ro")
	if err != nil {
		return false, err
	}
	defer db.Close()
	var shared bool
	if err := db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM sqlite_schema WHERE type='trigger' AND name=?)`,
		editorLinkCleanupTrigger).Scan(&shared); err != nil || !shared {
		return false, err
	}
	if _, err := db.ExecContext(ctx, `VACUUM INTO ?`, destination); err != nil {
		return false, err
	}
	info, err := inspectSnapshot(ctx, destination)
	if err != nil || info.Format == schemaVersion {
		return err == nil, err
	}
	// Upgrade the staged copy before the workbench publishes it.
	copyDB, err := openDatabase(destination, "rw")
	if err != nil {
		return false, err
	}
	err = (&Store{db: copyDB}).init()
	if err := errors.Join(err, copyDB.Close()); err != nil {
		return false, err
	}
	_, err = inspectSnapshot(ctx, destination)
	return err == nil, err
}

func (store *Store) EditorLink(id int64) (EditorLink, error) {
	var link EditorLink
	err := store.GetJSON(editorLinkPrefix+strconv.FormatInt(id, 10), &link)
	return link, err
}

func (store *Store) SaveEditorTask(task Task, link EditorLink, now time.Time) (int64, error) {
	if !filepath.IsAbs(link.Path) || link.Line < 1 {
		return 0, errors.New("无效的编辑器文件位置")
	}
	return store.save(task, now, true, &link)
}
