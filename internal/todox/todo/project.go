package todo

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

const projectSchema = `
CREATE TABLE projects (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL, notes TEXT NOT NULL
);
CREATE TABLE project_phases (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	position INTEGER NOT NULL,
	name TEXT NOT NULL, waiting_for TEXT NOT NULL DEFAULT '',
	plan_start TEXT NOT NULL DEFAULT '', plan_end TEXT NOT NULL DEFAULT '',
	deadline TEXT NOT NULL DEFAULT '', completed_at INTEGER NOT NULL DEFAULT 0,
	UNIQUE(project_id,position)
);
CREATE TABLE project_events (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	project_id INTEGER NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	phase_id INTEGER REFERENCES project_phases(id) ON DELETE SET NULL,
	title TEXT NOT NULL, notes TEXT NOT NULL, at INTEGER NOT NULL
);
CREATE INDEX project_events_by_project ON project_events(project_id,id);
ALTER TABLE tasks ADD COLUMN project_id INTEGER REFERENCES projects(id) ON DELETE SET NULL;
ALTER TABLE tasks ADD COLUMN project_phase_id INTEGER REFERENCES project_phases(id) ON DELETE SET NULL;
ALTER TABLE tasks ADD COLUMN project_follow_up INTEGER NOT NULL DEFAULT 0 CHECK(project_follow_up IN (0,1));
CREATE INDEX tasks_by_project ON tasks(project_id);
`

const projectFields = "id,name,notes"
const projectPhaseFields = "id,project_id,position,name,waiting_for,plan_start,plan_end,deadline,completed_at"
const projectEventFields = "id,project_id,phase_id,title,notes,at"

type Project struct {
	ID          int64
	Name, Notes string
	Phases      []ProjectPhase
}

type ProjectPhase struct {
	ID, ProjectID                int64
	Position                     int
	Name, WaitingFor             string
	PlanStart, PlanEnd, Deadline string
	CompletedAt                  int64
}

type ProjectEvent struct {
	ID           int64
	Title, Notes string
	At           int64
}

const ProjectEventsPageSize = 60

func (project Project) CurrentPhase() ProjectPhase {
	for _, phase := range project.Phases {
		if phase.CompletedAt == 0 {
			return phase
		}
	}
	return ProjectPhase{}
}

func (phase ProjectPhase) PlanLabel() string {
	if phase.PlanStart == "" {
		return "待定"
	}
	if phase.PlanEnd == "" || phase.PlanEnd == phase.PlanStart {
		return phase.PlanStart
	}
	return phase.PlanStart + " 至 " + phase.PlanEnd
}

func (phase ProjectPhase) ScheduleStatus(now time.Time) string {
	if phase.CompletedAt != 0 {
		return ""
	}
	day := now.Format(DateLayout)
	if phase.Deadline != "" && phase.Deadline < day {
		return "已逾期"
	}
	if end := phase.PlanEnd; end != "" && end < day || end == "" && phase.PlanStart != "" && phase.PlanStart < day {
		return "需复核排期"
	}
	return ""
}

