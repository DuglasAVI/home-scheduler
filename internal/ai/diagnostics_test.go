package ai

import (
	"errors"
	"testing"
	"time"
)

func TestInvalidReplyClassification(t *testing.T) {
	for raw, want := range map[string]Problem{
		"not JSON": Malformed,
		`{"title":"Врач","entryDate":"2027-02-31"}`:                                  BadDate,
		`{"title":"Врач","entryDate":"2027-02-09","startTime":"26-05"}`:              BadTime,
		`{"kind":"change","query":"Врач","clock":"14:65"}`:                           BadTime,
		`{"kind":"change","clock":"11:10"}`:                                          BadEdit,
		`{"kind":"shopping","titles":[]}`:                                            BadBasket,
		`{"entryDate":"2027-02-09"}`:                                                 BadTitle,
		`{"title":"Врач","entryDate":"2027-02-09","repeat":"weekly","weekdays":[9]}`: BadSchedule,
	} {
		_, err := decodeIntent(raw, nil, false, "")
		if got := Diagnose(err); got != want || !got.Repairable() {
			t.Errorf("%s got %s want %s", raw, got, want)
		}
	}
	for _, err := range []error{nil, ErrDisabled, ErrUnclear, ErrCalendar, errors.New("sensitive"), Problem("secret")} {
		if Diagnose(err).Repairable() || Diagnose(err) == "secret" {
			t.Error(err)
		}
	}
}
func TestClockInModelFields(t *testing.T) {
	for _, clock := range []string{"13-30", "13.30", "13 30", "13:30"} {
		i, err := decodeIntent(`{"title":"Номер 15-70","entryDate":"2026-12-26","startTime":"`+clock+`","notes":"Цена 13.30"}`, nil, false, "")
		if err != nil || i.Entry.StartTime != "13:30" || i.Entry.Title != "Номер 15-70" || i.Entry.Notes != "Цена 13.30" {
			t.Error(i, err)
		}
		i, err = decodeIntent(`{"kind":"change","query":"Врач","clock":"`+clock+`"}`, nil, false, "")
		if err != nil || i.Change.Clock != "13:30" {
			t.Error(i, err)
		}
	}
}

func TestReminderBounds(t *testing.T) {
	for text, limit := range map[string]bool{
		"Завтра в 15:00 врач, напомни за 7 дней":       false,
		"Завтра в 15:00 врач, напомни за 8 дней":       true,
		"Завтра в 15:00 врач, напомни за 10081 минуту": true,
		"Через 8 дней врач":                            false,
	} {
		if ReminderTooEarly(text, time.Now()) != limit {
			t.Error(text)
		}
	}
	if Diagnose(ReminderLimit) != ReminderLimit || ReminderLimit.Repairable() {
		t.Fatal("not a model error")
	}
}
