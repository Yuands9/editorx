package todo

import (
	"errors"
	"strings"
	"time"
)

const DateLayout = "2006-01-02"
const TimestampLayout = "2006-01-02 15:04"
const MaxAttachmentBytes = 25 << 20
const MaxTaskAttachmentBytes = 100 << 20
const DefaultBallStyle = "a"

type State int

const (
	Pending State = iota
	Active
	Done
	Paused
)

type Repeat int

const (
	NoRepeat Repeat = iota
	Daily
	Weekly
	Weekdays
	SelectedWeekdays
	Monthly
	EveryNDays
)

type Task struct {
	ID              int64
	Title           string
	Notes           string
	Source          string
	Due             string // Local calendar date, YYYY-MM-DD.
	State           State
	StageID         int64
	CategoryID      int64 // Zero for an uncategorized task.
	Repeat          Repeat
	RepeatDays      int // Bit 0 is Monday.
	RepeatInterval  int // Number of days for EveryNDays.
	repeatMonthDay  int // Anchor for months shorter than the original due date.
	SeriesID        int64
	Occurrence      string
	CreatedAt       int64 // Unix seconds.
	StartedOn       string
	PlannedOn       string // Local calendar date chosen for the task.
	ScheduledAt     string // Local start of a reserved calendar slot.
	DurationMinutes int
	ParentID        int64
	DeletedAt       int64
	CompletedAt     int64   // Unix seconds.
	ReminderAt      int64   // Unix seconds, zero disables the reminder.
	Reminders       []int64 // Unix seconds for the full schedule in task details.
	Notified        bool
	Archived        bool
	Urgent          bool // Priority for this individual task.
	ProjectID       int64
	ProjectPhaseID  int64
	ProjectFollowUp bool
	StepCount       int
	DoneStepCount   int
	AttachmentCount int
	Steps           []Step
	Attachments     []Attachment
}

type Step struct {
	Position int // Position stored in task_steps. New steps use their order on save.
	Title    string
	Done     bool
}

type Attachment struct {
	ID   int64
	Name string
	Size int64
	Data []byte // Filled for new attachments or when loading a saved file.
}

type Stage struct {
	ID   int64
	Name string
}

type AIProfile struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Endpoint string `json:"endpoint"`
	Model    string `json:"model"`
	Provider string `json:"provider,omitempty"`
	Protocol string `json:"protocol,omitempty"`
	Auth     string `json:"auth,omitempty"`
	Direct   bool   `json:"direct,omitempty"`
	CLIPath  string `json:"cli_path,omitempty"`
}

const LegacyAIProfileID = "legacy"

type Settings struct {
	Theme           string      `json:"theme"`
	ShowBall        bool        `json:"show_ball"`
	BallStyle       string      `json:"ball_style"`
	BallMaterial    string      `json:"ball_material,omitempty"`
	BallEyes        string      `json:"ball_eyes,omitempty"`
	BallOpacity     int         `json:"ball_opacity"`
	BallAutoHide    bool        `json:"ball_auto_hide"`
	BallAnimations  bool        `json:"ball_animations"`
	Compact         bool        `json:"compact"`
	SortByDue       bool        `json:"sort_by_due"`
	Hotkey          string      `json:"hotkey"`
	CaptureHotkey   string      `json:"capture_hotkey"`
	FocusMinutes    int         `json:"focus_minutes"`
	FocusEnd        int64       `json:"focus_end"`
	SnoozeMinutes   int         `json:"snooze_minutes"`
	QuietStart      string      `json:"quiet_start"`
	QuietEnd        string      `json:"quiet_end"`
	AutoBackup      string      `json:"auto_backup"`
	BackupKeep      int         `json:"backup_keep"`
	LastBackup      int64       `json:"last_backup"`
	AIEndpoint      string      `json:"ai_endpoint"`
	AIModel         string      `json:"ai_model"`
	AIProfiles      []AIProfile `json:"ai_profiles,omitempty"`
	ActiveAIProfile string      `json:"active_ai_profile,omitempty"`
	UpdateSource    string      `json:"update_source,omitempty"`
	AutoUpdate      bool        `json:"auto_update"`
}

// BallAppearanceKeys accepts both separate settings and the original combined style.
func (settings Settings) BallAppearanceKeys() (material, eyes string) {
	material, eyes = settings.BallMaterial, settings.BallEyes
	if material == "" {
		material = settings.BallStyle
	}
	switch material {
	case "pearl", "ceramic-key", "folded-ear", "jelly-ghost", "layered-mochi", "white-satin", "ice-mist":
	default:
		material = "classic"
	}
	if eyes == "" {
		switch settings.BallStyle {
		case "b", "c", "d":
			eyes = settings.BallStyle
		default:
			eyes = DefaultBallStyle
		}
	}
	return material, eyes
}

