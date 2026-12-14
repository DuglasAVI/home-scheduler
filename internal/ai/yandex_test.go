package ai

import (
	"github.com/DuglasAVI/home-scheduler/internal/calendar"
	"testing"
)

func TestParse(t *testing.T) {
	c := []calendar.MemberCalendar{{ID: 9, Name: "Работа", State: "active"}, {ID: 8, Name: "Архив", State: "archived"}}
	in, err := parse(`{"title":"Встреча","entryDate":"2027-01-05","calendar":"работа","repeat":"weekly","weekdays":[2],"remindMinutes":0}`, c, true, "")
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
		if _, err := parse(raw, c, true, ""); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestModelFences(t *testing.T) {
	const note = `{"title":"Покормить собаку","entryDate":"2026-12-15","startTime":"06:00","remindMinutes":60,"repeat":"none","weekdays":[],"unclear":false}`
	const fence = "```"
	for _, tag := range []string{"", "json", "JSON"} {
		raw := " " + fence + tag + "\r\n" + note + "\r\n" + fence + "\n"
		got, err := parse(raw, nil, false, "")
		if err != nil || got.StartTime != "06:00" || got.RemindMinutes == nil || *got.RemindMinutes != 60 {
			t.Fatalf("tag=%q: %#v %v", tag, got, err)
		}
	}
	for _, raw := range []string{fence + "\n" + note, fence + "js\n" + note + "\n" + fence, fence + "\n" + note + note + "\n" + fence, fence + "\n" + note + "\n" + fence + " trailing"} {
		if _, err := parse(raw, nil, false, ""); err == nil {
			t.Error("accepted malformed response")
		}
	}
}

func TestFamilyDefault(t *testing.T) {
	calendars := []calendar.MemberCalendar{{ID: 7, Name: "Работа", State: "active"}}
	// Model may infer an existing calendar from the topic without being asked.
	const reply = `{"title":"Встреча","entryDate":"2026-12-15","calendar":"Работа"}`
	for _, tc := range []struct {
		text string
		want int64
	}{
		{"Завтра покормить Герду", 0},
		{"В семейный календарь встречу по работе", 0},
		{"Завтра работа в 10", 0},
		{"Напомни про встречу на работе завтра", 0},
		{"Завтра созвон в рабочий календарь", 7},
		{"В календарь «Работа» встреча завтра", 7},
	} {
		allow, named := calendarRequest(tc.text, calendars)
		in, err := parse(reply, calendars, allow, named)
		if err != nil || in.CalendarID != tc.want {
			t.Errorf("%s: %d %v", tc.text, in.CalendarID, err)
		}
	}
}

func TestExplicitCalendarWins(t *testing.T) {
	calendars := []calendar.MemberCalendar{{ID: 7, Name: "Работа", State: "active"}}
	allow, named := calendarRequest("В календарь «Работа» добавь встречу завтра", calendars)
	in, err := parse(`{"title":"Встреча","entryDate":"2026-12-15","calendar":""}`, calendars, allow, named)
	if err != nil || in.CalendarID != 7 {
		t.Fatal(in, err)
	}
}

func TestFullModelReply(t *testing.T) {
	raw := " ```\n" + `{"title":"записать собаку на груминг","notes":"","entryDate":"2026-12-16","endDate":"","startTime":"","calendar":"","remindMinutes":null,"repeat":"none","weekdays":[],"until":"","unclear":false}` + "\n```"
	in, err := parse(raw, nil, false, "")
	if err != nil {
		t.Fatal(err)
	}
	if in.EntryDate != "2026-12-16" || in.Title != "записать собаку на груминг" {
		t.Fatal(in)
	}
}
