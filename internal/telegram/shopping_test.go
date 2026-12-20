package telegram

import (
	"slices"
	"strings"
	"testing"

	"github.com/DuglasAVI/home-scheduler/internal/store"
)

const pastedList = `"морковь \
картофель \
зелень? \
\
фарш говяжий \
курица бедро без кости ? \
\
горошек \
огурцы \
сливки безлактозные"`

func TestPlainShoppingList(t *testing.T) {
	for _, tc := range []struct {
		text string
		want []string
	}{
		{pastedList, []string{"морковь", "картофель", "зелень?", "фарш говяжий", "курица бедро без кости ?", "горошек", "огурцы", "сливки безлактозные"}},
		{"молоко 1,5 л,сыр и зелень, яблоки 0,75 кг", []string{"молоко 1,5 л", "сыр и зелень", "яблоки 0,75 кг"}},
		{"кофе 3 в 1, хлеб, вода 0.75 л", []string{"кофе 3 в 1", "хлеб", "вода 0.75 л"}},
		{"  ,\r\n пакеты, ,\r\n\r\nбатарейки АА,бумага для дома Дача, ", []string{"пакеты", "батарейки АА", "бумага для дома Дача"}},
		{"масло сливочное\nхлеб на Новый год", []string{"масло сливочное", "хлеб на Новый год"}},
		{"\"А\", \"Б\"", []string{"\"А\"", "\"Б\""}},
	} {
		if got := plainShoppingList(tc.text); !slices.Equal(got, tc.want) {
			t.Errorf("%q: got %q, want %q", tc.text, got, tc.want)
		}
	}
	for _, text := range []string{
		"хлеб молоко", "молоко 1,5 л", "хлеб,\n ,", "\n,\n",
		"Завтра в 17:00 забрать заказ, напомни за час", "НА СРЕДУ, театр", "21 декабря, театр",
		"Ужин, 19:30", "Через два дня, забрать заказ", "2026-12-19\nврач", "врач, 20.12",
		"Напомни, купить хлеб", "В календарь Работа\nпозвонить", "В заметку добавь, что взять с собой",
		"Создай карточку, полить цветы", "Каждую неделю, полить цветы", "Зарядка, по будням", "Йога, ежедневно",
		"В 5, полить цветы", "Забрать заказ в 19, пункт выдачи", "Спорт, в 9", "Йога, 01.05",
	} {
		if got := plainShoppingList(text); got != nil {
			t.Errorf("unexpected list for %q: %q", text, got)
		}
	}
}

func TestPlainShoppingDraft(t *testing.T) {
	homes := []store.Home{{ID: 1, Name: "Дача"}, {ID: 2, Name: "Город", Main: true}}
	titles := plainShoppingList("вода, уголь на дачу")
	d, msg := plainShoppingDraft(titles, homes)
	if msg != "" || d.HomeID != 2 || d.HomeName != "Город" || d.Planned || d.CategoryID != 0 || !slices.Equal(d.Titles, titles) {
		t.Fatal(d, msg)
	}
	if _, msg := plainShoppingDraft(titles, homes[:1]); msg != unknownHome {
		t.Fatal("missing main home", msg)
	}
	homes[1].Archived = true
	if _, msg := plainShoppingDraft(titles, homes); msg != unknownHome {
		t.Fatal("archived main home", msg)
	}
	for _, text := range []string{strings.Repeat("молоко,", 21), "хлеб," + strings.Repeat("я", 161), "сыр,хл\x00еб"} {
		if _, msg := plainShoppingDraft(plainShoppingList(text), homes); msg != missingProduct {
			t.Error(text, msg)
		}
	}
}

