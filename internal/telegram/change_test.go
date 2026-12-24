package telegram

import (
	"testing"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/calendar"
)

func TestTextChange(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		text string
		want changeRequest
	}{
		{"Измени запись к логопеду на завтра, новое время 15:00.", changeRequest{query: "к логопеду", to: "2026-12-17", clock: "15:00"}},
		{"Перенеси логопеда с 17.12.2026 на 2026-12-19 в 8:05", changeRequest{query: "логопеда", from: "2026-12-17", to: "2026-12-19", clock: "08:05"}},
		{"Поменяй время записи к логопеду завтра на 15:00", changeRequest{query: "к логопеду", from: "2026-12-17", clock: "15:00"}},
		{"Измени заметку #12, новое описание: встреча завтра в 17:00", changeRequest{query: "#12", notes: "встреча завтра в 17:00"}},
		{"изменить событие Театр на пятницу, новое название: Балет", changeRequest{query: "Театр", to: "2026-12-18", title: "Балет"}},
	}
	for _, tc := range cases {
		if got, ok := parseChange(tc.text, now); !ok || got != tc.want {
			t.Errorf("%s: %+v", tc.text, got)
		}
	}
	for _, text := range []string{"Перенеси событие врач на 13.12", "измени запись", "измени заметку на завтра, новое время 24:10", "измени запись логопед на 31.02.2027", "создай запись к врачу на завтра", "измени запись #15, новое время 11:78"} {
		if got, ok := parseChange(text, now); ok {
			t.Errorf("accepted %q: %+v", text, got)
		}
	}
}

func TestChangeCandidates(t *testing.T) {
	names := map[int64]string{0: "Семейный", 12: "Работа"}
	const today = "2026-12-16"
	const tomorrow = "2026-12-17"
	records := []calendar.Entry{
		{ID: 1, Title: "Логопед", EntryDate: today, EndDate: "2026-12-18", Kind: "task", Version: 4, Notes: "Важно", CalendarID: 12},
		{ID: 2, Title: "К логопеду", EntryDate: tomorrow, EndDate: tomorrow, CalendarID: 87},
		{ID: 3, Title: "Логопедия", EntryDate: tomorrow, EndDate: tomorrow},
		{ID: 4, Title: "Логопед", EntryDate: "2026-12-13", EndDate: "2026-12-13"},
	}
	c := changeRequest{query: "к логопеду", to: tomorrow, clock: "15:00"}
	if got := c.candidates(records, names, today); len(got) != 1 || got[0].ID != 1 {
		t.Fatal(got)
	}
	in, err := c.apply(records[0])
	if err != nil || in.EntryDate != tomorrow || in.EndDate != "2026-12-19" || in.Title != "Логопед" || in.Kind != "task" || in.Notes != "Важно" || in.CalendarID != 12 || in.Version != 4 {
		t.Fatal(in, err)
	}
	records = append(records, calendar.Entry{ID: 5, Title: "Приём у логопеда", EntryDate: tomorrow, EndDate: tomorrow})
	if got := c.candidates(records, names, today); len(got) != 1 || got[0].ID != 5 {
		t.Fatal(got)
	}
	records = append(records, calendar.Entry{ID: 6, Title: "Логопед", EntryDate: tomorrow, EndDate: tomorrow})
	if got := c.candidates(records, names, today); len(got) != 2 {
		t.Fatal("must disambiguate", got)
	}
	c.query = "#6"
	if got := c.candidates(records, names, today); len(got) != 1 || got[0].ID != 6 {
		t.Fatal(got)
	}
	c.from = today
	if got := c.candidates(records, names, today); len(got) != 0 {
		t.Fatal("ignored explicit source", got)
	}
}
