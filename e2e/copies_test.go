//go:build e2e

package e2e

import (
	"testing"
	"time"

	playwright "github.com/mxschmitt/playwright-go"
)

func testStickerCopies(t *testing.T, page playwright.Page) {
	t.Helper()
	source := page.Locator(".entries-cell:has(.sticker)").First()
	original, err := source.GetAttribute("data-day")
	if err != nil {
		t.Fatal(err)
	}
	target := page.Locator(".entries-cell:not(:has(.sticker))").First()
	day, err := target.GetAttribute("data-day")
	if err != nil {
		t.Fatal(err)
	}
	if err := page.Keyboard().Down("Control"); err != nil {
		t.Fatal(err)
	}
	if err := source.Locator(".sticker").DragTo(target); err != nil {
		t.Fatal(err)
	}
	if err := page.Keyboard().Up("Control"); err != nil {
		t.Fatal(err)
	}
	visible(t, page.Locator(".entries-cell[data-day='"+day+"'] .sticker:has-text('Два литра')"))
	visible(t, page.Locator(".entries-cell[data-day='"+original+"'] .sticker:has-text('Купить молоко')"))
	if _, err := page.Reload(); err != nil {
		t.Fatal(err)
	}
	visible(t, page.Locator(".sticker:has-text('Купить молоко')").Nth(1))
	if err := page.SetViewportSize(375, 812); err != nil {
		t.Fatal(err)
	}
	click(t, page, "Гости", false)
	click(t, page, "Создать копию", true)
	visible(t, page.GetByText("Копия стикера"))
	fillLabel(t, page, "Название", "Гости снова")
	click(t, page, "Выбрать дату начала", true)
	if ok, err := page.Evaluate(`()=>{const panel=document.querySelector('.date-panel');return [...panel.querySelectorAll('.date-weekdays span')].map(e=>e.textContent).join(' ')==='Пн Вт Ср Чт Пт Сб Вс' && panel.scrollWidth<=panel.clientWidth && document.querySelector('dialog').scrollWidth<=document.querySelector('dialog').clientWidth}`); err != nil || ok != true {
		t.Fatal("mobile calendar layout", ok, err)
	}
	start, err := page.GetByLabel("Начало").InputValue()
	if err != nil {
		t.Fatal(err)
	}
	monday, err := time.Parse(time.DateOnly, start)
	if err != nil {
		t.Fatal(err)
	}
	next := monday.AddDate(0, 0, 1)
	if err := page.Locator(".date-panel button[data-date='" + next.Format(time.DateOnly) + "']").Click(); err != nil {
		t.Fatal(err)
	}
	if end, err := page.GetByLabel("До (включительно)").InputValue(); err != nil || end != monday.AddDate(0, 0, 4).Format(time.DateOnly) {
		t.Fatal("duration", end, err)
	}
	fillLabel(t, page, "Время", "24:00")
	click(t, page, "Сохранить", true)
	visible(t, page.GetByText("Введите время от 00:00 до 23:59"))
	fillLabel(t, page, "Время", "2359")
	if value, err := page.GetByLabel("Время").InputValue(); err != nil || value != "23:59" {
		t.Fatal("time", value, err)
	}
	click(t, page, "Сохранить", true)
	visible(t, page.Locator(".range-sticker:has-text('Гости снова'):has-text('23:59')"))
	visible(t, page.Locator(".range-sticker strong:text-is('Гости')"))
	if err := page.SetViewportSize(1440, 1000); err != nil {
		t.Fatal(err)
	}
}
