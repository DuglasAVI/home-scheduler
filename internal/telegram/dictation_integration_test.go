//go:build integration

package telegram

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/ai"
	"github.com/DuglasAVI/home-scheduler/internal/calendar"
	"github.com/DuglasAVI/home-scheduler/internal/store"
	"github.com/DuglasAVI/home-scheduler/internal/testdb"
)

type localAI func(*http.Request) (*http.Response, error)

func (f localAI) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestDictation(t *testing.T) {
	ctx := context.Background()
	db, _ := testdb.New(t)
	var uid int64
	if err := db.DB().QueryRow("INSERT INTO users(username,username_normalized,pass_hash) VALUES ('Dictation','dictation','n/a') RETURNING id").Scan(&uid); err != nil {
		t.Fatal(err)
	}
	family, err := calendar.NewService(db).CreateFamily(ctx, uid, "Дом", "Europe/Moscow")
	if err != nil {
		t.Fatal(err)
	}
	cal, err := db.CreateMemberCalendar(ctx, family.ID, uid, "Работа", "#aadcff")
	if err != nil {
		t.Fatal(err)
	}
	code, err := db.DictationCode(ctx, uid, family.ID)
	if err != nil {
		t.Fatal(err)
	}
	const tg = 123456
	key := filepath.Join(t.TempDir(), "key")
	if err = os.WriteFile(key, []byte("fake"), 0600); err != nil {
		t.Fatal(err)
	}
	var speechCalls, modelCalls atomic.Int32
	tokenCh := make(chan string, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/botfake/getFile":
			fmt.Fprint(w, `{"ok":true,"result":{"file_path":"voice/a.oga"}}`)
			return
		case "/file/botfake/voice/a.oga":
			fmt.Fprint(w, "OggSmock")
			return
		case "/botfake/sendMessage":
			var body struct {
				Text   string
				Markup struct {
					Keys [][]struct {
						Data string `json:"callback_data"`
					} `json:"inline_keyboard"`
				} `json:"reply_markup"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if len(body.Markup.Keys) > 0 {
				if strings.Contains(body.Text, "Купить корм") {
					for _, part := range []string{"📅 Купить корм", "Заметки: надо купить корм во вторник", "Календарь: Семейный", "16.12.2026 в 08:00"} {
						if !strings.Contains(body.Text, part) {
							t.Error("wrong calendar preview", body.Text)
						}
					}
				} else if strings.Contains(body.Text, "колбасы") {
					if !strings.Contains(body.Text, "🛒 Дом · Ближайшие") || !strings.Contains(body.Text, "• яйца\n• 2 пачки колбасы\n• хлеб") {
						t.Error(body.Text)
					}
				} else if strings.Contains(body.Text, "🛒") {
					if !strings.Contains(body.Text, "Дача · Ближайшие") || !strings.Contains(body.Text, "• яйца\n• огурцы\n• хлеб") {
						t.Error(body.Text)
					}
				} else if strings.Contains(body.Text, "груминг") {
					for _, part := range []string{"Заметки: Записать на вторник", "16.12.2026 в 08:00", "Календарь: Семейный"} {
						if !strings.Contains(body.Text, part) {
							t.Error("missing", part, body.Text)
						}
					}
				} else if !strings.Contains(body.Text, "Работа") || !strings.Contains(body.Text, "60 мин.") {
					t.Error(body.Text)
				}
				tokenCh <- body.Markup.Keys[0][0].Data
			}
		}
		fmt.Fprint(w, `{"ok":true,"result":{}}`)
	}))
	defer srv.Close()
	worker := NewWorker(db, NewClient("fake", srv.URL), "")
	worker.EnableDictation(db, ai.Client{Folder: "test", KeyFile: key, HTTP: &http.Client{Transport: localAI(func(r *http.Request) (*http.Response, error) {
		data, _ := io.ReadAll(r.Body)
		if r.Header.Get("Authorization") != "Api-Key fake" {
			t.Error("missing auth")
		}
		var body string
		switch r.URL.Host {
		case "stt.api.cloud.yandex.net":
			if string(data) != "OggSmock" {
				t.Error("voice data")
			}
			body = `{"result":"Созвон завтра в пять в календарь Работа"}`
			if speechCalls.Add(1) == 2 {
				body = `{"result":"Поставь напоминание на среду записать собаку на груминг во вторник, напомни за час"}`
			}
			if speechCalls.Load() == 3 {
				body = `{"result":"Купить яйца огурцы и хлеб"}`
			}
			if speechCalls.Load() == 4 {
				body = `{"result":"Купить яйца 2 пачки колбасы и хлеб"}`
			}
		case "ai.api.cloud.yandex.net":
			modelCalls.Add(1)
			for needle, raw := range map[string]string{
				"груминг":       `{"kind":"calendar","title":"Записать собаку на груминг","entryDate":"2026-12-16"}`,
				"яйца огурцы":   `{"kind":"shopping","titles":["яйца","огурцы","хлеб"]}`,
				"пачки колбасы": `{"kind":"shopping","titles":["яйца","2 пачки колбасы","хлеб"]}`,
			} {
				if strings.Contains(string(data), needle) {
					body = fmt.Sprintf(`{"choices":[{"message":{"content":%q}}],"usage":{"prompt_tokens":100,"completion_tokens":30}}`, raw)
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
				}
			}
			if strings.Contains(string(data), "купить корм") {
				if strings.Contains(string(data), "вторник") || !strings.Contains(string(data), "2026-12-16 купить корм") {
					t.Error("notes leaked into scheduling", string(data))
				}
				body = `{"choices":[{"message":{"content":"{\"title\":\"Купить корм\",\"entryDate\":\"2026-12-16\"}"}}],"usage":{"prompt_tokens":420,"completion_tokens":51}}`
				break
			}
			if !strings.Contains(string(data), "Созвон завтра") || !strings.Contains(string(data), "Работа") {
				t.Error("bad AI input")
			}
			body = `{"choices":[{"message":{"content":"\u0060\u0060\u0060\n{\"title\":\"Созвон\",\"entryDate\":\"2027-01-05\",\"startTime\":\"17:00\",\"calendar\":\"Работа\",\"remindMinutes\":60}\n\u0060\u0060\u0060"}}],"usage":{"prompt_tokens":500,"completion_tokens":100}}`
		default:
			t.Error("unexpected request")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}})
	m := Message{From: User{ID: tg}, Chat: Chat{ID: tg, Type: "private"}, ID: 1, Text: "/link " + code}
	worker.handleUpdate(ctx, Update{Message: &m})
	l, err := db.DictationUser(ctx, tg)
	if err != nil || l.UserID != uid {
		t.Fatal(err)
	}
	if _, err = db.LinkDictation(ctx, tg+1, code); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("code reuse", err)
	}
	voice := Message{From: m.From, Chat: m.Chat, ID: 2, Voice: &Voice{FileID: "id", Duration: 12}}
	group := voice
	group.Chat = Chat{ID: -555, Type: "group"}
	worker.handleUpdate(ctx, Update{Message: &group})
	worker.handleUpdate(ctx, Update{Message: &voice})
	var data string
	select {
	case data = <-tokenCh:
	case <-time.After(5 * time.Second):
		t.Fatal("no preview")
	}
	list := func() []calendar.Entry {
		e, err := db.ListEntries(ctx, family.ID, "2027-01-05", "2027-01-05")
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	if len(list()) != 0 {
		t.Fatal("saved before confirmation")
	}
	token := strings.TrimPrefix(data, "note:save:")
	if _, err = db.FinishDraft(ctx, tg+1, token, true); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("wrong user", err)
	}
	cb := &Callback{ID: "test", Message: &Message{Chat: m.Chat, ID: 3}, From: m.From, Data: data}
	worker.handleUpdate(ctx, Update{Callback: cb})
	worker.handleUpdate(ctx, Update{Callback: cb})
	got := list()
	if len(got) != 1 || got[0].CreatedBy != "Dictation" || got[0].CalendarID != cal.ID || got[0].Title != "Созвон" || got[0].RemindMinutes == nil {
		t.Fatal(got)
	}
	n, v, total, err := db.AIStats(ctx)
	if err != nil || n != 1 || v != 1 || total != 232600 {
		t.Fatal(n, v, total, err)
	}
	if err = db.ReserveAI(ctx, tg, 2, 12); !errors.Is(err, store.ErrDuplicate) {
		t.Fatal("duplicate", err)
	}
	worker.SetNow(func() time.Time { return time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC) })
	m = Message{From: m.From, Chat: m.Chat, ID: 4, Voice: &Voice{FileID: "booking", Duration: 5}}
	worker.handleUpdate(ctx, Update{Message: &m})
	select {
	case cb.Data = <-tokenCh:
	case <-time.After(5 * time.Second):
		t.Fatal("no grooming draft")
	}
	n, v, total, err = db.AIStats(ctx)
	if err != nil || n != 2 || v != 2 || total != 411200 {
		t.Fatal(n, v, total, err)
	}
	worker.handleUpdate(ctx, Update{Callback: cb})
	grooming, err := db.ListEntries(ctx, family.ID, "2026-12-15", "2026-12-16")
	if err != nil || len(grooming) != 1 || grooming[0].EntryDate != "2026-12-16" || grooming[0].Notes != "Записать на вторник" || grooming[0].RemindMinutes == nil || *grooming[0].RemindMinutes != 60 || grooming[0].StartTime != "" || grooming[0].CalendarID != 0 {
		t.Fatal(grooming, err)
	}
	if err = db.SaveHome(ctx, family.ID, 0, "Дача", false); err != nil {
		t.Fatal(err)
	}
	homes, err := db.Shopping(ctx, family.ID)
	if err != nil || len(homes) != 2 {
		t.Fatal(err, homes)
	}
	if err = db.SetMainHome(ctx, family.ID, homes[1].ID); err != nil {
		t.Fatal(err)
	}
	m.ID = 5
	worker.handleUpdate(ctx, Update{Message: &m})
	select {
	case cb.Data = <-tokenCh:
	case <-time.After(5 * time.Second):
		t.Fatal("no shopping preview")
	}
	if err = db.SetMainHome(ctx, family.ID, homes[0].ID); err != nil {
		t.Fatal(err)
	}
	if before, _ := db.Shopping(ctx, family.ID); len(before[1].Items) != 0 {
		t.Fatal(before)
	}
	worker.handleUpdate(ctx, Update{Callback: cb})
	worker.handleUpdate(ctx, Update{Callback: cb})
	if after, _ := db.Shopping(ctx, family.ID); len(after[1].Items) != 3 || len(after[0].Items) != 0 || after[1].Items[0].Title != "яйца" || after[1].Items[1].Title != "огурцы" || after[1].Items[2].Title != "хлеб" {
		t.Fatal(after)
	}
	note := Message{From: m.From, Chat: m.Chat, ID: 6, Text: "Поставь напоминание на среду купить корм. В заметку добавь что надо купить корм во вторник, напомни за час"}
	worker.handleUpdate(ctx, Update{Message: &note})
	select {
	case cb.Data = <-tokenCh:
	case <-time.After(5 * time.Second):
		t.Fatal("no calendar preview for purchase reminder")
	}
	worker.handleUpdate(ctx, Update{Callback: cb})
	entries, err := db.ListEntries(ctx, family.ID, "2026-12-16", "2026-12-16")
	if err != nil || len(entries) != 2 {
		t.Fatal(entries, err)
	}
	var found bool
	for _, entry := range entries {
		if entry.Title == "Купить корм" && entry.Notes == "надо купить корм во вторник" && entry.RemindMinutes != nil && *entry.RemindMinutes == 60 && entry.CalendarID == 0 {
			found = true
		}
	}
	if !found {
		t.Fatal("lost calendar reminder", entries)
	}
	if after, _ := db.Shopping(ctx, family.ID); len(after[0].Items) != 0 || len(after[1].Items) != 3 {
		t.Fatal("reminder changed shopping", after)
	}
	quantity := Message{From: m.From, Chat: m.Chat, ID: 7, Voice: &Voice{FileID: "quantity", Duration: 5}}
	worker.handleUpdate(ctx, Update{Message: &quantity})
	select {
	case cb.Data = <-tokenCh:
	case <-time.After(5 * time.Second):
		t.Fatal("no quantity preview")
	}
	if before, err := db.Shopping(ctx, family.ID); err != nil || len(before[0].Items) != 0 {
		t.Fatal(before, err)
	}
	worker.handleUpdate(ctx, Update{Callback: cb})
	after, err := db.Shopping(ctx, family.ID)
	if err != nil || len(after) != 2 || len(after[0].Items) != 3 || len(after[1].Items) != 3 {
		t.Fatal(after, err)
	}
	for i, want := range []string{"яйца", "2 пачки колбасы", "хлеб"} {
		if item := after[0].Items[i]; item.Title != want || item.Planned {
			t.Fatal(item)
		}
	}
	for _, action := range []string{"cancel", "expiry", "unlink"} {
		token, err = db.SaveDraft(ctx, l.ID, calendar.EntryInput{Title: "Extra", EntryDate: "2027-01-05"})
		if err != nil {
			t.Fatal(err)
		}
		switch action {
		case "cancel":
			_, err = db.FinishDraft(ctx, tg, token, false)
		case "expiry":
			_, err = db.DB().Exec("UPDATE ai_drafts SET expires_at=now()")
		case "unlink":
			err = db.UnlinkDictation(ctx, uid)
		}
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.FinishDraft(ctx, tg, token, true); !errors.Is(err, sql.ErrNoRows) {
			t.Fatal(action, err)
		}
	}
	if modelCalls.Load() != 5 || speechCalls.Load() != 4 {
		t.Fatal("model and voice", modelCalls.Load(), speechCalls.Load())
	}
	// The five messages above exhaust the per-minute quota.
	if err = db.ReserveAI(ctx, tg, 15, 0); !errors.Is(err, store.ErrLimit) {
		t.Fatal("minute limit", err)
	}
	if _, err = db.DB().Exec("UPDATE ai_usage SET cost_micro=$1 WHERE telegram_id=$2 AND message_id=2", store.MonthBudget, tg); err != nil {
		t.Fatal(err)
	}
	if err = db.ReserveAI(ctx, tg+1, 19, 0); !errors.Is(err, store.ErrLimit) {
		t.Fatal("global limit", err)
	}
	if err = db.CleanDictation(ctx); err != nil {
		t.Fatal(err)
	}
	if len(list()) != 1 {
		t.Fatal("duplicate")
	}
}