func (store *Store) Projects() ([]Project, error) {
	rows, err := store.db.Query(`SELECT ` + projectFields + ` FROM projects ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var projects []Project
	positions := make(map[int64]int)
	for rows.Next() {
		var project Project
		if err := rows.Scan(&project.ID, &project.Name, &project.Notes); err != nil {
			return nil, err
		}
		positions[project.ID] = len(projects)
		projects = append(projects, project)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(projects) == 0 {
		return nil, nil
	}
	phases, err := store.db.Query(`SELECT ` + projectPhaseFields + ` FROM project_phases ORDER BY project_id,position`)
	if err != nil {
		return nil, err
	}
	defer phases.Close()
	for phases.Next() {
		phase, err := readProjectPhase(phases)
		if err != nil {
			return nil, err
		}
		index, ok := positions[phase.ProjectID]
		if !ok {
			return nil, errors.New("阶段所属项目不存在")
		}
		projects[index].Phases = append(projects[index].Phases, phase)
	}
	return projects, phases.Err()
}

func readProjectPhase(row scanner) (ProjectPhase, error) {
	var phase ProjectPhase
	err := row.Scan(&phase.ID, &phase.ProjectID, &phase.Position, &phase.Name, &phase.WaitingFor,
		&phase.PlanStart, &phase.PlanEnd, &phase.Deadline, &phase.CompletedAt)
	return phase, err
}

func (store *Store) SaveProject(project Project, phaseNames []string, now time.Time) (int64, error) {
	project.Name = strings.TrimSpace(project.Name)
	if project.Name == "" || utf8.RuneCountInString(project.Name) > 100 {
		return 0, errors.New("项目名称需要 1 到 100 个字符")
	}
	if project.ID != 0 {
		_, err := store.db.Exec(`UPDATE projects SET name=?,notes=? WHERE id=?`, project.Name, project.Notes, project.ID)
		return project.ID, err
	}
	if len(phaseNames) < 1 || len(phaseNames) > 30 {
		return 0, errors.New("每个项目需要 1 到 30 个阶段")
	}
	tx, err := store.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	result, err := tx.Exec(`INSERT INTO projects(name,notes) VALUES (?,?)`, project.Name, project.Notes)
	if err != nil {
		return 0, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return 0, err
	}
	for position, name := range phaseNames {
		name = strings.TrimSpace(name)
		if !validPhaseName(name) {
			return 0, errors.New("阶段名称需要 1 到 50 个字符")
		}
		if _, err := tx.Exec(`INSERT INTO project_phases(project_id,position,name) VALUES (?,?,?)`, id, position, name); err != nil {
			return 0, err
		}
	}
	if err := addProjectEvent(tx, id, 0, "创建项目", "开始 "+strings.TrimSpace(phaseNames[0]), now); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

func validPhaseName(name string) bool {
	return name != "" && utf8.RuneCountInString(name) <= 50
}

func (store *Store) SaveProjectPhase(phase ProjectPhase, reason string, now time.Time) error {
	phase.Name, phase.WaitingFor = strings.TrimSpace(phase.Name), strings.TrimSpace(phase.WaitingFor)
	if !validPhaseName(phase.Name) {
		return errors.New("阶段名称需要 1 到 50 个字符")
	}
	phase.PlanStart, phase.PlanEnd, phase.Deadline = strings.TrimSpace(phase.PlanStart), strings.TrimSpace(phase.PlanEnd), strings.TrimSpace(phase.Deadline)
	for _, date := range []struct{ label, value string }{{"预计开始", phase.PlanStart}, {"预计结束", phase.PlanEnd}, {"正式截止", phase.Deadline}} {
		if date.value != "" {
			if _, err := time.Parse(DateLayout, date.value); err != nil {
				return fmt.Errorf("%s应为 YYYY-MM-DD", date.label)
			}
		}
	}
	if phase.PlanEnd != "" && (phase.PlanStart == "" || phase.PlanEnd < phase.PlanStart) {
		return errors.New("预计结束需要对应的开始日期，且应在开始当天或之后")
	}
	tx, err := store.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if phase.ID == 0 {
		var count int
		if err := tx.QueryRow(`SELECT count(*) FROM project_phases WHERE project_id=?`, phase.ProjectID).Scan(&count); err != nil {
			return err
		}
		if count >= 30 {
			return errors.New("每个项目最多 30 个阶段")
		}
		result, err := tx.Exec(`INSERT INTO project_phases(project_id,position,name,waiting_for,plan_start,plan_end,deadline) VALUES (?,?,?,?,?,?,?)`,
			phase.ProjectID, count, phase.Name, phase.WaitingFor, phase.PlanStart, phase.PlanEnd, phase.Deadline)
		if err != nil {
			return err
		}
		id, err := result.LastInsertId()
		if err != nil {
			return err
		}
		if err := addProjectEvent(tx, phase.ProjectID, id, "新增阶段 · "+phase.Name, "", now); err != nil {
			return err
		}
		return tx.Commit()
	}
	before, err := readProjectPhase(tx.QueryRow(`SELECT `+projectPhaseFields+` FROM project_phases WHERE id=? AND project_id=?`, phase.ID, phase.ProjectID))
	if err != nil {
		return err
	}
	var changes []string
	planChanged := before.PlanStart != phase.PlanStart || before.PlanEnd != phase.PlanEnd
	deadlineChanged := before.Deadline != phase.Deadline
	if planChanged || deadlineChanged {
		reason = strings.TrimSpace(reason)
		if reason == "" && (planChanged && before.PlanStart != "" || deadlineChanged && before.Deadline != "") {
			return errors.New("请填写排期变更原因")
		}
		if planChanged {
			changes = append(changes, "预计 "+before.PlanLabel()+" → "+phase.PlanLabel())
		}
		if deadlineChanged {
			changes = append(changes, "正式截止 "+deadlineLabel(before.Deadline)+" → "+deadlineLabel(phase.Deadline))
		}
		if reason != "" {
			changes = append(changes, "原因 · "+reason)
		}
	}
	if before.Name != phase.Name {
		changes = append(changes, before.Name+" → "+phase.Name)
	}
	if before.WaitingFor != phase.WaitingFor {
		if phase.WaitingFor == "" {
			changes = append(changes, "结束等待 · "+before.WaitingFor)
		} else {
			changes = append(changes, "等待 · "+phase.WaitingFor)
		}
	}
	if len(changes) == 0 {
		return nil
	}
	if _, err := tx.Exec(`UPDATE project_phases SET name=?,waiting_for=?,plan_start=?,plan_end=?,deadline=? WHERE id=?`,
		phase.Name, phase.WaitingFor, phase.PlanStart, phase.PlanEnd, phase.Deadline, phase.ID); err != nil {
		return err
	}
	if err := addProjectEvent(tx, phase.ProjectID, phase.ID, "更新阶段 · "+phase.Name, strings.Join(changes, "\n"), now); err != nil {
		return err
	}
	return tx.Commit()
}

func deadlineLabel(date string) string {
	if date == "" {
		return "未设"
	}
	return date
}

func (store *Store) CompleteProjectPhase(projectID, phaseID int64, notes string, now time.Time) error {
	tx, err := store.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	phase, err := readProjectPhase(tx.QueryRow(`SELECT `+projectPhaseFields+` FROM project_phases WHERE project_id=? AND completed_at=0 ORDER BY position LIMIT 1`, projectID))
	if errors.Is(err, sql.ErrNoRows) || err == nil && phase.ID != phaseID {
		return errors.New("请完成当前阶段")
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE project_phases SET completed_at=? WHERE id=?`, now.Unix(), phase.ID); err != nil {
		return err
	}
	if err := addProjectEvent(tx, projectID, phase.ID, "完成阶段 · "+phase.Name, notes, now); err != nil {
		return err
	}
	var next ProjectPhase
	next, err = readProjectPhase(tx.QueryRow(`SELECT `+projectPhaseFields+` FROM project_phases WHERE project_id=? AND completed_at=0 ORDER BY position LIMIT 1`, projectID))
	if errors.Is(err, sql.ErrNoRows) {
		err = addProjectEvent(tx, projectID, 0, "项目已完成", "", now)
	} else if err == nil {
		err = addProjectEvent(tx, projectID, next.ID, "进入阶段 · "+next.Name, "", now)
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (store *Store) ReopenProjectPhase(projectID, phaseID int64, now time.Time) error {
	tx, err := store.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	phase, err := readProjectPhase(tx.QueryRow(`SELECT `+projectPhaseFields+`
		FROM project_phases WHERE project_id=? AND completed_at<>0 ORDER BY position DESC LIMIT 1`, projectID))
	if errors.Is(err, sql.ErrNoRows) || err == nil && phase.ID != phaseID {
		return errors.New("只能重新打开最近完成的阶段")
	}
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE project_phases SET completed_at=0 WHERE id=?`, phase.ID); err != nil {
		return err
	}
	if err := addProjectEvent(tx, projectID, phase.ID, "重新打开阶段 · "+phase.Name, "", now); err != nil {
		return err
	}
	return tx.Commit()
}

func (store *Store) ProjectEvents(projectID, beforeID int64) ([]ProjectEvent, bool, error) {
	query := `SELECT id,title,notes,at FROM project_events WHERE project_id=?`
	args := []any{projectID}
	if beforeID != 0 {
		query += ` AND id<?`
		args = append(args, beforeID)
	}
	args = append(args, ProjectEventsPageSize+1)
	rows, err := store.db.Query(query+` ORDER BY id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	var events []ProjectEvent
	for rows.Next() {
		var event ProjectEvent
		if err := rows.Scan(&event.ID, &event.Title, &event.Notes, &event.At); err != nil {
			return nil, false, err
		}
		events = append(events, event)
	}
	more := len(events) > ProjectEventsPageSize
	if more {
		events[ProjectEventsPageSize] = ProjectEvent{}
		events = events[:ProjectEventsPageSize]
	}
	return events, more, rows.Err()
}

func (store *Store) NoteProject(projectID int64, notes string, now time.Time) error {
	notes = strings.TrimSpace(notes)
	if notes == "" {
		return errors.New("请输入跟进记录")
	}
	return addProjectEvent(store.db, projectID, 0, "跟进记录", notes, now)
}

func addProjectEvent(target interface {
	Exec(string, ...any) (sql.Result, error)
}, projectID, phaseID int64, title, notes string, now time.Time) error {
	_, err := target.Exec(`INSERT INTO project_events(project_id,phase_id,title,notes,at) VALUES (?,NULLIF(?,0),?,?,?)`,
		projectID, phaseID, title, strings.TrimSpace(notes), now.Unix())
	return err
}
