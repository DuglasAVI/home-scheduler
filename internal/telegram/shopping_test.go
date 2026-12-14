package telegram

import (
	"github.com/DuglasAVI/home-scheduler/internal/store"
	"strings"
	"testing"
)

func TestPurchaseDraft(t *testing.T) {
	homes := []store.Home{{ID: 1, Name: "Квартира", Main: true}, {ID: 2, Name: "Дача"}, {ID: 3, Name: "Лето", Archived: true}}
	for _, tc := range []struct {
		text   string
		id     int64
		titles string
	}{
		{"Надо купить молоко, хлеб и сыр.", 1, "молоко|хлеб|сыр"},
		{"надо купить 1,5 литра молока и хлеб", 1, "1,5 литра молока|хлеб"},
		{"надо купить на дачу доски", 2, "доски"},
		{"нужно купить молоко на дачу", 2, "молоко"},
		{"надо купить хлеб для дома Дача", 2, "хлеб"},
		{"надо купить кофе в квартиру", 1, "кофе"},
		{"запланируй покупку дивана для дачи", 2, "дивана"},
		{"надо купить хлеб для дома Лето", 0, ""},
		{"надо купить хлеб для дома Офис", 0, ""},
		{"надо купить", 0, ""},
	} {
		d, msg := purchaseDraft(tc.text, homes)
		if tc.id == 0 {
			if msg == "" {
				t.Error(tc)
			}
			continue
		}
		if msg != "" || d.HomeID != tc.id || strings.Join(d.Titles, "|") != tc.titles || d.Planned != strings.HasPrefix(tc.text, "запланируй") {
			t.Error(tc, d, msg)
		}
	}
	if buyCommand.MatchString("напомни завтра надо купить хлеб") {
		t.Fatal("intercepted reminder")
	}
}
