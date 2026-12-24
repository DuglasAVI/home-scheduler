package ai

import (
	"errors"
	"github.com/DuglasAVI/home-scheduler/internal/calendar"
	"strings"
	"testing"
	"time"
)

func TestIntentFormat(t *testing.T) {
	for _, tc := range []struct {
		raw, kind string
		err       error
	}{
		{`{"kind":"shopping","titles":["сок"],"unclear":false}`, "shopping", nil},
		{`{"kind":"change","query":"врач","clock":"14:00"}`, "change", nil},
		{`{"kind":"shopping","titles":["сок"],"homeId":45}`, "", ErrFormat},
		{`{"kind":"change","query":"врач","id":9}`, "", ErrFormat},
		{`{"kind":"delete"}`, "", ErrFormat},
		{`{"kind":"change","query":"x","notes":"a\u0000b"}`, "", ErrFormat},
		{`{"kind":"shopping","unclear":true}`, "", ErrUnclear},
		{`{"kind":"shopping"}{}`, "", ErrFormat},
	} {
		got, err := decodeIntent(tc.raw, nil, false, "")
		if !errors.Is(err, tc.err) || got.Kind != tc.kind {
			t.Errorf("%s: %+v %v", tc.raw, got, err)
		}
	}
}

func TestCalendarMentionOnlyInNotes(t *testing.T) {
	calendars := []calendar.MemberCalendar{{ID: 1, Name: "Работа", State: "active"}, {ID: 2, Name: "Личный", State: "active"}}
	d, data, allow, named := intentRequest("Завтра в 18:00 врач, в заметку добавь в календарь Работа", time.Now(), calendars)
	if allow || named != "" || strings.Contains(string(data), "Личный") || !strings.Contains(d.notes, "Работа") {
		t.Fatal(string(data), allow, named, d)
	}
	i, err := decodeIntent(`{"title":"Врач","entryDate":"2027-01-02","calendar":"Работа"}`, calendars, allow, named)
	if err != nil || i.Entry.CalendarID != 0 {
		t.Fatal(i, err)
	}
}

func TestModelCalendarDate(t *testing.T) {
	now := time.Date(2026, 12, 24, 17, 0, 0, 0, time.UTC)
	for _, tc := range []struct{ text, date string }{
		{"Напомни 15 марта в 12 позвонить", "2027-03-15"},
		{"Создай карточку врач 15 марта 2025 года", "2025-03-15"},
		{"Врач 20 декабря 2028 в заметку добавь 15 марта", "2028-12-20"},
		{"Завтра врач в заметку добавь 15 марта", ""},
		{"Врач 15 марта прошлого года", ""},
		{"Напомни 15.03 2028 в 13 позвонить", "2028-03-15"},
		{"Напомни в 2028 15 марта", ""},
		{"Напомни 15 марта 1500 рублей за интернет", "2027-03-15"},
		{"Напомни 15 марта 1501 рубль за интернет", "2027-03-15"},
		{"Напомни 15 марта 1502 рубля за интернет", "2027-03-15"},
		{"Отпуск с 12 по 15 марта", ""},
		{"Позвонить на следующий день после 15 марта", ""},
		{"Врач с 15 марта по 18 марта", ""},
	} {
		d, data, _, _ := intentRequest(tc.text, now, nil)
		if d.eventDate != tc.date || (tc.date != "" && !strings.Contains(string(data), `"eventDate":"`+tc.date+`"`)) {
			t.Error(tc, d, string(data))
		}
	}
	d, _, _, _ := intentRequest("врач 15 марта", now, nil)
	in := calendar.EntryInput{EntryDate: "2026-03-15", EndDate: "2026-03-15"}
	if err := d.checkEventDate(&in); err != nil || in.EntryDate != "2027-03-15" || in.EndDate != in.EntryDate {
		t.Error(in, err)
	}
	for _, entry := range []calendar.EntryInput{
		{EntryDate: "2026-03-15", EndDate: "2026-03-17"},
		{EntryDate: "2026-03-17", EndDate: "2026-03-17"},
		{EntryDate: "2026-03-15", EndDate: "2026-03-15", Schedule: calendar.Schedule{Repeat: "yearly"}},
	} {
		if !errors.Is(d.checkEventDate(&entry), BadDate) {
			t.Error(entry)
		}
	}
}
