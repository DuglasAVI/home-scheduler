package scheduletext

import (
	"testing"
	"time"
)

func TestCalendarDate(t *testing.T) {
	for _, tc := range []struct{ text, date, clock string }{
		{"врач 15 марта", "2027-03-15", ""},
		{"15 МАРТА в 13 врач", "2027-03-15", "13:00"},
		{"врач 15.03 в 13.30", "2027-03-15", "13:30"},
		{"врач на 1/01", "2027-01-01", ""},
		{"врач 25 декабря", "2026-12-25", ""},
		{"24 декабря врач", "2027-12-24", ""},
		{"врач 29 февраля", "2028-02-29", ""},
		{"врач 15 марта 2026 года в 13", "2026-03-15", "13:00"},
		{"врач 15 марта 2025г.", "2025-03-15", ""},
		{"врач 15.03.2026", "2026-03-15", ""},
		{"врач 2025-03-15", "2025-03-15", ""},
		{"врач 15.03 2028 в 13", "2028-03-15", "13:00"},
		{"врач 15 марта 2028-го", "2028-03-15", ""},
		{"врач 15 марта 2030 г.", "2030-03-15", ""},
	} {
		p := Extract(tc.text, thursday)
		if !p.Complete() || p.CalendarDate() != tc.date || p.Title != "врач" || p.Time != tc.clock {
			t.Errorf("%s => %+v", tc.text, p)
		}
	}
	if p := Extract("врач 15 марта 1500 рублей в 13", thursday); p.Title != "врач 1500 рублей" || p.CalendarDate() != "2027-03-15" {
		t.Error(p)
	}
	for _, s := range []string{"врач 31 апреля", "врач 29 февраля 2027", "врач 31.02", "врач 0 января", "врач 15 марта 0000"} {
		if p := Extract(s, thursday); !p.InvalidDate || p.Complete() || p.CalendarDate() != "" {
			t.Error(s, p)
		}
	}
	for _, s := range []string{"врач в 2028 15 марта", "отпуск с 12 по 15 марта", "через неделю после 15 марта", "врач 15 марта прошлого года", "врач 15 марта и 20 мая", "врач 15 марта в этом году", "врач 15 марта или завтра", "кофе 10.05 кг"} {
		if p := Extract(s, thursday); p.Complete() || p.CalendarDate() != "" {
			t.Error(s, p)
		}
	}
	if p := Extract("врач завтра в 15.03", thursday); !p.Complete() || p.Time != "15:03" || p.Date != "2026-12-25" || p.CalendarDate() != "" {
		t.Error(p)
	}
}

func TestMonthDayFamilyZoneAndLeapCentury(t *testing.T) {
	instant := time.Date(2026, 12, 31, 21, 30, 0, 0, time.UTC)
	for _, tc := range []struct {
		now  time.Time
		want string
	}{
		{instant, "2027-01-01"},
		{instant.In(time.FixedZone("MSK", 3*3600)), "2028-01-01"},
	} {
		if p := Extract("1 января", tc.now); p.CalendarDate() != tc.want {
			t.Error(tc, p)
		}
	}
	if got := Extract("29 февраля", time.Date(2096, 2, 29, 0, 0, 0, 0, time.UTC)).CalendarDate(); got != "2104-02-29" {
		t.Error(got)
	}
}
