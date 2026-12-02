// Package dates parses natural date input (today, tomorrow, fri, +3, 12.12., 2026-12-12, none)
// and formats due dates for display.
package dates

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Layout is the date format Notion uses for date-only values.
const Layout = "2006-01-02"

var weekdays = map[string]time.Weekday{
	"sun": time.Sunday, "mon": time.Monday, "tue": time.Tuesday, "wed": time.Wednesday,
	"thu": time.Thursday, "fri": time.Friday, "sat": time.Saturday,
	// German short forms, since the team writes German.
	"so": time.Sunday, "mo": time.Monday, "di": time.Tuesday, "mi": time.Wednesday,
	"do": time.Thursday, "fr": time.Friday, "sa": time.Saturday,
}

var (
	reRel     = regexp.MustCompile(`^\+(\d{1,3})([dw]?)$`)
	reDayMon  = regexp.MustCompile(`^(\d{1,2})\.(\d{1,2})\.?$`)
	reDayMonY = regexp.MustCompile(`^(\d{1,2})\.(\d{1,2})\.(\d{2}|\d{4})$`)
)

// Parse turns input into a Notion date ("2026-12-12"); "" means "no date" (none, -, empty).
// Weekday names mean the next such day after today (on a Friday, "fri" is a week later).
// "12.12." is the next 12 December that is not in the past.
func Parse(input string, now time.Time) (string, error) {
	s := strings.ToLower(strings.TrimSpace(input))
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	switch s {
	case "", "none", "-", "no", "clear", "keins", "kein":
		return "", nil
	case "today", "tod", "heute":
		return today.Format(Layout), nil
	case "tomorrow", "tom", "tmr", "morgen":
		return today.AddDate(0, 0, 1).Format(Layout), nil
	}
	if m := reRel.FindStringSubmatch(s); m != nil {
		n, _ := strconv.Atoi(m[1])
		if m[2] == "w" {
			n *= 7
		}
		return today.AddDate(0, 0, n).Format(Layout), nil
	}
	if len(s) >= 2 {
		for name, wd := range weekdays {
			full := strings.ToLower(wd.String())
			if s == name || (len(s) >= 3 && strings.HasPrefix(full, s)) {
				d := (int(wd) - int(today.Weekday()) + 7) % 7
				if d == 0 {
					d = 7
				}
				return today.AddDate(0, 0, d).Format(Layout), nil
			}
		}
	}
	if t, err := time.ParseInLocation(Layout, s, now.Location()); err == nil {
		return t.Format(Layout), nil
	}
	if m := reDayMonY.FindStringSubmatch(s); m != nil {
		y, _ := strconv.Atoi(m[3])
		if y < 100 {
			y += 2000
		}
		return dayMonth(m[1], m[2], y, now.Location())
	}
	if m := reDayMon.FindStringSubmatch(s); m != nil {
		d, err := dayMonth(m[1], m[2], today.Year(), now.Location())
		if err != nil {
			return "", err
		}
		if d < today.Format(Layout) {
			return dayMonth(m[1], m[2], today.Year()+1, now.Location())
		}
		return d, nil
	}
	return "", fmt.Errorf("can't read %q as a date (try today, tomorrow, fri, +3, 12.12., 2026-12-12 or none)", input)
}

func dayMonth(ds, ms string, y int, loc *time.Location) (string, error) {
	d, _ := strconv.Atoi(ds)
	m, _ := strconv.Atoi(ms)
	t := time.Date(y, time.Month(m), d, 0, 0, 0, 0, loc)
	if m < 1 || m > 12 || t.Day() != d {
		return "", fmt.Errorf("%d.%d. is not a date", d, m)
	}
	return t.Format(Layout), nil
}

// Format renders a Notion date value relative to now: "today", "tomorrow", "yesterday",
// "Fri 12 Dec" (within a year) or "12 Dec 2027". Timestamps also show the time.
func Format(value string, now time.Time) string {
	if value == "" {
		return ""
	}
	var t time.Time
	var err error
	withTime := false
	if len(value) > len(Layout) {
		t, err = time.Parse(time.RFC3339, value)
		withTime = err == nil
		t = t.In(now.Location())
	} else {
		t, err = time.ParseInLocation(Layout, value, now.Location())
	}
	if err != nil {
		return value
	}
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, now.Location())
	var out string
	switch int(day.Sub(today).Hours() / 24) {
	case 0:
		out = "today"
	case 1:
		out = "tomorrow"
	case -1:
		out = "yesterday"
	default:
		if diff := day.Sub(today); diff > -180*24*time.Hour && diff < 300*24*time.Hour {
			out = t.Format("Mon 2 Jan")
		} else {
			out = t.Format("2 Jan 2006")
		}
	}
	if withTime {
		out += " " + t.Format("15:04")
	}
	return out
}

// Stamp formats a timestamp: "today 14:05", "yesterday 09:12", "Mon 1 Dec", "2 Dec 2025".
func Stamp(t time.Time, now time.Time) string {
	t = t.In(now.Location())
	s := Format(t.Format(Layout), now)
	if s == "today" || s == "yesterday" {
		s += " " + t.Format("15:04")
	}
	return s
}
