package calendar

import "testing"

func TestRepeatDates(t *testing.T) {
	for _, tc := range []struct {
		rule, start, from, to string
		count                 int
	}{
		{"daily", "2026-01-01", "2026-01-05", "2026-01-11", 7},
		{"weekly", "2026-01-01", "2026-01-05", "2026-01-11", 2},
		{"weekdays", "2026-01-01", "2026-01-05", "2026-01-11", 5},
		{"monthly", "2026-01-31", "2026-01-01", "2026-03-31", 2},
		{"yearly", "2024-02-29", "2025-01-01", "2025-12-31", 0},
	} {
		e := Entry{EntryDate: tc.start, EndDate: tc.start, Schedule: Schedule{Repeat: tc.rule, Weekdays: []int{1, 7}}}
		if got := len(e.Occurrences(tc.from, tc.to)); got != tc.count {
			t.Errorf("%s count %d", tc.rule, got)
		}
	}
	e := Entry{EntryDate: "2026-01-01", EndDate: "2026-01-03", Schedule: Schedule{Repeat: "daily", Until: "2026-01-02"}, Excluded: []string{"2026-01-01"}}
	got := e.Occurrences("2026-01-03", "2026-01-05")
	if len(got) != 1 || got[0].EndDate != "2026-01-04" {
		t.Fatal(got)
	}
	for _, m := range []int{-1, 0, 10080, 10081} {
		if (Schedule{RemindMinutes: &m}).valid(e.EntryDate, e.EndDate) != (m >= 0 && m <= 10080) {
			t.Fatal(m)
		}
	}
}
