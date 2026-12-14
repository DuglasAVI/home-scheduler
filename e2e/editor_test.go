//go:build e2e

package e2e

import (
	"encoding/json"
	"github.com/DuglasAVI/home-scheduler/internal/store"
	playwright "github.com/mxschmitt/playwright-go"
	"strings"
	"testing"
)

func testDraftForms(t *testing.T, page playwright.Page, base string) {
	t.Helper()
	const cartBody = `{"family":"Семья","zone":"Europe/Moscow","expires":"2027-01-02T10:00:00Z","cart":{"titles":["яйца хлеб","сыр"],"homeId":1,"categoryId":0},"homes":[{"id":1,"name":"Дом"},{"id":2,"name":"Дача"}],"categories":[{"id":3,"name":"Новый год"}]}`
	const noteBody = `{"family":"Семья","zone":"Europe/Moscow","expires":"2027-01-02T10:00:00Z","note":{"title":"Груминг","entryDate":"2027-01-04","endDate":"2027-01-04","calendarId":0,"notes":"Во вторник","remindMinutes":null},"calendars":[{"id":0,"name":"Семейный"},{"id":9,"name":"Работа"}]}`
	if err := page.Route("**/api/miniapp/editor", func(route playwright.Route) {
		var dto struct {
			Action, Handle, InitData string
			Edit                     store.Edit
		}
		body, err := route.Request().PostData()
		if err != nil || json.Unmarshal([]byte(body), &dto) != nil || dto.InitData != "mock" {
			t.Error("wrong editor payload", err)
		}
		result := `{"ok":true}`
		switch dto.Action {
		case "open":
			if dto.Handle == "cart" {
				result = cartBody
			} else {
				result = noteBody
			}
		case "save":
			if dto.Handle == "cart" {
				c := dto.Edit.Cart
				if c == nil || c.HomeID != 2 || c.CategoryID != 3 || strings.Join(c.Titles, "|") != "яйца|хлеб|молоко" {
					t.Error("bad cart", body)
				}
			} else {
				n := dto.Edit.Note
				if n == nil || n.Title != "Ветеринар" || n.Notes != "Записать" || n.EntryDate != "2027-01-06" || n.EndDate != n.EntryDate || n.CalendarID != 9 || n.StartTime != "17:00" || n.RemindMinutes == nil || *n.RemindMinutes != 30 || n.Repeat != "weekly" || len(n.Weekdays) != 1 || n.Weekdays[0] != 3 {
					t.Error("bad note", body)
				}
			}
		case "cancel":
			if dto.Edit.Note != nil || dto.Edit.Cart != nil {
				t.Error("cancel contained edits")
			}
		default:
			t.Error(dto.Action)
		}
		if err := route.Fulfill(playwright.RouteFulfillOptions{ContentType: playwright.String("application/json"), Body: result}); err != nil {
			t.Error(err)
		}
	}); err != nil {
		t.Fatal(err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	open := func(handle string) {
		_, err := page.Goto(base + "/miniapp/editor/?draft=" + handle + "#tgWebAppData=mock")
		must(err)
		visible(t, page.Locator("#save"))
	}
	selectValue := func(field, value string) {
		_, err := page.Locator("#" + field).SelectOption(playwright.SelectOptionValues{Values: &[]string{value}})
		must(err)
	}
	fits := func() {
		if overflow, err := page.Evaluate("document.documentElement.scrollWidth > window.innerWidth"); err != nil || overflow == true {
			t.Fatal("editor overflow", err)
		}
	}
	open("cart")
	selectValue("home", "2")
	selectValue("category", "3")
	input := page.Locator("#items input").First()
	_, err := input.Evaluate("(i)=>{i.focus();i.setSelectionRange(4,4)}", nil)
	must(err)
	must(page.Locator(".split").First().Click())
	must(page.Locator(".remove").Last().Click())
	click(t, page, "Добавить позицию")
	fillLabel(t, page, "Покупка 3", "молоко")
	fits()
	screenshot(t, page, "editor-cart.png")
	click(t, page, "Сохранить покупки")
	visible(t, page.GetByText("Покупки добавлены"))
	open("note")
	fillLabel(t, page, "Название", "Ветеринар")
	fillLabel(t, page, "Заметки", "Записать")
	selectValue("calendar", "9")
	fillLabel(t, page, "Начало", "2027-01-06")
	must(page.Locator("#allday").Uncheck())
	fillLabel(t, page, "Время", "17:00")
	must(page.Locator("#remind").Check())
	must(page.Locator("#minutes").Fill("30"))
	selectValue("repeat", "weekly")
	must(page.GetByLabel("Ср").Check())
	fits()
	screenshot(t, page, "editor-note.png")
	click(t, page, "Создать заметку")
	visible(t, page.GetByText("Заметка создана"))
	open("cart")
	page.Once("dialog", func(d playwright.Dialog) { _ = d.Accept() })
	click(t, page, "Отменить черновик", true)
	visible(t, page.GetByText("Черновик отменён"))
}
