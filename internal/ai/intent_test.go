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
