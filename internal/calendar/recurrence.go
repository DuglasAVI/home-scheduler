package calendar

import (
	"encoding/json"
	"slices"
	"time"
)

const MaxReminderMinutes = 7 * 24 * 60

// Weekdays use ISO numbering (Monday = 1). Nil means reminders are disabled.
type Schedule struct {
	Repeat        string `json:"repeat"`
	Weekdays      []int  `json:"weekdays,omitempty"`
	Until         string `json:"until,omitempty"`
	RemindMinutes *int   `json:"remindMinutes"`
}

func (s Schedule) JSON() []byte { b, _ := json.Marshal(s); return b }
func (s Schedule) valid(start, end string) bool {
	if s.RemindMinutes != nil && (*s.RemindMinutes < 0 || *s.RemindMinutes > MaxReminderMinutes) {
		return false
	}
	if s.Until != "" {
		if _, err := time.Parse(time.DateOnly, s.Until); err != nil || s.Until < start {
			return false
		}
	}
	if s.Repeat != "" && s.Repeat != "none" {
		a, _ := time.Parse(time.DateOnly, start)
		b, _ := time.Parse(time.DateOnly, end)
		if b.Sub(a) > 366*24*time.Hour {
			return false
		}
	}
	switch s.Repeat {
	case "", "none", "daily", "weekdays", "monthly", "yearly":
		return true
	case "weekly":
		if len(s.Weekdays) == 0 || len(s.Weekdays) > 7 {
			return false
		}
		for _, d := range s.Weekdays {
			if d < 1 || d > 7 {
				return false
			}
		}
		return true
	}
	return false
}
func (e Entry) Repeats() bool { return e.Repeat != "" && e.Repeat != "none" }
func (e Entry) matches(start, d time.Time) bool {
	switch e.Repeat {
	case "daily":
		return true
	case "weekdays":
		return d.Weekday() != time.Saturday && d.Weekday() != time.Sunday
	case "weekly":
		return slices.Contains(e.Weekdays, 1+(int(d.Weekday())+6)%7)
	case "monthly":
		return d.Day() == start.Day()
	case "yearly":
		return d.Month() == start.Month() && d.Day() == start.Day()
	}
	return false
}

// Expand only the requested window, including occurrences that start before it.
func (e Entry) Occurrences(from, to string) []Entry {
	if !e.Repeats() {
		if e.EntryDate <= to && e.EndDate >= from {
			return []Entry{e}
		}
		return nil
	}
	start, _ := time.Parse(time.DateOnly, e.EntryDate)
	end, _ := time.Parse(time.DateOnly, e.EndDate)
	first, err := time.Parse(time.DateOnly, from)
	if err != nil {
		return nil
	}
	last, err := time.Parse(time.DateOnly, to)
	if err != nil || last.Sub(first) > 366*24*time.Hour {
		return nil
	}
	span := end.Sub(start)
	first = first.Add(-span)
	if first.Before(start) {
		first = start
	}
	var out []Entry
	for d := first; !d.After(last); d = d.AddDate(0, 0, 1) {
		day := d.Format(time.DateOnly)
		if e.Until != "" && day > e.Until {
			break
		}
		if !e.matches(start, d) || slices.Contains(e.Excluded, day) {
			continue
		}
		occurrence := e
		occurrence.SeriesStart = e.EntryDate
		occurrence.SeriesEnd = e.EndDate
		occurrence.EntryDate = day
		occurrence.EndDate = d.Add(span).Format(time.DateOnly)
		out = append(out, occurrence)
	}
	return out
}
