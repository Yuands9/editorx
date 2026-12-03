package todo

import (
	"database/sql"
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

const seedTaskCategories = `INSERT INTO task_categories(name,color) VALUES ('工作',0x5686B4),('生活',0xD06E66),('学习',0x9776C6);`

const categorySchema = `
CREATE TABLE task_categories (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL CHECK(length(trim(name)) BETWEEN 1 AND 24) COLLATE NOCASE UNIQUE,
    color INTEGER NOT NULL CHECK(color BETWEEN 1 AND 16777215)
);
ALTER TABLE tasks ADD COLUMN category_id INTEGER REFERENCES task_categories(id) ON DELETE SET NULL;
CREATE INDEX tasks_by_category ON tasks(category_id);
` + seedTaskCategories

const categorySidebarSchema = `
ALTER TABLE task_categories ADD COLUMN position INTEGER NOT NULL DEFAULT 0 CHECK(position >= 0);
ALTER TABLE task_categories ADD COLUMN hidden INTEGER NOT NULL DEFAULT 0 CHECK(hidden IN (0, 1));
UPDATE task_categories SET position=id;
`

type Category struct {
	ID     int64
	Name   string
	Color  uint32 // RGB, 0xRRGGBB.
	Hidden bool   // Omit from the sidebar while keeping the category available on tasks.
}

type CategoryColor struct {
	Name  string
	Color uint32
}

const DefaultCategoryColor = 0x5686B4

func CategoryColors() [8]CategoryColor {
	return [...]CategoryColor{
		{"蓝色", DefaultCategoryColor}, {"青色", 0x318C96}, {"绿色", 0x50975E}, {"琥珀色", 0xBC8639},
		{"珊瑚色", 0xD06E66}, {"粉色", 0xC86F9A}, {"紫色", 0x9776C6}, {"灰色", 0x89919E},
	}
}

func (store *Store) Categories() ([]Category, error) {
	rows, err := store.db.Query(`SELECT id,name,color,hidden FROM task_categories ORDER BY position,id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var categories []Category
	for rows.Next() {
		var category Category
		if err := rows.Scan(&category.ID, &category.Name, &category.Color, &category.Hidden); err != nil {
			return nil, err
		}
		categories = append(categories, category)
	}
	return categories, rows.Err()
}

func (store *Store) SaveCategory(category Category) (int64, error) {
	category.Name = strings.TrimSpace(category.Name)
	if length := utf8.RuneCountInString(category.Name); length < 1 || length > 24 {
		return 0, errors.New("分类名称需要 1 至 24 个字符")
	}
	if category.Color == 0 || category.Color > 0xFFFFFF {
		return 0, errors.New("请选择有效的分类颜色")
	}
	var id int64
	var err error
	if category.ID == 0 {
		err = store.db.QueryRow(`INSERT INTO task_categories(name,color,position)
			VALUES (?,?,(SELECT COALESCE(MAX(position)+1,0) FROM task_categories)) RETURNING id`, category.Name, category.Color).Scan(&id)
	} else {
		err = store.db.QueryRow(`UPDATE task_categories SET name=?,color=? WHERE id=? RETURNING id`, category.Name, category.Color, category.ID).Scan(&id)
	}
	if sqliteUniqueConstraint(err) {
		return 0, errors.New("分类名称已存在")
	}
	if errors.Is(err, sql.ErrNoRows) {
		return 0, errors.New("分类已不存在")
	}
	return id, err
}

func (store *Store) SetCategoryHidden(id int64, hidden bool) error {
	var updated int64
	err := store.db.QueryRow(`UPDATE task_categories SET hidden=? WHERE id=? RETURNING id`, hidden, id).Scan(&updated)
	if errors.Is(err, sql.ErrNoRows) {
		return errors.New("分类已不存在")
	}
	return err
}

// MoveCategory places id before beforeID, or at the end when beforeID is zero.
func (store *Store) MoveCategory(id, beforeID int64) error {
	tx, err := store.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	rows, err := tx.Query(`SELECT id FROM task_categories ORDER BY position,id`)
	if err != nil {
		return err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var categoryID int64
		if err := rows.Scan(&categoryID); err != nil {
			return err
		}
		ids = append(ids, categoryID)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	source := slices.Index(ids, id)
	if source < 0 {
		return errors.New("要移动的分类已不存在")
	}
	if id == beforeID {
		return nil
	}
	ids = slices.Delete(ids, source, source+1)
	target := len(ids)
	if beforeID != 0 {
		target = slices.Index(ids, beforeID)
		if target < 0 {
			return errors.New("目标位置的分类已不存在")
		}
	}
	ids = slices.Insert(ids, target, id)
	for position, categoryID := range ids {
		if _, err := tx.Exec(`UPDATE task_categories SET position=? WHERE id=?`, position, categoryID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (store *Store) DeleteCategory(id int64) error {
	_, err := store.db.Exec(`DELETE FROM task_categories WHERE id=?`, id)
	return err
}
