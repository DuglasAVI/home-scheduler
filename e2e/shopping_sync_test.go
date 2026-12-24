//go:build e2e

package e2e

import (
	"context"
	"fmt"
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

func TestShoppingTwoDevices(t *testing.T) {
	db, _ := testdb.New(t)
	ctx := context.Background()
	accounts := auth.NewService(db)
	cal := calendar.NewService(db)
	static, err := web.Dist()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(httpapi.New(accounts, cal, db, static, false))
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
	var family int64
	device := func(name string, width int) playwright.Page {
		t.Helper()
		code := fmt.Sprintf("%032x", width)
		if _, err := db.DB().Exec("INSERT INTO service_invites(token_hash) VALUES ($1)", auth.TokenHash(code)); err != nil {
			t.Fatal(err)
		}
		user, token, err := accounts.Register(ctx, name, "password123", code)
		if err != nil {
			t.Fatal(err)
		}
		if family == 0 {
			f, err := cal.CreateFamily(ctx, user.ID, "Покупки вместе", "Europe/Moscow")
			if err != nil {
				t.Fatal(err)
			}
			family = f.ID
		} else if _, err = db.DB().Exec("INSERT INTO family_members(family_id,user_id) VALUES ($1,$2)", family, user.ID); err != nil {
			t.Fatal(err)
		}
		profile, err := browser.NewContext(playwright.BrowserNewContextOptions{Viewport: &playwright.Size{Width: width, Height: 840}})
		if err != nil {
			t.Fatal(err)
		}
		if err = profile.AddCookies([]playwright.OptionalCookie{{Name: "hs_session", Value: token, URL: playwright.String(server.URL)}}); err != nil {
			t.Fatal(err)
		}
		p, err := profile.NewPage()
		if err != nil {
			t.Fatal(err)
		}
		p.OnPageError(func(err error) { t.Error(err) })
		if _, err = p.Goto(server.URL); err != nil {
			t.Fatal(err)
		}
		click(t, p, "Покупки", true)
		visible(t, p.Locator(".home-list"))
		return p
	}
	a := device("Лена", 1280)
	b := device("Саша", 375)
	fast := func(p playwright.Page, selector string) {
		t.Helper()
		if err := p.Locator(selector).WaitFor(playwright.LocatorWaitForOptions{Timeout: playwright.Float(3000)}); err != nil {
			t.Fatal("missed live update", err)
		}
	}
	// Swapping views retains the same stream. A hidden tab must catch up
	// immediately, even when it missed every notification during the edit.
	click(t, a, "Неделя", true)
	click(t, b, "Неделя", true)
	addCard := func(title string) {
		t.Helper()
		click(t, a, "Добавить", true)
		fillLabel(t, a, "Название", title)
		click(t, a, "Сохранить", true)
		visible(t, a.Locator(".sticker:has-text('"+title+"')").First())
	}
	addCard("Семейный ужин")
	fast(b, ".sticker:has-text('Семейный ужин')")
	hide := func(hidden bool) {
		t.Helper()
		if _, err := b.Evaluate(`hidden=>{
   Object.defineProperty(document,'hidden',{configurable:true,value:hidden})
   document.dispatchEvent(new Event('visibilitychange'))
  }`, hidden); err != nil {
			t.Fatal(err)
		}
	}
	hide(true)
	// Observe a full old poll cycle in a visible and a hidden tab. The
	// live stream must remain healthy across at least one 20s heartbeat.
	for _, p := range []playwright.Page{a, b} {
		if _, err := p.Evaluate(`() => {
			window.apiReads = []
			// Let the previous write's coalesced hints and initial reads settle.
			const start = performance.now() + 2000
			const original = window.fetch
			window.fetch = (url, opts) => {
				if (String(url).startsWith('/api/') && (!opts?.method || opts.method === 'GET')) {
					window.apiReads.push([Math.round(performance.now()-start), String(url).split('?')[0]])
				}
				return original(url, opts)
			}
		}`); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(34 * time.Second)
	for i, p := range []playwright.Page{a, b} {
		noReads, err := p.Evaluate(`() => window.apiReads.every(([ms])=>ms<0)`)
		reads, _ := p.Evaluate(`()=>JSON.stringify(window.apiReads)`)
		t.Log("GETs in milliseconds relative to idle window", i, reads)
		if err != nil || noReads != true {
			t.Fatal("unexpected idle GETs on device", i, err)
		}
	}
	t.Log("no fetch reads in 32s on either device")
	addCard("Прогулка")
	if count, err := b.Locator(".sticker:has-text('Прогулка')").Count(); err != nil || count != 0 {
		t.Fatal("hidden tab", count, err)
	}
	hide(false)
	fast(b, ".sticker:has-text('Прогулка')")
	click(t, a, "Покупки", true)
	click(t, b, "Покупки", true)
	// The fallback poll cannot satisfy this deadline.
	start := time.Now()
	fillLabel(t, a, "Название покупки", "Кефир")
	click(t, a, "Добавить покупку", true)
	fast(b, ".shop-row:has-text('Кефир')")
	t.Log("second device updated after", time.Since(start))
	click(t, b, "Изменить Кефир", true)
	fillLabel(t, b, "Название покупки", "Кефир 1%")
	click(t, a, "Изменить Кефир", true)
	fillLabel(t, a, "Название покупки", "Кефир 3%")
	click(t, a, "Сохранить покупку", true)
	fast(b, ".shop-row:has-text('Кефир 3%')")
	click(t, b, "Сохранить покупку", true)
	visible(t, b.Locator(".purchase-conflict:has-text('Кефир 3%'):has-text('Кефир 1%')"))
	if err := b.Locator(".purchase-conflict summary").Click(); err != nil {
		t.Fatal(err)
	}
	visible(t, b.Locator(".sync-details:has-text('HTTP 409'):has-text('версия')"))
	screenshot(t, b, "shopping-conflict.png")
	click(t, b, "Применить мою правку", true)
	fast(a, ".shop-row:has-text('Кефир 1%')")
	visible(t, b.Locator(".shop-row:has-text('Кефир 1%')"))
	if err = b.Context().SetOffline(true); err != nil {
		t.Fatal(err)
	}
	visible(t, b.Locator(".sync-status:has-text('Офлайн')"))
	click(t, b, "Куплено Кефир 1%", true)
	visible(t, b.Locator(".purchased:has-text('Саша')"))
	click(t, a, "Куплено Кефир 1%", true)
	visible(t, a.Locator(".purchased:has-text('Лена')"))
	if err = b.Context().SetOffline(false); err != nil {
		t.Fatal(err)
	}
	visible(t, b.Locator(".purchase-conflict:has-text('Уже куплено'):has-text('Лена')"))
	screenshot(t, b, "shopping-already-bought.png")
	click(t, b, "Понятно", true)
	visible(t, b.Locator(".purchased:has-text('Лена')"))
	click(t, a, "Вернуть Кефир 1%", true)
	fast(b, ".shop-row:not(.purchased):has-text('Кефир 1%')")

	// Swipe only reveals the action. Undo offline leaves the server row intact.
	if err = b.Context().SetOffline(true); err != nil {
		t.Fatal(err)
	}
	visible(t, b.Locator(".sync-status:has-text('Офлайн')"))
	if _, err = b.Locator(".active-row").Evaluate(`el=>{
  for (const [type,x] of [['touchstart',215],['touchend',90]]) {
    const touch=new Touch({identifier:1,target:el,clientX:x,clientY:100})
    el.dispatchEvent(new TouchEvent(type,{bubbles:true,touches:type==='touchstart'?[touch]:[],changedTouches:[touch]}))
  }
 }`, nil); err != nil {
		t.Fatal(err)
	}
	visible(t, b.Locator(".row-delete"))
	screenshot(t, b, "shopping-delete-mobile.png")
	click(t, b, "Удалить Кефир 1%", true)
	visible(t, b.Locator(".shop-empty"))
	click(t, b, "Отменить", true)
	visible(t, b.Locator(".active-row:has-text('Кефир 1%')"))
	if err = b.Context().SetOffline(false); err != nil {
		t.Fatal(err)
	}
	click(t, a, "Изменить Кефир 1%", true)
	click(t, a, "Удалить позицию", true)
	visible(t, a.Locator(".removal-notices"))
	click(t, a, "Отменить", true)
	visible(t, a.Locator(".active-row:has-text('Кефир 1%')"))
	fillLabel(t, a, "Название покупки", "Чай")
	click(t, a, "Добавить покупку", true)
	click(t, a, "Куплено Чай", true)
	fast(b, ".purchased:has-text('Чай')")
	click(t, b, "Очистить историю", true)
	screenshot(t, b, "shopping-clear-mobile.png")
	click(t, b, "Отмена", true)
	visible(t, b.Locator(".purchased:has-text('Чай')"))
	click(t, b, "Очистить историю", true)
	click(t, b, "Удалить историю списка", true)
	if err = a.Locator(".shop-history").WaitFor(playwright.LocatorWaitForOptions{State: playwright.WaitForSelectorStateHidden, Timeout: playwright.Float(3000)}); err != nil {
		t.Fatal(err)
	}
	if err = a.Locator(".active-row").Hover(); err != nil {
		t.Fatal(err)
	}
	click(t, a, "Удалить Кефир 1%", true)
	visible(t, a.Locator(".removal-notices"))
	visible(t, b.Locator(".active-row:has-text('Кефир 1%')"))
	visible(t, b.Locator(".shop-empty"))
	var n int
	if err = db.DB().QueryRow("SELECT count(*) FROM shopping_items WHERE title IN ('Кефир 1%','Чай')").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
}
