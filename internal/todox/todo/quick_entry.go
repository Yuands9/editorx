package todo

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
)

type QuickEntry struct {
	Title, Due string
	Reminder   time.Time
}

var quickDay = regexp.MustCompile(`^(\d{4}-\d{2}-\d{2}|(?:本周|下周|周)[一二三四五六日天]|今天|明天|后天|今晚|明晚)`)
var quickClock = regexp.MustCompile(`^(?:(凌晨|早上|上午|中午|下午|傍晚|晚上)\s*)?(\d{1,2})(?:[:：](\d{2})|点(?:(半)|(\d{1,2})分)?)`)

// ParseQuickEntry recognizes schedules before or after a title.
func ParseQuickEntry(input string, now time.Time) (QuickEntry, bool) {
	input = strings.TrimSpace(input)
	if entry, ok := parseQuickSchedule(input, now); ok && entry.Title != "" {
		return entry, true
	}
	for index, character := range input {
		if !unicode.IsSpace(character) {
			continue
		}
		if entry, ok := parseQuickSchedule(strings.TrimSpace(input[index:]), now); ok && entry.Title == "" {
			entry.Title = strings.TrimSpace(input[:index])
			return entry, true
		}
	}
	return QuickEntry{}, false
}

func parseQuickSchedule(input string, now time.Time) (QuickEntry, bool) {
	date := quickDay.FindString(input)
	if date == "" {
		return QuickEntry{}, false
	}
	day, ok := quickEntryDay(date, now)
	if !ok {
		return QuickEntry{}, false
	}
	rest := input[len(date):]
	remaining := strings.TrimLeftFunc(rest, unicode.IsSpace)
	separated := len(rest) != len(remaining)
	clock := quickClock.FindStringSubmatch(remaining)
	if clock != nil {
		rest = remaining[len(clock[0]):]
		remaining = strings.TrimLeftFunc(rest, unicode.IsSpace)
		separated = separated || len(rest) != len(remaining)
	}
	var directive string
	for _, word := range []string{"提醒我", "提醒", "交付"} {
		if strings.HasPrefix(remaining, word) {
			directive = word
			remaining = strings.TrimSpace(strings.TrimPrefix(remaining, word))
			break
		}
	}
	if remaining != "" && !separated && directive == "" {
		return QuickEntry{}, false
	}
	if directive == "交付" && remaining != "" {
		remaining = "交付" + remaining
	}
	entry := QuickEntry{Title: remaining, Due: day.Format(DateLayout)}
	evening := date == "今晚" || date == "明晚"
	if clock == nil && directive != "提醒" && directive != "提醒我" && !evening {
		return entry, true
	}
	hour, minute := 9, 0
	if evening {
		hour = 20
	}
	if clock != nil {
		hour, _ = strconv.Atoi(clock[2])
		minute, _ = strconv.Atoi(clock[3] + clock[5])
		if clock[4] == "半" {
			minute = 30
		}
		if hour > 23 || minute > 59 {
			return QuickEntry{}, false
		}
		switch clock[1] {
		case "中午", "下午", "傍晚", "晚上":
			if hour < 12 {
				hour += 12
			}
		case "凌晨":
			if hour == 12 {
				hour = 0
			}
		case "":
			if evening && hour < 12 {
				hour += 12
			}
		}
	}
	at := time.Date(day.Year(), day.Month(), day.Day(), hour, minute, 0, 0, now.Location())
	if !at.Before(now.Truncate(time.Minute)) {
		entry.Reminder = at
	}
	return entry, true
}

func quickEntryDay(value string, now time.Time) (time.Time, bool) {
	switch value {
	case "今天", "今晚":
		return now, true
	case "明天", "明晚":
		return now.AddDate(0, 0, 1), true
	case "后天":
		return now.AddDate(0, 0, 2), true
	}
	if strings.Contains(value, "周") {
		week, name, _ := strings.Cut(value, "周")
		days := "一二三四五六日"
		if name == "天" {
			name = "日"
		}
		weekday := strings.Index(days, name) / len("一")
		today := (int(now.Weekday()) + 6) % 7
		offset := weekday - today
		if week == "下" || week == "" && offset < 0 {
			offset += 7
		}
		return now.AddDate(0, 0, offset), true
	}
	day, err := time.ParseInLocation(DateLayout, value, now.Location())
	return day, err == nil
}