func TestPurchaseDraft(t *testing.T) {
	homes := []store.Home{{ID: 1, Name: "Квартира", Main: true}, {ID: 2, Name: "Дача"}, {ID: 3, Name: "Лето", Archived: true}}
	for _, tc := range []struct {
		text   string
		id     int64
		titles string
	}{
		{"Купить яйца 2 пачки колбасы и хлеб", 1, "яйца|2 пачки колбасы|хлеб"},
		{"купить яйца две пачки колбасы и хлеб на дачу", 2, "яйца|две пачки колбасы|хлеб"},
		{"Купить яйца огурцы 1,5 литра молока и хлеб", 1, "яйца|огурцы|1,5 литра молока|хлеб"},
		{"Купить яйца 2 пачки и хлеб", 1, "яйца 2 пачки|хлеб"},
		{"Купить яйца 2 пачки варёной колбасы и хлеб", 1, "яйца|2 пачки варёной колбасы|хлеб"},
		{"Купить молоко 2 литра и хлеб", 1, "молоко 2 литра|хлеб"},
		{"Купить яйца 2 пачки колбасы 3 кг яблок", 1, "яйца|2 пачки колбасы|3 кг яблок"},
		{"Купить яйца огурцы и хлеб", 1, "яйца|огурцы|хлеб"},
		{"купить яйца, огурцы и хлеб на дачу", 2, "яйца|огурцы|хлеб"},
		{"Купи, пожалуйста, сливочное масло и хлеб", 1, "сливочное масло|хлеб"},
		{"Нам нужно будет купить сыр молоко хлеб", 1, "сыр|молоко|хлеб"},
		{"Мне надо купить корм для собаки", 1, "корм для собаки"},
		{"Нужно купить яйца огурцы и хлеб", 1, "яйца|огурцы|хлеб"},
		{"Купить", 0, ""},
		{"КУПИТЬ ЯЙЦА ОГУРЦЫ И ХЛЕБ", 1, "ЯЙЦА|ОГУРЦЫ|ХЛЕБ"},
		{"Нужно купить " + strings.Repeat("хлеб ", 21), 0, ""},
		{"Пожалуйста, купите бумажные полотенца", 1, "бумажные полотенца"},
		{"Давай купим два килограмма огурцов и сыр", 1, "два килограмма огурцов|сыр"},
		{"Необходимо купить молоко", 1, "молоко"},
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
		if !buyCommand.MatchString(tc.text) {
			t.Errorf("sent to calendar: %q", tc.text)
		}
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
	for _, text := range []string{"напомни завтра надо купить хлеб", "Поставь напоминание на среду купить яйца", "купитьбилет", "В заметку добавь что нужно купить молоко"} {
		if buyCommand.MatchString(text) {
			t.Errorf("intercepted calendar input: %q", text)
		}
	}
}

func TestPlannedPurchaseInNamedHome(t *testing.T) {
	homes := []store.Home{{ID: 1, Name: "Дача", Main: true}, {ID: 2, Name: "Город"}}
	for _, text := range []string{"запланировать покупку чехла для дивана в город", "Запланируй покупку чехла для дивана в Город.", "Нужно запланировать покупку чехла для дивана в город"} {
		if !buyCommand.MatchString(text) {
			t.Errorf("sent to calendar: %s", text)
			continue
		}
		d, msg := purchaseDraft(text, homes)
		if msg != "" || !d.Planned || d.HomeID != 2 || len(d.Titles) != 1 || d.Titles[0] != "чехла для дивана" {
			t.Error(text, d, msg)
		}
	}
	if buyCommand.MatchString("Запланировать встречу в городе") {
		t.Fatal("intercepted event")
	}
}

func TestPurchaseDestinationBeforeProducts(t *testing.T) {
	homes := []store.Home{{ID: 1, Name: "Дом", Main: true}, {ID: 2, Name: "Город"}, {ID: 3, Name: "Прио"}}
	for _, tc := range []struct {
		text    string
		home    int64
		planned bool
		items   string
	}{
		{"купить в город воду и бананы", 2, false, "воду|бананы"},
		{"запланировать купить в Прио диван", 3, true, "диван"},
		{"Запланируй купить в ПРИО: диван и кресло.", 3, true, "диван|кресло"},
	} {
		d, _, fallback, msg := shoppingDraft(tc.text, homes, nil)
		if !buyCommand.MatchString(tc.text) || msg != "" || fallback || d.HomeID != tc.home || d.Planned != tc.planned || strings.Join(d.Titles, "|") != tc.items {
			t.Errorf("%s: %+v %s", tc.text, d, msg)
		}
	}
	for _, text := range []string{"купить в Прио диван", "запланировать купить в город воду"} {
		if _, _, _, msg := shoppingDraft(text, homes[:1], nil); msg != unknownHome {
			t.Errorf("unknown destination fell back to the main home: %s", text)
		}
	}
}

func TestSpokenCategories(t *testing.T) {
	homes := []store.Home{{ID: 1, Name: "Город", Main: true}, {ID: 2, Name: "Дача"}}
	cats := []store.ShoppingCategory{{ID: 7, Name: "Новый год"}, {ID: 8, Name: "Приезд гостей"}}
	for _, tc := range []struct {
		text              string
		home, cat         int64
		planned, fallback bool
	}{
		{"Купить мандарины и шампанское. Категория: Новый год.", 1, 7, false, false},
		{"Купить мандарины и шампанское в категорию Новый год", 1, 7, false, false},
		{"Купить мандарины и шампанское на дачу в категорию «Новый год»", 2, 7, false, false},
		{"Купить мандарины и шампанское в список приезд гостей на дачу", 2, 8, false, false},
		{"Купить мандарины и шампанское в категорию отпуск на дачу", 2, 0, false, true},
		{"Купить мандарины и шампанское в категорию запланированные", 1, 0, true, false},
		{"Запланировать покупку мандаринов в категорию отпуск", 1, 0, false, true},
		{"Запланировать покупку мандаринов в категорию ближайшие", 1, 0, false, false},
	} {
		d, _, fallback, msg := shoppingDraft(tc.text, homes, cats)
		want := "мандарины|шампанское"
		if strings.HasPrefix(tc.text, "Запланировать") {
			want = "мандаринов"
		}
		if msg != "" || d.HomeID != tc.home || d.CategoryID != tc.cat || d.Planned != tc.planned || fallback != tc.fallback || strings.Join(d.Titles, "|") != want {
			t.Error(tc, d, msg, fallback)
		}
	}
}

func TestOccasionPurchases(t *testing.T) {
	homes := []store.Home{{ID: 1, Name: "Город", Main: true}, {ID: 2, Name: "Дача"}}
	cats := []store.ShoppingCategory{{ID: 7, Name: "Новый год"}, {ID: 8, Name: "Приезд гостей"}, {ID: 9, Name: "Приезд"}}
	for _, tc := range []struct {
		text      string
		cat, home int64
	}{
		{"запланируй пукупку на новй год ананасы и шампанское", 7, 1},
		{"Запланируй покупку на Новый год: ананасы и шампанское.", 7, 1},
		{"Запланируй покупки на новый год, ананасы и шампанское в город", 7, 1},
		{"Купить ананасы и шампанское на Новый год", 7, 1},
		{"Купи на приезд гостей ананасы и шампанское на дачу", 8, 2},
	} {
		if !buyCommand.MatchString(tc.text) {
			t.Errorf("sent to calendar: %s", tc.text)
			continue
		}
		d, _, fallback, msg := shoppingDraft(tc.text, homes, cats)
		if msg != "" || fallback || d.Planned || d.CategoryID != tc.cat || d.HomeID != tc.home || strings.Join(d.Titles, "|") != "ананасы|шампанское" {
			t.Error(tc, d, msg, fallback)
		}
	}
	d, list, fallback, msg := shoppingDraft("запланируй покупку на новый год ананасы и шампанское", homes, nil)
	if msg != "" || !fallback || list != "Ближайшие" || d.Planned || strings.Join(d.Titles, "|") != "ананасы|шампанское" {
		t.Error(d, list, fallback, msg)
	}
	d, _, _, msg = shoppingDraft("запланируй покупку чехла на диван", homes, cats)
	if msg != "" || !d.Planned || strings.Join(d.Titles, "|") != "чехла на диван" {
		t.Error(d, msg)
	}
}