func (settings Settings) ModelProfiles() []AIProfile {
	if len(settings.AIProfiles) != 0 {
		return settings.AIProfiles
	}
	if settings.AIEndpoint != "" || settings.AIModel != "" {
		return []AIProfile{{ID: LegacyAIProfileID, Name: "现有配置", Endpoint: settings.AIEndpoint, Model: settings.AIModel}}
	}
	return nil
}

func (settings Settings) ModelProfile() AIProfile {
	profiles := settings.ModelProfiles()
	for _, profile := range profiles {
		if profile.ID == settings.ActiveAIProfile {
			return profile
		}
	}
	if len(profiles) > 0 {
		return profiles[0]
	}
	return AIProfile{}
}

func DefaultSettings() Settings {
	return Settings{Theme: "system", ShowBall: true, BallStyle: DefaultBallStyle, BallOpacity: 100, BallAutoHide: true, BallAnimations: true,
		Hotkey: "Ctrl+Alt+T", CaptureHotkey: "Ctrl+Alt+Y", FocusMinutes: 25, SnoozeMinutes: 10, BackupKeep: 7, AutoUpdate: true}
}

func (task Task) IsToday(now time.Time) bool {
	today := now.Format(DateLayout)
	if task.Archived || task.State == Done || task.State == Paused {
		return false
	}
	if task.ProjectFollowUp {
		return task.ReminderAt > 0 && task.ReminderAt <= now.Unix()
	}
	scheduledDay, _, _ := strings.Cut(task.ScheduledAt, " ")
	return task.PlannedOn == today || scheduledDay == today || (task.Due != "" && task.Due <= today) || (task.State == Active && task.StartedOn == today)
}

func (task Task) nextDue(date time.Time) time.Time {
	switch task.Repeat {
	case Weekly:
		return date.AddDate(0, 0, 7)
	case EveryNDays:
		return date.AddDate(0, 0, max(1, task.RepeatInterval))
	case Monthly:
		first := time.Date(date.Year(), date.Month()+1, 1, 0, 0, 0, 0, time.UTC)
		last := first.AddDate(0, 1, -1)
		day := task.repeatMonthDay
		if day == 0 {
			day = date.Day()
		}
		return first.AddDate(0, 0, min(day, last.Day())-1)
	case Weekdays, SelectedWeekdays:
		mask := task.RepeatDays
		if task.Repeat == Weekdays {
			mask = 31
		}
		for days := 1; days < 7; days++ {
			candidate := date.AddDate(0, 0, days)
			weekday := (int(candidate.Weekday()) + 6) % 7
			if mask&(1<<weekday) != 0 {
				return candidate
			}
		}
		return date.AddDate(0, 0, 7)
	default:
		return date.AddDate(0, 0, 1)
	}
}

func (task *Task) validate(now time.Time) error {
	task.Title = strings.TrimSpace(task.Title)
	task.Source = strings.TrimSpace(task.Source)
	if task.Title == "" {
		return errors.New("请输入任务标题")
	}
	if len([]rune(task.Title)) > 300 {
		return errors.New("标题最多 300 个字符")
	}
	if task.Due == "" && task.Repeat != NoRepeat {
		task.Due = now.Format(DateLayout)
	}
	if task.Due != "" {
		if _, err := time.Parse(DateLayout, task.Due); err != nil {
			return errors.New("交付日期格式应为 YYYY-MM-DD")
		}
	}
	if task.Repeat < NoRepeat || task.Repeat > EveryNDays {
		return errors.New("无效的重复规则")
	}
	if task.Repeat != SelectedWeekdays {
		task.RepeatDays = 0
	} else if task.RepeatDays < 1 || task.RepeatDays > 127 {
		return errors.New("请选择至少一个重复星期")
	}
	if task.Repeat != EveryNDays {
		task.RepeatInterval = 0
	} else if task.RepeatInterval < 1 || task.RepeatInterval > 365 {
		return errors.New("重复间隔应在 1 到 365 天之间")
	}
	var total int64
	for _, attachment := range task.Attachments {
		if attachment.Size > MaxAttachmentBytes {
			return errors.New("单个附件最多 25 MB")
		}
		total += attachment.Size
	}
	if total > MaxTaskAttachmentBytes {
		return errors.New("每个任务的附件合计最多 100 MB")
	}
	return nil
}
