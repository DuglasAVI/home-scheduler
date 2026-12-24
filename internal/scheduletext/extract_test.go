package scheduletext

import (
	"testing"
	"time"
)

var thursday = time.Date(2026, 12, 24, 14, 56, 9, 0, time.FixedZone("MSK", 3*3600))

func TestClock(t *testing.T) {
	for _, s := range []string{"9:05", "09.05", "09 05", "9-05"} {
		if got, ok := Clock(s); !ok || got != "09:05" {
			t.Errorf("%q => %q", s, got)
		}
	}
	for _, s := range []string{"24:00", "12:60", "12:7", "1..05", "0005", "12/05", "-1:00", "1,50", "1:00:00", "2026-12-24"} {
		if _, ok := Clock(s); ok {
			t.Errorf("accepted %q", s)
		}
	}
}
func TestSchedulePositions(t *testing.T) {
	for _, s := range []string{
		"забрать стуль из озона в городе в субботу в 13-30",
		"В субботу в 13.30 забрать стуль из озона в городе",
		"в 13 30 забрать стуль в субботу из озона в городе",
		"забрать стуль, в субботу в 13:30, из озона в городе",
		"забрать стуль из озона в городе 26.12.2026 13:30",
		"13:30 забрать стуль из озона в городе в субботу",
		"2026-12-26 забрать стуль из озона в городе в 13-30.",
	} {
		p := Extract(s, thursday)
		if !p.Complete() || p.Title != "забрать стуль из озона в городе" || p.Date != "2026-12-26" || p.Time != "13:30" {
			t.Errorf("%q => %+v", s, p)
		}
	}
}
func TestNotTime(t *testing.T) {
	for _, s := range []string{"Купить 13-30 штук завтра", "заказ 13.30 руб завтра", "в субботу в 13 30 кг", "завтра 13.30 рублей", "завтра 13-30 лет", "магазин 13 30 завтра", "в субботу в 13:91 стул", "завтра в 10:00 или 11:00 стул", "Завтра в 15:00 или в пятницу стул", "с 13:30 завтра стул", "завтра после 13:30 стул", "в субботу в 13:30 и в 15:00 забрать"} {
		if got := Extract(s, thursday); got.Complete() {
			t.Error(s, got)
		}
	}
}
func TestDateBoundaries(t *testing.T) {
	now := time.Date(2026, 12, 31, 23, 55, 0, 0, time.FixedZone("MSK", 10800))
	for text, want := range map[string]string{"четверг": "2026-12-31", "пятницу": "2027-01-01", "завтра": "2027-01-01", "послезавтра": "2027-01-02", "31.02.2027": ""} {
		if got := Day(text, now); got != want {
			t.Errorf("%s => %s", text, got)
		}
	}
}

func TestWholeHourAndAllDay(t *testing.T) {
	for phrase, want := range map[string]string{
		"тест завтра в 13": "13:00", "В 7 завтра тест": "07:00", "завтра в 00 тест": "00:00", "тест в 23 завтра": "23:00",
		"завтра в 13 30 тест": "13:30", "тест завтра": "", "тест 25.12.2026": "",
	} {
		got := Extract(phrase, thursday)
		if !got.Complete() || got.Time != want || got.Title != "тест" || got.Date != "2026-12-25" {
			t.Error(phrase, got)
		}
	}
	for _, s := range []string{"завтра", "тест завтра в 25", "тест завтра 13", "тест завтра в 13 5", "завтра в 9.5 тест", "в 9 или в 10 завтра тест", "в 9 вечера завтра тест", "заказ в 3 раза завтра", "в 1 кг завтра тест", "завтра в 13,30 тест", "Завтра в 13:60 тест", "завтра в 13 91 тест", "завтра в 13 в 14 тест"} {
		if got := Extract(s, thursday); got.Complete() {
			t.Error(s, got)
		}
	}
}
