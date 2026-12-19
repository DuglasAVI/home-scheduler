//go:build e2e

package e2e

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/auth"
	"github.com/DuglasAVI/home-scheduler/internal/calendar"
	"github.com/DuglasAVI/home-scheduler/internal/httpapi"
	"github.com/DuglasAVI/home-scheduler/internal/testdb"
	"github.com/DuglasAVI/home-scheduler/web"
	playwright "github.com/mxschmitt/playwright-go"
)

func TestOfflineCalendarAndShopping(t *testing.T) {
	db, _ := testdb.New(t)
	static, err := web.Dist()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(httpapi.New(auth.NewService(db), calendar.NewService(db), db, static, false))
	defer server.Close()
	pw, err := playwright.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer pw.Stop()
	browser, err := pw.Chromium.Launch()
	if err != nil {
		t.Fatal(err)
	}
	defer browser.Close()
	ctx, err := browser.NewContext(playwright.BrowserNewContextOptions{Viewport: &playwright.Size{Width: 375, Height: 812}})
	if err != nil {
		t.Fatal(err)
	}
	defer ctx.Close()
	page, err := ctx.NewPage()
	if err != nil {
		t.Fatal(err)
	}
	page.OnPageError(func(err error) { t.Error(err) })
	if _, err = page.Goto(server.URL); err != nil {
		t.Fatal(err)
	}
	code := "aaaa567890abcdef1234567890abcdef"
	if _, err = db.DB().Exec("INSERT INTO service_invites(token_hash) VALUES ($1)", auth.TokenHash(code)); err != nil {
		t.Fatal(err)
	}
	click(t, page, "Регистрация")
	fillLabel(t, page, "Код регистрации", code)
	fillLabel(t, page, "Имя", "OfflineBrowser")
	fillLabel(t, page, "Пароль", "password123")
	click(t, page, "Создать аккаунт")
	click(t, page, "Создать", true)
	visible(t, page.Locator(".wordmark"))
	wait := func(js string) {
		t.Helper()
		if _, err := page.WaitForFunction(js, nil, playwright.PageWaitForFunctionOptions{Timeout: playwright.Float(42000)}); err != nil {
			t.Fatal(js, err)
		}
	}
	wait(`()=>!!navigator.serviceWorker.controller && ['entries','homes','calendars'].every(k=>Object.keys(localStorage).some(x=>x.includes(':'+k+':')))`)
	offline := func(value bool) {
		t.Helper()
		if err := ctx.SetOffline(value); err != nil {
			t.Fatal(err)
		}
	}
	reload := func() {
		t.Helper()
		if _, err := page.Reload(); err != nil {
			t.Fatal(err)
		}
	}
	offline(true)
	visible(t, page.Locator(".sync-status:has-text('Офлайн')"))
	click(t, page, "Добавить", true)
	fillLabel(t, page, "Название", "Без сети")
	click(t, page, "Сохранить", true)
	visible(t, page.Locator(".sticker:has-text('Без сети')").First())
	click(t, page, "Покупки", true)
	fillLabel(t, page, "Название покупки", "Молоко офлайн")
	click(t, page, "Добавить покупку", true)
	visible(t, page.Locator(".shop-row:has-text('Молоко офлайн')"))
	click(t, page, "Изменить Молоко офлайн")
	fillLabel(t, page, "Название покупки", "Кефир офлайн")
	click(t, page, "Сохранить покупку")
	visible(t, page.Locator(".shop-row:has-text('Кефир офлайн')"))
	reload()
	visible(t, page.Locator(".sticker:has-text('Без сети')").First())
	visible(t, page.Locator(".sync-status:has-text('На устройстве · 2')"))
	click(t, page, "Покупки", true)
	visible(t, page.Locator(".shop-row:has-text('Кефир офлайн')"))
	check := func(expected int) {
		t.Helper()
		var entries, items int
		if err := db.DB().QueryRow("SELECT (SELECT count(*) FROM entries WHERE title='Без сети'),(SELECT count(*) FROM shopping_items WHERE title='Кефир офлайн')").Scan(&entries, &items); err != nil || entries != expected || items != expected {
			t.Fatalf("entries=%d items=%d want %d: %v", entries, items, expected, err)
		}
	}
	check(0)
	offline(false)
	wait(`()=>!document.querySelector('.sync-status')`)
	check(1)

	// Create a series without a server ID. A single deletion must survive
	// reload, sync into the trash, and leave the other six days visible.
	click(t, page, "Неделя", true)
	offline(true)
	visible(t, page.Locator(".sync-status:has-text('Офлайн')"))
	firstDay, err := page.Locator(".entries-cell").First().GetAttribute("data-day")
	if err != nil {
		t.Fatal(err)
	}
	click(t, page, "Добавить", true)
	fillLabel(t, page, "Название", "Серия без сети")
	fillLabel(t, page, "Начало", firstDay)
	if _, err := page.GetByLabel("Повторять").SelectOption(playwright.SelectOptionValues{Values: &[]string{"daily"}}); err != nil {
		t.Fatal(err)
	}
	click(t, page, "Сохранить", true)
	series := page.Locator(".sticker:has-text('Серия без сети')")
	remove := func(all bool) {
		t.Helper()
		if err := series.First().Click(); err != nil {
			t.Fatal(err)
		}
		if all {
			if _, err := page.GetByLabel("Изменить или удалить").SelectOption(playwright.SelectOptionValues{Values: &[]string{"all"}}); err != nil {
				t.Fatal(err)
			}
		}
		page.Once("dialog", func(d playwright.Dialog) { _ = d.Accept() })
		click(t, page, "Удалить", true)
		wait(`()=>!document.querySelector('dialog')`)
	}
	visible(t, series.Nth(6))
	remove(false)
	reload()
	visible(t, series.Nth(5))
	if n, err := series.Count(); err != nil || n != 6 {
		t.Fatal("series after offline reload", n, err)
	}
	offline(false)
	wait(`()=>!document.querySelector('.sync-status')`)
	var trashed int
	if err := db.DB().QueryRow("SELECT count(*) FROM entries WHERE title='Серия без сети' AND deleted_at IS NOT NULL AND entry_date=$1", firstDay).Scan(&trashed); err != nil || trashed != 1 {
		t.Fatal("missing detached occurrence", trashed, err)
	}
	offline(true)
	visible(t, page.Locator(".sync-status:has-text('Офлайн')"))
	// An edited occurrence looks like a standalone sticker, but deleting it
	// before sync must still target its original date, not the whole series.
	if err := series.First().Click(); err != nil {
		t.Fatal(err)
	}
	fillLabel(t, page, "Название", "Отдельный повтор")
	click(t, page, "Сохранить", true)
	click(t, page, "Изменить: Отдельный повтор")
	visible(t, page.GetByText("Повторение можно настроить после синхронизации этого стикера."))
	page.Once("dialog", func(d playwright.Dialog) { _ = d.Accept() })
	click(t, page, "Удалить", true)
	wait(`()=>!document.querySelector('dialog')`)
	visible(t, series.Nth(4))
	remove(true)
	offline(false)
	wait(`()=>!document.querySelector('.sync-status')`)
	reload()
	visible(t, page.Locator(".sticker:has-text('Без сети')").First())
	var remaining int
	if err := db.DB().QueryRow("SELECT count(*) FROM entries WHERE title='Серия без сети' AND deleted_at IS NULL").Scan(&remaining); err != nil || remaining != 0 {
		t.Fatal("whole-series delete did not replace pending single delete", remaining, err)
	}
	click(t, page, "Покупки", true)
	// Deliver the request to the real server, then drop only its response.
	const purchaseURL = "**/homes/*/items"
	if err := page.Route(purchaseURL, func(route playwright.Route) {
		response, err := route.Fetch()
		if err != nil || response.Status() != 204 {
			t.Errorf("purchase was not committed: %v", err)
		}
		if err := route.Abort(); err != nil {
			t.Error(err)
		}
	}); err != nil {
		t.Fatal(err)
	}
	fillLabel(t, page, "Название покупки", "Ответ потерян")
	click(t, page, "Добавить покупку", true)
	visible(t, page.Locator(".sync-status:has-text('Офлайн')"))
	if err := page.Unroute(purchaseURL); err != nil {
		t.Fatal(err)
	}
	reload()
	visible(t, page.Locator(".wordmark"))
	wait(`()=>!document.querySelector('.sync-status')`)
	var copies int
	if err := db.DB().QueryRow("SELECT count(*) FROM shopping_items WHERE title='Ответ потерян'").Scan(&copies); err != nil || copies != 1 {
		t.Fatal("duplicate or lost purchase", copies, err)
	}
	reload()
	visible(t, page.Locator(".sticker:has-text('Без сети')").First())
	// A failed session check while the browser still reports online must
	// recover on the timer, without another login or an online event.
	if err := page.Route("**/api/me", func(route playwright.Route) {
		if err := route.Abort(); err != nil {
			t.Error(err)
		}
	}); err != nil {
		t.Fatal(err)
	}
	reload()
	visible(t, page.Locator(".sync-status:has-text('Офлайн')"))
	click(t, page, "Изменить: Без сети")
	fillLabel(t, page, "Название", "Локальная версия")
	click(t, page, "Сохранить", true)
	visible(t, page.Locator(".sticker:has-text('Локальная версия')").First())
	if _, err = db.DB().Exec("UPDATE entries SET version=version+1,title='Версия семьи' WHERE title='Без сети'"); err != nil {
		t.Fatal(err)
	}
	if err := page.Unroute("**/api/me"); err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	wait(`()=>!!document.querySelector('.sync-status details')`)
	t.Log("automatic retry after", time.Since(start))
	visible(t, page.Locator(".sticker:has-text('Версия семьи')").First())
	visible(t, page.Locator("summary:has-text('Локальная версия')"))
	if err := page.Locator("summary").First().Click(); err != nil {
		t.Fatal(err)
	}
	click(t, page, "Убрать из очереди")
	click(t, page, "Выйти")
	visible(t, page.Locator("input[name=password]"))
	offline(true)
	reload()
	visible(t, page.GetByText("На этом устройстве ещё нет сохранённых данных", playwright.PageGetByTextOptions{Exact: playwright.Bool(false)}))
	if count, err := page.Locator(".sticker").Count(); err != nil || count != 0 {
		t.Fatal("data after logout", count, err)
	}
}
