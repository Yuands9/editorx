package todo

import (
	"testing"
	"time"
)

func TestParseQuickEntry(t *testing.T) {
	now := time.Date(2026, 11, 29, 10, 0, 0, 0, time.FixedZone("CST", 8*60*60))
	for _, example := range []struct {
		input, title, due, reminder string
	}{
		{"下周一 17:00 提醒发周报", "发周报", "2026-11-30", "2026-11-30 17:00"},
		{"买牛奶 明晚8点半 提醒", "买牛奶", "2026-11-30", "2026-11-30 20:30"},
		{"2026-12-02 上午9：15 提醒我 提交资料", "提交资料", "2026-12-02", "2026-12-02 09:15"},
		{"明天 发周报", "发周报", "2026-11-30", ""},
		{"周五交付稿件", "交付稿件", "2026-12-04", ""},
		{"今天 早上9点 提醒提交资料", "提交资料", "2026-11-29", ""},
		{"明天会更好", "", "", ""},
		{"明天 26:00 提醒发周报", "", "", ""},
		{"2026-02-30 交稿", "", "", ""},
		{"明天", "", "", ""},
	} {
		t.Run(example.input, func(t *testing.T) {
			entry, ok := ParseQuickEntry(example.input, now)
			reminder := ""
			if !entry.Reminder.IsZero() {
				reminder = entry.Reminder.Format(TimestampLayout)
			}
			if ok != (example.title != "") || entry.Title != example.title || entry.Due != example.due || reminder != example.reminder {
				t.Fatalf("got %+v (accepted %v)", entry, ok)
			}
		})
	}
}
