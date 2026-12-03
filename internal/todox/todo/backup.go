package todo

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const maxBackupBytes = 2 << 30

var autoBackupName = regexp.MustCompile(`^todox-auto-\d{8}-\d{6}\.zip$`)
var recoveryBackupName = regexp.MustCompile(`^todox-before-restore-\d{8}-\d{6}\.\d{9}\.zip$`)

func IsManagedBackupName(name string) bool {
	name = strings.ToLower(name)
	return autoBackupName.MatchString(name) || recoveryBackupName.MatchString(name)
}

func (store *Store) StorageUsage() (database, backups int64, err error) {
	for _, name := range []string{"todox.db", "todox.db-wal", "todox.db-shm", "todox.db-journal"} {
		file, statErr := os.Lstat(filepath.Join(store.Dir, name))
		if errors.Is(statErr, os.ErrNotExist) {
			continue
		}
		if statErr != nil {
			err = errors.Join(err, statErr)
		} else if file.Mode().IsRegular() {
			database += file.Size()
		}
	}
	files, readErr := os.ReadDir(filepath.Join(store.Dir, "backups"))
	if readErr != nil && !errors.Is(readErr, os.ErrNotExist) {
		err = errors.Join(err, readErr)
	}
	for _, file := range files {
		if !file.Type().IsRegular() || !strings.EqualFold(filepath.Ext(file.Name()), ".zip") {
			continue
		}
		info, infoErr := file.Info()
		if errors.Is(infoErr, os.ErrNotExist) {
			continue
		}
		if infoErr != nil {
			err = errors.Join(err, infoErr)
		} else {
			backups += info.Size()
		}
	}
	return database, backups, err
}

type StorageDetails struct {
	Database, Backups, Attachments, Reclaimable int64
}

func (store *Store) StorageDetails() (StorageDetails, error) {
	var details StorageDetails
	var err error
	details.Database, details.Backups, err = store.StorageUsage()
	queryErr := store.db.QueryRow(`
		SELECT (SELECT COALESCE(SUM(length(data)),0) FROM attachments),
			(SELECT freelist_count FROM pragma_freelist_count) *
			(SELECT page_size FROM pragma_page_size)
	`).Scan(&details.Attachments, &details.Reclaimable)
	return details, errors.Join(err, queryErr)
}

func (store *Store) CompactStorage(ctx context.Context) error {
	_, err := store.db.ExecContext(ctx, `VACUUM`)
	return err
}

type BackupInfo struct {
	Format      int       `json:"format"`
	CreatedAt   time.Time `json:"created_at"`
	Tasks       int       `json:"tasks"`
	Attachments int       `json:"attachments"`
}

type Restore struct {
	Info   BackupInfo
	folder string
	path   string
}

func (backup *Restore) Close() { _ = os.RemoveAll(backup.folder) }

// SQLite and ZIP operations may process gigabytes while the app is quitting.
type backupReader struct {
	ctx context.Context
	src io.Reader
}

func (r backupReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.Read(p)
}

// CreateExportFile stages an atomic replacement. The caller must close the
// file before renaming it and defer cleanup immediately after creation.
func (store *Store) CreateExportFile(destination, pattern string) (*os.File, func(), error) {
	dir := filepath.Dir(destination)
	cleanupDir := func() {}
	if store.NewExportTempDir != nil {
		var err error
		dir, err = store.NewExportTempDir(destination)
		if err != nil {
			return nil, nil, err
		}
		cleanupDir = func() { _ = os.Remove(dir) }
	}
	file, err := os.CreateTemp(dir, pattern)
	if err != nil {
		cleanupDir()
		return nil, nil, err
	}
	return file, func() {
		_ = file.Close()
		_ = os.Remove(file.Name())
		cleanupDir()
	}, nil
}

