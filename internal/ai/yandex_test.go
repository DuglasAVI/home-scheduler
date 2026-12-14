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

func TestModelFences(t *testing.T) {
	const note = `{"title":"Покормить собаку","entryDate":"2026-12-15","startTime":"06:00","remindMinutes":60,"repeat":"none","weekdays":[],"unclear":false}`
	const fence = "```"
	for _, tag := range []string{"", "json", "JSON"} {
		raw := " " + fence + tag + "\r\n" + note + "\r\n" + fence + "\n"
		got, err := parse(raw, nil)
		if err != nil || got.StartTime != "06:00" || got.RemindMinutes == nil || *got.RemindMinutes != 60 {
			t.Fatalf("tag=%q: %#v %v", tag, got, err)
		}
	}
	for _, raw := range []string{fence + "\n" + note, fence + "js\n" + note + "\n" + fence, fence + "\n" + note + note + "\n" + fence, fence + "\n" + note + "\n" + fence + " trailing"} {
		if _, err := parse(raw, nil); err == nil {
			t.Error("accepted malformed response")
		}
	}
}
