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

	offline(true)
	visible(t, page.Locator(".sync-status:has-text('Офлайн')"))
	click(t, page, "Вставить список", true)
	fillLabel(t, page, "Список покупок", "Огурцы, горошек\nМолоко 1,5 л")
	click(t, page, "Добавить в список · 3", true)
	click(t, page, "Изменить горошек", true)
	click(t, page, "Удалить позицию", true)
	visible(t, page.Locator(".removal-notices"))
	reload()
	visible(t, page.Locator(".removal-notices"))
	click(t, page, "Отменить", true)
	click(t, page, "Покупки", true)
	visible(t, page.Locator(".active-row:has-text('горошек')"))
	click(t, page, "Куплено Огурцы", true)
	visible(t, page.Locator(".purchased s:has-text('Огурцы')"))
	click(t, page, "Отменить", true)
	click(t, page, "Куплено Огурцы", true)
	click(t, page, "Куплено Кефир офлайн", true)
	visible(t, page.Locator(".purchased s:has-text('Кефир офлайн')"))
	// Legacy tabs enumerate this prefix and blindly edit any input as active.
	if exposed, err := page.Evaluate(`() => Object.keys(localStorage).some(k =>
		k.startsWith('scheduler:outbox:') && JSON.parse(localStorage[k]).kind === 'homes')`); err != nil || exposed != false {
		t.Fatal("shopping queue exposed to legacy client", exposed, err)
	}
	reload()
	click(t, page, "Покупки", true)
	visible(t, page.Locator(".purchased:has-text('Огурцы') small:has-text('OfflineBrowser')"))
	click(t, page, "Вернуть Кефир офлайн", true)
	visible(t, page.Locator(".shop-row:not(.purchased):has-text('Кефир офлайн')"))
	offline(false)
	wait(`()=>!document.querySelector('.sync-status')`)
	var total, completed int
	if err := db.DB().QueryRow("SELECT count(*),count(*) FILTER(WHERE title='Огурцы' AND bought_at IS NOT NULL AND bought_by=created_by) FROM shopping_items WHERE title IN ('Огурцы','горошек','Молоко 1,5 л')").Scan(&total, &completed); err != nil || total != 3 || completed != 1 {
		t.Fatal("offline list", total, completed, err)
	}
	click(t, page, "Вернуть Огурцы", true)
	visible(t, page.Locator(".shop-row:not(.purchased):has-text('Огурцы')"))

	// Delay the first POST while the pasted rows still have temporary IDs.
	if _, err := page.Evaluate(`() => {
		window.originalFetch = window.fetch
		window.homeReads = 0
		window.fetch = async (url, opts) => {
			if (String(url).endsWith('/items') && !window.resumePost)
				await new Promise(resolve => window.resumePost = resolve)
			if (String(url).includes('/homes?') && window.resumePost) window.homeReads++
			return window.originalFetch(url, opts)
		}
	}`); err != nil {
		t.Fatal(err)
	}
	click(t, page, "Вставить список", true)
	fillLabel(t, page, "Список покупок", "Груши, Яблоки, Сливы, Авокадо")
	click(t, page, "Добавить в список · 4", true)
	wait(`() => !!window.resumePost`)
	for _, name := range []string{"Груши", "Авокадо"} {
		if disabled, err := page.Locator("button[aria-label='Куплено " + name + "']").IsDisabled(); err != nil || !disabled {
			t.Fatal("temporary row editable during sync", name, err)
		}
	}
	if _, err := page.Evaluate("() => window.resumePost()"); err != nil {
		t.Fatal(err)
	}
	wait(`()=>!document.querySelector('.sync-status')`)
	if reads, err := page.Evaluate("() => { window.fetch = window.originalFetch; return [1,2].includes(window.homeReads) }"); err != nil || reads != true {
		t.Fatal("expected one refresh per batch plus possible background poll", reads, err)
	}
	click(t, page, "Куплено Груши", true)
	visible(t, page.Locator(".purchased s:has-text('Груши')"))

	// A burst limit rejects the third write and the following refresh.
	// Retrying must spend the next two writes on the remaining rows only.
	if _, err := page.Evaluate(`() => {
		window.writes = []
		window.throttled = true
		window.fetch = async (url, opts) => {
			if (String(url).endsWith('/items')) {
				window.writes.push(JSON.parse(opts.body).title)
				if (window.throttled && window.writes.length >= 3) return new Response('', {status:429})
			}
			if (String(url).includes('/homes?') && window.throttled && window.writes.length >= 3)
				return new Response('', {status:429})
			return window.originalFetch(url, opts)
		}
	}`); err != nil {
		t.Fatal(err)
	}
	click(t, page, "Вставить список", true)
	fillLabel(t, page, "Список покупок", "Чай, Сахар, Соль, Перец")
	click(t, page, "Добавить в список · 4", true)
	visible(t, page.GetByText("Не удалось обновить список. Повторить"))
	if err := page.Locator("summary:has-text('Ждёт повторной отправки')").Click(); err != nil {
		t.Fatal(err)
	}
	visible(t, page.Locator(".sync-details:has-text('HTTP 429'):has-text('автоматически')"))
	if _, err := page.Evaluate("() => window.throttled = false"); err != nil {
		t.Fatal(err)
	}
	click(t, page, "Синхронизировать", true)
	wait(`()=>!document.querySelector('.sync-status')`)
	if writes, err := page.Evaluate("() => {window.fetch = window.originalFetch; return window.writes.join(',')}"); err != nil || writes != "Чай,Сахар,Соль,Соль,Перец" {
		t.Fatal("confirmed rows resubmitted", writes, err)
	}
	visible(t, page.Locator("button[aria-label='Куплено Перец']"))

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
	visible(t, page.Locator(".sync-details:has-text('HTTP 409'):has-text('Изменение карточки')"))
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
