//go:build e2e

package e2e

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/auth"
	"github.com/DuglasAVI/home-scheduler/internal/calendar"
	"github.com/DuglasAVI/home-scheduler/internal/httpapi"
	"github.com/DuglasAVI/home-scheduler/internal/testdb"
	"github.com/DuglasAVI/home-scheduler/web"
	playwright "github.com/mxschmitt/playwright-go"
	"net/http/httptest"
)

var screenshotDir string

func TestMain(m *testing.M) {
	if err := playwright.Install(&playwright.RunOptions{Browsers: []string{"chromium"}, OnlyInstallShell: true}); err != nil {
		panic(fmt.Sprintf("install Playwright: %v", err))
	}
	screenshotDir = os.Getenv("E2E_SCREENSHOT_DIR")
	os.Exit(m.Run())
}

func TestFamilyCalendarJourney(t *testing.T) {
	database, _ := testdb.New(t)
	static, err := web.Dist()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(httpapi.New(auth.NewService(database), calendar.NewService(database), database, static, false))
	defer server.Close()
	pw, err := playwright.Run()
	if err != nil {
		t.Fatal(err)
	}
	defer pw.Stop()
	browser, err := pw.Chromium.Launch(playwright.BrowserTypeLaunchOptions{Headless: playwright.Bool(true)})
	if err != nil {
		t.Fatal(err)
	}
	defer browser.Close()
	context, err := browser.NewContext(playwright.BrowserNewContextOptions{Viewport: &playwright.Size{Width: 1440, Height: 1000}})
	if err != nil {
		t.Fatal(err)
	}
	defer context.Close()
	page, err := context.NewPage()
	if err != nil {
		t.Fatal(err)
	}
	var consoleErrors []string
	page.OnConsole(func(message playwright.ConsoleMessage) {
		if message.Type() == "error" {
			consoleErrors = append(consoleErrors, message.Text())
		}
	})
	page.OnPageError(func(err error) { consoleErrors = append(consoleErrors, err.Error()) })
	if _, err = page.Goto(server.URL); err != nil {
		t.Fatal(err)
	}
	click(t, page, "Регистрация")
	code := "1234567890abcdef1234567890abcdef"
	if _, err := database.DB().Exec("INSERT INTO service_invites(token_hash) VALUES ($1)", auth.TokenHash(code)); err != nil {
		t.Fatal(err)
	}
	fillLabel(t, page, "Код регистрации", code)
	fillLabel(t, page, "Имя", "Семья Тест")
	fillLabel(t, page, "Пароль", "password123")
	click(t, page, "Создать аккаунт")
	click(t, page, "Создать код регистрации")
	visible(t, page.Locator(".service-invite output"))
	click(t, page, "Создать", true)
	visible(t, page.Locator(".wordmark"))
	click(t, page, "Добавить", true)
	fillLabel(t, page, "Название", "Купить молоко")
	fillLabel(t, page, "Время", "18:00")
	fillLabel(t, page, "Заметка", "Два литра и хлеб")
	click(t, page, "Сохранить")
	visible(t, page.Locator(".sticker").First())
	visible(t, page.Locator(".sticker-author:has-text('Семья Тест')"))
	visible(t, page.Locator(".sticker-meta:has-text('18:00')"))
	screenshot(t, page, "desktop-week.png")

	page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Изменить: Купить молоко"}).Click()
	visible(t, page.Locator(".entry-byline strong:has-text('Семья Тест')"))
	if value, err := page.GetByLabel("Время").InputValue(); err != nil || value != "18:00" {
		t.Fatalf("invalid time %q: %v", value, err)
	}
	fillLabel(t, page, "Название", "Купить молоко и хлеб")
	if err := page.GetByLabel("Напомнить в Telegram").Check(); err != nil {
		t.Fatal(err)
	}
	if _, err := page.GetByLabel("Когда напомнить").SelectOption(playwright.SelectOptionValues{Values: &[]string{"30"}}); err != nil {
		t.Fatal(err)
	}
	click(t, page, "Сохранить")
	visible(t, page.GetByText("Купить молоко и хлеб", playwright.PageGetByTextOptions{Exact: playwright.Bool(true)}).First())
	page.GetByRole("button", playwright.PageGetByRoleOptions{Name: "Изменить: Купить молоко и хлеб"}).Click()
	if v, err := page.GetByLabel("Когда напомнить").InputValue(); err != nil || v != "30" {
		t.Fatalf("reminder %s: %v", v, err)
	}
	click(t, page, "Показать историю изменений")
	visible(t, page.GetByText("создал(а)", playwright.PageGetByTextOptions{Exact: playwright.Bool(false)}).First())
	click(t, page, "Закрыть")

	click(t, page, "Личный календарь", true)
	for _, width := range []int{320, 375, 1440} {
		if err := page.SetViewportSize(width, 812); err != nil {
			t.Fatal(err)
		}
		fits, err := page.Evaluate(`() => {
            const field = document.querySelector('dialog input[name="name"]');
            const form = field.form;
            return field.offsetWidth >= form.clientWidth - 2 && form.scrollWidth <= form.clientWidth;
        }`)
		if err != nil || fits != true {
			t.Fatalf("calendar name input should fill the form at %dpx: %v", width, err)
		}
	}
	fillLabel(t, page, "Название календаря", "Работа")
	click(t, page, "Фисташковый", true)
	click(t, page, "Создать календарь", true)
	filter := page.GetByLabel("Семья Тест · Работа")
	visible(t, filter)
	click(t, page, "Добавить", true)
	fillLabel(t, page, "Название", "Гости")
	today, err := page.GetByLabel("Начало").InputValue()
	if err != nil {
		t.Fatal(err)
	}
	day, err := time.Parse("2006-01-02", today)
	if err != nil {
		t.Fatal(err)
	}
	monday := day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
	fillLabel(t, page, "Начало", monday.Format("2006-01-02"))
	fillLabel(t, page, "До (включительно)", monday.AddDate(0, 0, 3).Format("2006-01-02"))
	if _, err := page.Locator("select[name=calendarId]").SelectOption(playwright.SelectOptionValues{Labels: &[]string{"Семья Тест · Работа"}}); err != nil {
		t.Fatal(err)
	}
	click(t, page, "Сохранить", true)
	stripe := page.Locator(".range-sticker:has-text('Гости')")
	visible(t, stripe)
	checkColor(t, page, ".sticker", "rgb(255, 252, 196)")
	checkColor(t, page, ".range-sticker", "rgb(216, 237, 194)")
	click(t, page, "Изменить календарь Работа", true)
	fillLabel(t, page, "Название календаря", "Проекты")
	click(t, page, "Сиреневый", true)
	click(t, page, "Сохранить изменения", true)
	filter = page.GetByLabel("Семья Тест · Проекты")
	visible(t, filter)
	checkColor(t, page, ".range-sticker", "rgb(217, 209, 239)")
	checkColor(t, page, ".sticker", "rgb(255, 252, 196)")
	if count, err := stripe.Count(); err != nil || count != 1 {
		t.Fatalf("expected one range: %v %v", count, err)
	}
	if width, err := page.Evaluate("document.querySelector('.range-sticker').offsetWidth / document.querySelector('.range-grid').offsetWidth"); err != nil || width.(float64) < 0.54 || width.(float64) > 0.58 {
		t.Fatalf("range width %v %v", width, err)
	}
	if err := filter.Uncheck(); err != nil {
		t.Fatal(err)
	}
	if err := stripe.WaitFor(playwright.LocatorWaitForOptions{State: playwright.WaitForSelectorStateHidden}); err != nil {
		t.Fatal(err)
	}
	if _, err := page.Reload(); err != nil {
		t.Fatal(err)
	}
	visible(t, filter)
	if checked, err := filter.IsChecked(); err != nil || checked {
		t.Fatal("calendar filter was not saved")
	}
	if err := filter.Check(); err != nil {
		t.Fatal(err)
	}
	visible(t, stripe)
	click(t, page, "Месяц", true)
	visible(t, stripe)
	visible(t, page.Locator(".month-grid .sticker-author:has-text('Семья Тест')"))
	for _, width := range []int{320, 375, 768, 1440} {
		if err := page.SetViewportSize(width, 812); err != nil {
			t.Fatal(err)
		}
		overflow, err := page.Evaluate("document.documentElement.scrollWidth > window.innerWidth")
		if err != nil || overflow == true {
			t.Fatalf("month overflow at %d: %v", width, err)
		}
		if width == 375 || width == 1440 {
			screenshot(t, page, fmt.Sprintf("month-%d.png", width))
		}
	}
	click(t, page, "День", true)
	visible(t, page.Locator(".day-board .sticker:has-text('Купить молоко и хлеб') .sticker-author:has-text('Семья Тест')"))
	click(t, page, "Неделя", true)
	if err := page.SetViewportSize(375, 812); err != nil {
		t.Fatal(err)
	}
	visible(t, page.Locator(".week-grid"))
	overflow, err := page.Evaluate("document.documentElement.scrollWidth > window.innerWidth")
	if err != nil || overflow == true {
		t.Fatalf("horizontal mobile overflow: %#v, %v", overflow, err)
	}
	screenshot(t, page, "mobile-week.png")
	if err := page.SetViewportSize(1440, 1000); err != nil {
		t.Fatal(err)
	}

	click(t, page, "Настройки")
	fillLabel(t, page, "Название дома", "Дача")
	click(t, page, "Добавить дом", true)
	visible(t, page.Locator(".house-row:has-text('Дача')"))
	click(t, page, "Сделать основным Дача", true)
	visible(t, page.Locator(".house-row:has-text('Дача'):has-text('Основной')"))
	click(t, page, "Розовый", true)
	click(t, page, "Сохранить оформление", true)
	checkColor(t, page, ".sticker", "rgb(255, 206, 219)")
	checkColor(t, page, ".range-sticker", "rgb(217, 209, 239)")
	click(t, page, "Подключить диктовку", true)
	visible(t, page.Locator(".secret-code output:has-text('/link ')"))
	click(t, page, "Отозвать код", true)
	visible(t, page.GetByText("Подключить диктовку", playwright.PageGetByTextOptions{Exact: playwright.Bool(true)}))
	click(t, page, "Создать код подключения")
	visible(t, page.Locator(".secret-code output").Last())
	click(t, page, "Закрыть")
	click(t, page, "Покупки", true)
	houses := page.Locator(".home-list")
	first, second := houses.Nth(0), houses.Nth(1)
	visible(t, first.Locator("h2:has-text('Дача')"))
	visible(t, second.Locator("h2:has-text('Дом')"))
	if n, err := page.Locator(".shopping-board select").Count(); err != nil || n != 0 {
		t.Fatal("unexpected home selector", n, err)
	}
	if ok, err := page.Evaluate(`()=>{const [a,b]=document.querySelectorAll('.home-list');return b.getBoundingClientRect().top>=a.getBoundingClientRect().bottom && [...document.querySelectorAll('.shop-add button')].every(el=>el.disabled && getComputedStyle(el).cursor==='default')}`); err != nil || ok != true {
		t.Fatal("home layout or disabled cursor", err)
	}
	for _, width := range []int{1440, 375, 320} {
		if err := page.SetViewportSize(width, 812); err != nil {
			t.Fatal(err)
		}
		if overflow, err := page.Evaluate("document.documentElement.scrollWidth > window.innerWidth"); err != nil || overflow == true {
			t.Fatal("shopping overflow", width, err)
		}
	}
	input := first.Locator(".shop-add input")
	if err := input.Fill("Хлеб"); err != nil {
		t.Fatal(err)
	}
	if err := second.Locator(".shop-add input").Fill("Кофе"); err != nil {
		t.Fatal(err)
	}
	if err := second.Locator(".shop-add button").Click(); err != nil {
		t.Fatal(err)
	}
	visible(t, second.Locator(".shop-row:has-text('Кофе')"))
	if val, err := input.InputValue(); err != nil || val != "Хлеб" {
		t.Fatal("lost draft", val, err)
	}
	if err := first.Locator(".shop-add button").Click(); err != nil {
		t.Fatal(err)
	}
	visible(t, first.Locator(".shop-row:has-text('Хлеб')"))
	click(t, page, "В запланированные · Хлеб", true)
	visible(t, first.Locator(".shop-empty"))
	visible(t, second.Locator(".shop-row:has-text('Кофе')"))
	click(t, page, "Запланированные 1", true)
	visible(t, first.Locator(".shop-row:has-text('Хлеб')"))
	visible(t, second.Locator(".shop-empty"))
	screenshot(t, page, "shopping.png")
	click(t, page, "Куплено Хлеб", true)
	visible(t, first.Locator(".shop-empty"))
	visible(t, first.Locator(".purchased s:has-text('Хлеб')"))
	visible(t, first.Locator(".purchased small:has-text('Семья Тест') time"))
	click(t, page, "Отменить", true)
	visible(t, first.Locator(".shop-row:not(.purchased):has-text('Хлеб')"))
	click(t, page, "Куплено Хлеб", true)
	visible(t, first.Locator(".purchased"))
	click(t, page, "Ближайшие 1", true)
	visible(t, second.Locator(".shop-row:has-text('Кофе')"))
	click(t, page, "Куплено Кофе", true)
	visible(t, second.Locator(".shop-empty"))
	click(t, page, "Категория", true)
	fillLabel(t, page, "Название категории", "Новый год")
	click(t, page, "Создать категорию", true)
	visible(t, page.Locator(".shop-tabs [aria-pressed=true]:has-text('Новый год')"))
	if err := input.Fill("Мандарины"); err != nil {
		t.Fatal(err)
	}
	if err := first.Locator(".shop-add button").Click(); err != nil {
		t.Fatal(err)
	}
	visible(t, first.Locator(".shop-row:has-text('Мандарины')"))
	visible(t, second.Locator(".shop-empty"))
	click(t, page, "Изменить категорию", true)
	fillLabel(t, page, "Название категории", "Приезд гостей")
	click(t, page, "Сохранить категорию", true)
	visible(t, page.Locator(".shop-tabs [aria-pressed=true]:has-text('Приезд гостей')"))
	if overflow, err := page.Evaluate("document.documentElement.scrollWidth > window.innerWidth"); err != nil || overflow == true {
		t.Fatal("category overflow", err)
	}
	screenshot(t, page, "shopping-custom.png")
	click(t, page, "Перенести · Мандарины", true)
	click(t, page, "Ближайшие", true)
	visible(t, first.Locator(".shop-empty"))
	click(t, page, "Ближайшие 1", true)
	visible(t, first.Locator(".shop-row:has-text('Мандарины')"))
	click(t, page, "Куплено Мандарины", true)
	visible(t, first.Locator(".shop-empty"))
	screenshot(t, page, "shopping-undo.png")
	if _, err := page.Evaluate(`() => {
		const data = new DataTransfer();
		data.setData('text/plain','Морковь, картофель\nзелень?\n\nмолоко 1,5 л');
		document.querySelector('.shop-add input').dispatchEvent(new ClipboardEvent('paste', {clipboardData:data, bubbles:true, cancelable:true}));
	}`); err != nil {
		t.Fatal(err)
	}
	visible(t, page.Locator(".paste-form li:has-text('молоко 1,5 л')"))
	screenshot(t, page, "shopping-paste.png")
	click(t, page, "Добавить в список · 4", true)
	visible(t, first.Locator(".shop-row:has-text('зелень?')"))
	visible(t, first.Locator(".shop-row:has-text('молоко 1,5 л')"))
	if _, err := page.WaitForFunction(`()=>!document.querySelector('.sync-status')`, nil); err != nil {
		t.Fatal(err)
	}
	for _, width := range []int{320, 375, 1440} {
		if err := page.SetViewportSize(width, 900); err != nil {
			t.Fatal(err)
		}
		if overflow, err := page.Evaluate("document.documentElement.scrollWidth > window.innerWidth"); err != nil || overflow == true {
			t.Fatal("purchase overflow", width, err)
		}
		screenshot(t, page, fmt.Sprintf("purchased-%d.png", width))
	}
	click(t, page, "Вернуть Мандарины", true)
	visible(t, first.Locator(".shop-row:not(.purchased):has-text('Мандарины')"))
	click(t, page, "Неделя", true)
	if err := page.SetViewportSize(1440, 1000); err != nil {
		t.Fatal(err)
	}
	click(t, page, "Выйти")
	fillLabel(t, page, "Имя", "Семья Тест")
	fillLabel(t, page, "Пароль", "password123")
	click(t, page, "Войти", true)
	visible(t, page.GetByText("Купить молоко и хлеб", playwright.PageGetByTextOptions{Exact: playwright.Bool(true)}).First())
	checkColor(t, page, ".sticker", "rgb(255, 206, 219)")
	checkColor(t, page, ".range-sticker", "rgb(217, 209, 239)")
	target := page.Locator(".entries-cell:not(:has(.sticker))").First()
	dropDate, err := target.GetAttribute("data-day")
	if err != nil {
		t.Fatal(err)
	}
	if err := page.Locator(".sticker").First().DragTo(target); err != nil {
		t.Fatal(err)
	}
	visible(t, page.Locator(".entries-cell[data-day='"+dropDate+"'] .sticker"))
	click(t, page, "Поиск", true)
	fillLabel(t, page, "Найти запись", "Два литра")
	click(t, page, "Открыть", true)
	page.Once("dialog", func(d playwright.Dialog) { _ = d.Accept() })
	click(t, page, "Удалить", true)
	visible(t, page.GetByText("Запись в корзине"))
	click(t, page, "Корзина", true)
	click(t, page, "Восстановить", true)
	visible(t, page.GetByText("Корзина пуста"))
	click(t, page, "Закрыть")
	visible(t, page.Locator(".sticker"))
	testStickerCopies(t, page)
	// Isolate the simulated Telegram SDK from the installed PWA's script cache.
	probePage, err := browser.NewPage(playwright.BrowserNewPageOptions{ServiceWorkers: playwright.ServiceWorkerPolicyBlock, Viewport: &playwright.Size{Width: 320, Height: 680}})
	if err != nil {
		t.Fatal(err)
	}
	defer probePage.Close()
	if _, err := probePage.Goto(server.URL + "/miniapp/"); err != nil {
		t.Fatal(err)
	}
	visible(t, probePage.GetByText("Откройте через бота"))
	// Exercise the mobile view independently of the signed API integration test.
	if err := probePage.Route("https://telegram.org/**", func(route playwright.Route) {
		if err := route.Fulfill(playwright.RouteFulfillOptions{ContentType: playwright.String("application/javascript"), Body: `window.Telegram={WebApp:{platform:"android",version:"8.0",initData:"mock",ready(){},expand(){},close(){}}}`}); err != nil {
			t.Error(err)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if err := probePage.Route("**/api/miniapp/probe", func(route playwright.Route) {
		if body, err := route.Request().PostData(); err != nil || body != `{"initData":"mock"}` {
			t.Error("wrong SDK payload")
		}
		if err := route.Fulfill(playwright.RouteFulfillOptions{ContentType: playwright.String("application/json"), Body: `{"ok":true}`}); err != nil {
			t.Error(err)
		}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := probePage.Goto(server.URL + "/miniapp/?test=1#tgWebAppData=mock"); err != nil {
		t.Fatal(err)
	}
	visible(t, probePage.GetByText("Проверка пройдена"))
	visible(t, probePage.GetByText("android · 8.0"))
	if overflow, err := probePage.Evaluate("document.documentElement.scrollWidth > window.innerWidth"); err != nil || overflow == true {
		t.Fatal("mini app overflow", err)
	}
	screenshot(t, probePage, "miniapp.png")
	testDraftForms(t, probePage, server.URL)
	if len(consoleErrors) != 0 {
		t.Fatalf("browser console errors: %#v", consoleErrors)
	}
}

func click(t *testing.T, page playwright.Page, name string, exact ...bool) {
	t.Helper()
	isExact := len(exact) > 0 && exact[0]
	if err := page.GetByRole("button", playwright.PageGetByRoleOptions{Name: name, Exact: playwright.Bool(isExact)}).Click(); err != nil {
		t.Fatalf("click %q: %v", name, err)
	}
}

func fillLabel(t *testing.T, page playwright.Page, label, value string) {
	t.Helper()
	if err := page.GetByLabel(label, playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)}).Fill(value); err != nil {
		t.Fatalf("fill %q: %v", label, err)
	}
}

func visible(t *testing.T, locator playwright.Locator) {
	t.Helper()
	if err := locator.WaitFor(playwright.LocatorWaitForOptions{State: playwright.WaitForSelectorStateVisible, Timeout: playwright.Float(15000)}); err != nil {
		t.Fatalf("element is not visible: %v", err)
	}
}

func screenshot(t *testing.T, page playwright.Page, name string) {
	t.Helper()
	if screenshotDir == "" {
		return
	}
	if err := os.MkdirAll(screenshotDir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(screenshotDir, name)
	if _, err := page.Screenshot(playwright.PageScreenshotOptions{Path: playwright.String(path), FullPage: playwright.Bool(true)}); err != nil {
		t.Fatal(err)
	}
}

func checkColor(t *testing.T, page playwright.Page, selector, color string) {
	t.Helper()
	_, err := page.WaitForFunction(`([selector, expected]) => {
 const card = document.querySelector(selector);
 return card && getComputedStyle(card).backgroundColor === expected;
 }`, []string{selector, color}, playwright.PageWaitForFunctionOptions{Timeout: playwright.Float(6000)})
	if err != nil {
		t.Fatalf("%s expected %s: %v", selector, color, err)
	}
}