func (store *Store) Backup(ctx context.Context, destination string) error {
	if !strings.EqualFold(filepath.Ext(destination), ".zip") {
		return errors.New("请选择 .zip 备份文件")
	}
	temporary, err := os.MkdirTemp(store.SnapshotTempDir, "todox-backup-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temporary)
	snapshot := filepath.Join(temporary, "todox.db")
	if err := store.Snapshot(ctx, snapshot); err != nil {
		return err
	}
	size, err := os.Stat(snapshot)
	if err != nil {
		return err
	}
	if size.Size() > maxBackupBytes {
		return errors.New("任务库超过 2 GB，无法创建可恢复的 ZIP 备份")
	}
	info, err := inspectSnapshot(ctx, snapshot)
	if err != nil {
		return err
	}
	info.CreatedAt = time.Now()
	output, cleanup, err := store.CreateExportFile(destination, ".todox-backup-*.tmp")
	if err != nil {
		return err
	}
	defer cleanup()
	archive := zip.NewWriter(output)
	manifest, err := archive.Create("manifest.json")
	if err != nil {
		return err
	}
	if err := json.NewEncoder(manifest).Encode(info); err != nil {
		return err
	}
	data, err := archive.Create("todox.db")
	if err != nil {
		return err
	}
	file, err := os.Open(snapshot)
	if err != nil {
		return err
	}
	defer file.Close()
	if _, err := io.Copy(data, backupReader{ctx, file}); err != nil {
		return err
	}
	if err := archive.Close(); err != nil {
		return err
	}
	if err := output.Sync(); err != nil {
		return err
	}
	if err := output.Close(); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	return os.Rename(output.Name(), destination)
}

func PrepareRestore(source string) (*Restore, error) {
	return prepareRestore(context.Background(), "", source)
}

func (store *Store) PrepareRestore(ctx context.Context, source string) (*Restore, error) {
	return prepareRestore(ctx, store.SnapshotTempDir, source)
}

func prepareRestore(ctx context.Context, tempDir, source string) (*Restore, error) {
	archive, err := zip.OpenReader(source)
	if err != nil {
		return nil, fmt.Errorf("无法读取 TodoX 备份：%w", err)
	}
	defer archive.Close()
	if len(archive.File) != 2 {
		return nil, errors.New("不支持的 TodoX 备份结构")
	}
	data, err := archive.Open("todox.db")
	if err != nil {
		return nil, err
	}
	defer data.Close()
	manifest, err := archive.Open("manifest.json")
	if err != nil {
		return nil, err
	}
	defer manifest.Close()
	var expected BackupInfo
	if err := json.NewDecoder(io.LimitReader(manifest, 4096)).Decode(&expected); err != nil || expected.Format < 1 || expected.Format > schemaVersion || expected.CreatedAt.IsZero() {
		return nil, errors.New("无法识别备份清单版本")
	}
	temporary, err := os.MkdirTemp(tempDir, "todox-restore-")
	if err != nil {
		return nil, err
	}
	prepared := &Restore{folder: temporary, path: filepath.Join(temporary, "todox.db")}
	success := false
	defer func() {
		if !success {
			prepared.Close()
		}
	}()
	file, err := os.Create(prepared.path)
	if err != nil {
		return nil, err
	}
	size, copyErr := io.Copy(file, io.LimitReader(backupReader{ctx, data}, maxBackupBytes+1))
	closeErr := file.Close()
	if err := errors.Join(copyErr, closeErr); err != nil {
		return nil, err
	}
	if size > maxBackupBytes {
		return nil, errors.New("备份解压后超过 2 GB")
	}
	actual, err := inspectSnapshot(ctx, prepared.path)
	if err != nil {
		return nil, err
	}
	if actual.Format != expected.Format || actual.Tasks != expected.Tasks || actual.Attachments != expected.Attachments {
		return nil, errors.New("备份清单与实际数据不一致")
	}
	prepared.Info = expected
	success = true
	return prepared, nil
}

func inspectSnapshot(ctx context.Context, path string) (BackupInfo, error) {
	var info BackupInfo
	db, err := openDatabase(path, "ro")
	if err != nil {
		return info, err
	}
	defer db.Close()
	var appID, version int
	if err := db.QueryRowContext(ctx, `PRAGMA application_id`).Scan(&appID); err != nil {
		return info, err
	}
	if err := db.QueryRowContext(ctx, `PRAGMA user_version`).Scan(&version); err != nil {
		return info, err
	}
	if appID != applicationID || version < 1 {
		return info, errors.New("该数据库不是兼容的 TodoX 备份")
	}
	if version > schemaVersion {
		return info, fmt.Errorf("TodoX 数据格式为 %d，当前支持到 %d，请使用更新版本", version, schemaVersion)
	}
	info.Format = version
	var tables int
	err = db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema WHERE type='table' AND name IN ('tasks','task_stages','task_steps','attachments','settings') AND upper(sql) NOT LIKE 'CREATE VIRTUAL TABLE%'`).Scan(&tables)
	if err != nil || tables != 5 {
		return info, errors.New("备份缺少完整的 TodoX 表结构")
	}
	columns, err := db.QueryContext(ctx, "SELECT "+backupTaskFields(version)+" FROM tasks LIMIT 0")
	if err != nil {
		return info, fmt.Errorf("备份缺少 TodoX 数据格式 %d 所需的任务字段：%w", version, err)
	}
	if err := columns.Close(); err != nil {
		return info, err
	}
	if version >= 3 {
		err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema WHERE type='table'
			AND name IN ('projects','project_phases','project_events') AND upper(sql) NOT LIKE 'CREATE VIRTUAL TABLE%'`).Scan(&tables)
		if err != nil || tables != 3 {
			return info, errors.New("备份缺少项目表结构")
		}
		var invalidLinks int
		err = db.QueryRowContext(ctx, `SELECT count(*) FROM tasks LEFT JOIN project_phases ON project_phases.id=tasks.project_phase_id
			WHERE (tasks.project_phase_id IS NOT NULL AND (tasks.project_id IS NULL OR project_phases.project_id<>tasks.project_id))
			OR (tasks.project_follow_up=1 AND (tasks.project_phase_id IS NULL OR tasks.reminder_at=0 OR tasks.repeat_rule<>0))`).Scan(&invalidLinks)
		if err != nil || invalidLinks != 0 {
			return info, errors.New("备份中存在无效的项目待办或跟进")
		}
	}
	if version >= 4 {
		err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema WHERE type='table' AND name='task_reminders'
			AND upper(sql) NOT LIKE 'CREATE VIRTUAL TABLE%'`).Scan(&tables)
		if err != nil || tables != 1 {
			return info, errors.New("备份缺少任务提醒表结构")
		}
	}
	if version >= 5 {
		err := db.QueryRowContext(ctx, `SELECT count(*) FROM sqlite_schema WHERE type='table' AND name='task_categories'
			AND upper(sql) NOT LIKE 'CREATE VIRTUAL TABLE%'`).Scan(&tables)
		if err != nil || tables != 1 {
			return info, errors.New("备份缺少任务分类表结构")
		}
	}
	if version >= 6 {
		err := db.QueryRowContext(ctx, `SELECT count(*) FROM pragma_table_info('task_categories') WHERE name IN ('position','hidden')`).Scan(&tables)
		if err != nil || tables != 2 {
			return info, errors.New("备份缺少任务分类的显示设置")
		}
	}
	var check string
	if err := db.QueryRowContext(ctx, `PRAGMA quick_check`).Scan(&check); err != nil || check != "ok" {
		return info, errors.New("备份数据库完整性校验失败")
	}
	var violations int
	if err := db.QueryRowContext(ctx, `SELECT count(*) FROM pragma_foreign_key_check`).Scan(&violations); err != nil || violations != 0 {
		return info, errors.New("备份中存在无法关联的任务或附件")
	}
	err = db.QueryRowContext(ctx, `SELECT (SELECT count(*) FROM tasks), (SELECT count(*) FROM attachments)`).Scan(&info.Tasks, &info.Attachments)
	return info, err
}

func backupTaskFields(version int) string {
	switch version {
	case 1:
		return taskFieldsV1
	case 2:
		return taskFieldsV2
	case 3, 4:
		return taskFieldsV3
	case 5, 6:
		return taskFieldsV6
	case 7:
		return taskFieldsV7
	default:
		return taskFields
	}
}

func (store *Store) ApplyRestore(ctx context.Context, backup *Restore) error {
	if backup == nil {
		return errors.New("没有待恢复的备份")
	}
	recoveryDir := filepath.Join(store.Dir, "backups")
	if err := os.MkdirAll(recoveryDir, 0700); err != nil {
		return err
	}
	recovery := filepath.Join(recoveryDir, "todox-before-restore-"+time.Now().Format("20060102-150405.000000000")+".zip")
	if err := store.Backup(ctx, recovery); err != nil {
		return fmt.Errorf("恢复前备份失败：%w", err)
	}
	connection, err := store.db.Conn(ctx)
	if err != nil {
		return err
	}
	defer connection.Close()
	if _, err := connection.ExecContext(ctx, `ATTACH DATABASE ? AS incoming`, backup.path); err != nil {
		return err
	}
	defer connection.ExecContext(context.Background(), `DETACH DATABASE incoming`)
	tx, err := connection.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	fields := backupTaskFields(backup.Info.Format)
	replace := `
DELETE FROM tasks;
DELETE FROM task_categories;
DELETE FROM projects;
DELETE FROM task_stages;
DELETE FROM settings;
INSERT INTO task_stages(id,name,position) SELECT id,name,position FROM incoming.task_stages;
`
	switch {
	case backup.Info.Format >= 6:
		replace += `INSERT INTO task_categories(id,name,color,position,hidden) SELECT id,name,color,position,hidden FROM incoming.task_categories;`
	case backup.Info.Format == 5:
		replace += `INSERT INTO task_categories(id,name,color,position) SELECT id,name,color,id FROM incoming.task_categories;`
	default:
		replace += seedTaskCategories
	}
	if backup.Info.Format >= 3 {
		replace += `
INSERT INTO projects(` + projectFields + `) SELECT ` + projectFields + ` FROM incoming.projects;
INSERT INTO project_phases(` + projectPhaseFields + `) SELECT ` + projectPhaseFields + ` FROM incoming.project_phases;
INSERT INTO project_events(` + projectEventFields + `) SELECT ` + projectEventFields + ` FROM incoming.project_events;
`
	}
	replace += `
INSERT INTO tasks(` + fields + `) SELECT ` + fields + ` FROM incoming.tasks;
INSERT INTO task_steps(task_id,position,title,done) SELECT task_id,position,title,done FROM incoming.task_steps;
INSERT INTO attachments(id,task_id,name,data) SELECT id,task_id,name,data FROM incoming.attachments;
INSERT INTO settings(key,value) SELECT key,value FROM incoming.settings;
`
	if backup.Info.Format >= 4 {
		replace += `INSERT INTO task_reminders(task_id,due,notified) SELECT task_id,due,notified FROM incoming.task_reminders;`
	} else {
		replace += seedTaskReminders
	}
	if _, err := tx.ExecContext(ctx, replace); err != nil {
		return err
	}
	return tx.Commit()
}

func (store *Store) AutomaticBackup(ctx context.Context, now time.Time, keep int) error {
	dir := filepath.Join(store.Dir, "backups")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	if err := store.Backup(ctx, filepath.Join(dir, "todox-auto-"+now.Format("20060102-150405")+".zip")); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var old []string
	for _, entry := range entries {
		if entry.Type().IsRegular() && autoBackupName.MatchString(entry.Name()) {
			old = append(old, entry.Name())
		}
	}
	slices.SortFunc(old, func(a, b string) int { return strings.Compare(b, a) })
	if keep = max(keep, 1); len(old) > keep {
		for _, name := range old[keep:] {
			if err := os.Remove(filepath.Join(dir, name)); err != nil {
				return err
			}
		}
	}
	return nil
}
