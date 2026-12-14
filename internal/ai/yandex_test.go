package ai

import (
	"github.com/DuglasAVI/home-scheduler/internal/calendar"
	"testing"
)

func TestParse(t *testing.T) {
	c := []calendar.MemberCalendar{{ID: 9, Name: "Работа", State: "active"}, {ID: 8, Name: "Архив", State: "archived"}}
	in, err := parse(`{"title":"Встреча","entryDate":"2027-01-05","calendar":"работа","repeat":"weekly","weekdays":[2],"remindMinutes":0}`, c)
	if err != nil || in.CalendarID != 9 || in.RemindMinutes == nil || *in.RemindMinutes != 0 {
		t.Fatal(in, err)
	}
	for _, raw := range []string{
		`{"unclear":true}`, `{}`, `{"title":"t","entryDate":"2027-02-31"}`,
		`{"title":"t","entryDate":"2027-01-01","calendarId":1}`,
		`{"title":"t","entryDate":"2027-01-01","calendar":"Архив"}`,
		`{"title":"t","entryDate":"2027-01-01","weekdays":[8],"repeat":"weekly"}`,
		`{"title":"t","entryDate":"2027-01-01","remindMinutes":-1}`,
		`{"title":"t","entryDate":"2027-01-01"}{}`,
	} {
		if _, err := parse(raw, c); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}
