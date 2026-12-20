//go:build integration

package telegram

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/ai"
	"github.com/DuglasAVI/home-scheduler/internal/calendar"
	"github.com/DuglasAVI/home-scheduler/internal/store"
	"github.com/DuglasAVI/home-scheduler/internal/testdb"
)

func TestTextChangesAndPurchases(t *testing.T) {
	ctx := context.Background()
	db, _ := testdb.New(t)
	var uid int64
	if err := db.DB().QueryRow("INSERT INTO users(username,username_normalized,pass_hash) VALUES ('TextChange','textchange','n/a') RETURNING id").Scan(&uid); err != nil {
		t.Fatal(err)
	}
	cal := calendar.NewService(db)
	f, err := cal.CreateFamily(ctx, uid, "Тест", "Europe/Moscow")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Город", "Прио"} {
		if err := db.SaveHome(ctx, f.ID, 0, name, false); err != nil {
			t.Fatal(err)
		}
	}
	code, err := db.DictationCode(ctx, uid, f.ID)
	if err != nil {
		t.Fatal(err)
	}
	const tg = 5757557
	// Other cases in this suite verify global monthly usage totals.
	t.Cleanup(func() {
		if _, err := db.DB().Exec("DELETE FROM ai_usage WHERE telegram_id=$1", tg); err != nil {
			t.Error(err)
		}
	})
	if _, err := db.LinkDictation(ctx, tg, code); err != nil {
		t.Fatal(err)
	}
	type response struct {
		Text   string
		Markup struct {
			Rows [][]struct {
				Data string `json:"callback_data"`
				App  any    `json:"web_app"`
			} `json:"inline_keyboard"`
		} `json:"reply_markup"`
	}
	sent := make(chan response, 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/botfake/sendMessage", "/botfake/editMessageText":
			var res response
			if err := json.NewDecoder(r.Body).Decode(&res); err != nil {
				t.Error(err)
			}
			sent <- res
		case "/botfake/answerCallbackQuery":
		default:
			t.Error(r.URL.Path)
		}
		fmt.Fprint(w, `{"ok":true,"result":{"message_id":50}}`)
	}))
	defer srv.Close()
	w := NewWorker(db, NewClient("fake", srv.URL), "https://example.test")
	w.botID = 888
	w.EnableDictation(db, ai.Client{})
	w.assistant.slots = make(chan struct{}, 1)
	w.SetNow(func() time.Time { return time.Date(2026, 12, 15, 22, 10, 0, 0, time.UTC) })
	m := Message{From: User{ID: tg}, Chat: Chat{ID: tg, Type: "private"}}
	receive := func() response {
		t.Helper()
		select {
		case res := <-sent:
			return res
		case <-time.After(4 * time.Second):
			t.Fatal("missing Telegram reply")
			return response{}
		}
	}
	preview := func(text string, expect ...string) string {
		t.Helper()
		m.ID++
		msg := m
		msg.Text = text
		w.handleUpdate(ctx, Update{Message: &msg})
		res := receive()
		// The fake Telegram server publishes the preview before the worker
		// has bound its editor. Wait for this job before confirming its draft.
		select {
		case w.assistant.slots <- struct{}{}:
			<-w.assistant.slots
		case <-time.After(4 * time.Second):
			t.Fatal("preview job did not finish")
		}
		for _, s := range expect {
			if !strings.Contains(res.Text, s) {
				t.Fatalf("expected %q in %s", s, res.Text)
			}
		}
		if len(res.Markup.Rows) == 0 {
			t.Fatal("missing confirmation", res.Text)
		}
		if strings.Contains(res.Text, "Было") {
			for _, row := range res.Markup.Rows {
				for _, b := range row {
					if b.App != nil {
						t.Fatal("creation editor offered for update")
					}
				}
			}
		}
		return res.Markup.Rows[0][0].Data
	}
	confirm := func(data string) string {
		t.Helper()
		w.handleUpdate(ctx, Update{Callback: &Callback{ID: "cb", Message: &Message{Chat: m.Chat, ID: 50}, From: m.From, Data: data}})
		return receive().Text
	}
	minutes := 30
	in := calendar.EntryInput{Title: "Запись к логопеду", EntryDate: "2026-12-17", StartTime: "11:00", Notes: "Кабинет 7", Schedule: calendar.Schedule{RemindMinutes: &minutes}}
	original, err := cal.CreateEntry(ctx, f.ID, uid, in)
	if err != nil {
		t.Fatal(err)
	}
	list := func(date string) []calendar.Entry {
		t.Helper()
		entries, err := db.ListEntries(ctx, f.ID, date, date)
		if err != nil {
			t.Fatal(err)
		}
		return entries
	}
	const command = "измени запись к логопеду на завтра, новое время 15:00"
	data := preview(command, "Было", "11:00", "15:00", "17.12.2026", "логопеду")
	token := strings.TrimPrefix(data, "note:save:")
	if _, err := db.FinishDraft(ctx, tg+1, token, true); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("other user", err)
	}
	if got := list(in.EntryDate); len(got) != 1 || got[0].StartTime != "11:00" {
		t.Fatal("saved early", got)
	}
	if text := confirm(data); !strings.Contains(text, "изменена") {
		t.Fatal(text)
	}
	if _, err := db.FinishDraft(ctx, tg, token, true); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("duplicate", err)
	}
	got := list(in.EntryDate)
	if len(got) != 1 || got[0].ID != original.ID || got[0].Version != 2 || got[0].StartTime != "15:00" || got[0].Notes != in.Notes || got[0].RemindMinutes == nil || *got[0].RemindMinutes != 30 {
		t.Fatal(got)
	}
	data = preview("измени запись к логопеду на завтра, новое время 16:00", "16:00")
	in.Version = 2
	in.StartTime = "14:00"
	if _, err := cal.UpdateEntry(ctx, f.ID, original.ID, uid, in); err != nil {
		t.Fatal(err)
	}
	if _, err := db.FinishDraft(ctx, tg, strings.TrimPrefix(data, "note:save:"), true); !errors.Is(err, calendar.ErrConflict) {
		t.Fatal("stale edit", err)
	}
	if got := list(in.EntryDate); len(got) != 1 || got[0].StartTime != "14:00" {
		t.Fatal(got)
	}
	series, err := cal.CreateEntry(ctx, f.ID, uid, calendar.EntryInput{Title: "Музыка", EntryDate: "2026-12-16", Schedule: calendar.Schedule{Repeat: "daily"}})
	if err != nil {
		t.Fatal(err)
	}
	data = preview("измени заметку Музыка на завтра, новое время 09:00", "только этот повтор")
	confirm(data)
	if got := list("2026-12-18"); len(got) != 1 || got[0].ID != series.ID || got[0].StartTime != "" {
		t.Fatal(got)
	}
	if got := list("2026-12-17"); len(got) != 2 || got[0].Title != "Музыка" || got[0].StartTime != "09:00" || got[0].ID == series.ID {
		t.Fatal(got)
	}
	confirm(preview("купить в город воду и бананы", "Город · Ближайшие", "• воду\n• бананы"))
	confirm(preview("запланировать купить в Прио диван", "Прио · Запланированные", "• диван"))
	homes, err := db.Shopping(ctx, f.ID)
	if err != nil || len(homes) != 3 || len(homes[0].Items) != 0 || len(homes[1].Items) != 2 || homes[1].Items[0].Planned || len(homes[2].Items) != 1 || !homes[2].Items[0].Planned || homes[2].Items[0].Title != "диван" {
		t.Fatal(homes, err)
	}

	// Exhaust the AI budget without blocking a local shopping list.
	if _, err := db.DB().Exec("INSERT INTO ai_usage(telegram_id,message_id,voice_seconds,cost_micro) VALUES ($1,99,0,$2)", tg, store.MonthBudget); err != nil {
		t.Fatal(err)
	}
	if err := db.SetMainHome(ctx, f.ID, homes[2].ID); err != nil {
		t.Fatal(err)
	}
	want := []string{"морковь", "картофель", "зелень?", "фарш говяжий", "курица бедро без кости ?", "горошек", "огурцы", "сливки безлактозные"}
	data = preview(pastedList, "Прио · Ближайшие", "• "+strings.Join(want, "\n• "))
	homes, err = db.Shopping(ctx, f.ID)
	if err != nil || len(homes) != 3 || homes[0].Name != "Прио" || len(homes[0].Items) != 1 {
		t.Fatal("saved before confirmation", homes, err)
	}
	confirm(data)
	confirm(preview("вода 1,5 л, сыр и зелень", "Прио · Ближайшие", "• вода 1,5 л\n• сыр и зелень"))
	want = append(want, "вода 1,5 л", "сыр и зелень")
	homes, err = db.Shopping(ctx, f.ID)
	if err != nil || len(homes) != 3 || homes[0].Name != "Прио" || len(homes[0].Items) != 1+len(want) || len(homes[1].Items) != 0 || len(homes[2].Items) != 2 {
		t.Fatal(homes, err)
	}
	for i, item := range homes[0].Items[1:] {
		if item.Title != want[i] || item.Planned || item.CategoryID != 0 {
			t.Errorf("expected %q in nearest purchases, got %+v", want[i], item)
		}
	}
	preview("Поставь напоминание на среду, записать собаку на груминг во вторник", "Записать собаку на груминг")
	if n, v, cost, err := db.AIStats(ctx); err != nil || n != 1 || v != 0 || cost != store.MonthBudget {
		t.Fatal(n, v, cost, err)
	}
	if err := db.ReserveLocalCommand(ctx, tg, m.ID); !errors.Is(err, store.ErrDuplicate) {
		t.Fatal("duplicate local command", err)
	}
	for i := m.ID + 1; i <= 20; i++ {
		if err := db.ReserveLocalCommand(ctx, tg, i); err != nil {
			t.Fatal(i, err)
		}
	}
	if err := db.ReserveLocalCommand(ctx, tg, 21); !errors.Is(err, store.ErrLimit) {
		t.Fatal("local rate limit", err)
	}
}
