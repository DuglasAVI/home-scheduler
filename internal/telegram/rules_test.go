package telegram

import (
	"strings"
	"testing"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/ai"
	"github.com/DuglasAVI/home-scheduler/internal/store"
)

func TestRuleRouting(t *testing.T) {
	for _, tc := range []struct{ text, kind string }{
		{"Пожалуйста, нам нужно купить молоко и сыр", "purchase"},
		{"КУПИ: хлеб", "purchase"},
		{"курица бедро без кости ?\nгорошек, молоко 1,5 л", "list"},
		{"Завтра в 17:00 встреча с врачом", "calendar"},
		{"сегодня 9:05 забрать заказ", "calendar"},
		{"Измени запись #15, новое время 15:00", "change"},
		{"Купи молоко, перенеси занятие", ""},
		{"Купи молоко и перенеси тренировку", ""},
		{"Завтра в 17:00 встреча и купи молоко", ""},
		{"сыр, молоко и перенеси тренировку", ""},
		{"молоко, сыр и хлеб", "list"},
		{"Купить молоко завтра", ""},
		{"Купить молоко, напомни через час", ""},
		{"Завтра в 17:00 встреча, в пятницу занятие", ""},
		{"огурцы, измени запись #12", ""},
		{"Завтра в 17:00 купить лекарства", ""},
		{"что-нибудь к ужину", ""},
	} {
		r := request{text: tc.text, now: time.Date(2026, 12, 31, 12, 0, 0, 0, time.UTC)}
		got, route := classify(r, rules)
		if got.Kind != tc.kind {
			t.Errorf("%s via %s: got %q want %q", r.text, route, got.Kind, tc.kind)
		}
		if got.Kind == "calendar" && strings.HasPrefix(r.text, "Завтра") && got.Entry.EntryDate != "2027-01-01" {
			t.Error(got.Entry)
		}
	}
	a, b := rule{"a", purchaseRule}, rule{"b", purchaseRule}
	for _, order := range [][]rule{{a, b}, {b, a}} {
		if got, route := classify(request{text: "Купить сыр"}, order); got.Kind != "" || route != "conflict" {
			t.Fatal("priority by registration order", got, route)
		}
	}
}
func TestBasketBoundaries(t *testing.T) {
	homes := []store.Home{{ID: 1, Name: "Город", Main: true}, {ID: 2, Name: "Дача", Archived: true}}
	for _, b := range []ai.Basket{{}, {Titles: []string{"хлеб"}, Home: "Дача"}, {Titles: []string{"хлеб"}, Home: "Офис"}, {Titles: []string{"хлеб"}, Category: "Чужая"}, {Titles: []string{"хлеб"}, Category: "Ближайшие", Planned: true}, {Titles: []string{"хлеб\nсыр"}}} {
		if _, _, msg := modelBasket(b, homes, nil); msg == "" {
			t.Error("accepted", b)
		}
	}
	for _, m := range []*Message{{Text: "a\x00b"}, {Text: strings.Repeat("а", 1001)}, {Voice: &Voice{FileID: "id", Duration: 31}}} {
		if invalidMessage(m) == "" {
			t.Error("invalid input")
		}
	}
}

func TestExplicitEntryNumber(t *testing.T) {
	if !explicitNumber("Измени #123, новое время 11:00", "#123") || explicitNumber("Измени #123", "#12") {
		t.Fatal("partial number")
	}
}

func TestAmbiguousCategory(t *testing.T) {
	homes := []store.Home{{ID: 1, Name: "Город", Main: true}}
	cats := []store.ShoppingCategory{{ID: 2, Name: "Елка"}, {ID: 3, Name: "Ёлка"}}
	if _, _, fallback, _ := shoppingDraft("Купить игрушки в категорию Ёлка", homes, cats); !fallback {
		t.Fatal("selected a category by order")
	}
	if _, _, msg := modelBasket(ai.Basket{Titles: []string{"игрушки"}, Category: "Ёлка"}, homes, cats); msg == "" {
		t.Fatal("accepted ambiguous model result")
	}
}
