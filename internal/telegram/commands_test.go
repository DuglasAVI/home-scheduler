package telegram

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/calendar"
	"github.com/DuglasAVI/home-scheduler/internal/store"
)

type commandStore struct {
	fakeStore
	binding  store.TelegramBinding
	linked   bool
	from, to string
}

func (s *commandStore) TelegramBinding(_ context.Context, id int64) (store.TelegramBinding, error) {
	if !s.linked || id != s.binding.ChatID {
		return store.TelegramBinding{}, calendar.ErrNotFound
	}
	return s.binding, nil
}
func (s *commandStore) ConnectTelegramChat(_ context.Context, code string, id int64, _ string) error {
	if code != "GOOD" {
		return calendar.ErrNotFound
	}
	if s.linked {
		return calendar.ErrConflict
	}
	s.linked = true
	s.binding.ChatID = id
	return nil
}
func (s *commandStore) DisconnectTelegramChat(_ context.Context, chatID, id int64) error {
	if id != s.binding.ID || chatID != s.binding.ChatID {
		return calendar.ErrNotFound
	}
	s.linked = false
	return nil
}
func (s *commandStore) ListEntries(_ context.Context, familyID int64, from, to string) ([]calendar.Entry, error) {
	if familyID != 42 {
		return nil, calendar.ErrNotFound
	}
	s.from, s.to = from, to
	return []calendar.Entry{{Title: "Семейное", EntryDate: from}, {Title: "Личное", EntryDate: from, CalendarID: 7}}, nil
}

func TestBotCommands(t *testing.T) {
	type request struct {
		Text     string `json:"text"`
		Commands []any  `json:"commands"`
		Markup   struct {
			Buttons [][]struct {
				Data string `json:"callback_data"`
			} `json:"inline_keyboard"`
		} `json:"reply_markup"`
	}
	sent := make(chan request, 10)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body request
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		var result any = true
		switch r.URL.Path {
		case "/botfake/getMe":
			result = User{Username: "FamilyBot"}
		case "/botfake/setMyCommands":
			if len(body.Commands) != 8 {
				t.Errorf("menu: %v", body.Commands)
			}
		case "/botfake/getChatAdministrators":
			result = []map[string]User{{"user": {ID: 1}}, {"user": {ID: 3}}}
		case "/botfake/sendMessage":
			sent <- body
			result = Message{ID: 11}
		case "/botfake/answerCallbackQuery":
			sent <- body
		case "/botfake/editMessageText":
		default:
			t.Errorf("unexpected method %s", r.URL.Path)
		}
		json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result})
	}))
	defer api.Close()
	ctx := context.Background()
	s := &commandStore{binding: store.TelegramBinding{FamilyID: 42, FamilyName: "Дом", TelegramSettings: calendar.TelegramSettings{ID: 71, Timezone: "Europe/Moscow", DailyEnabled: true, DailyTime: "08:15"}}}
	worker := NewWorker(s, NewClient("fake", api.URL), "")
	now := time.Date(2026, 12, 13, 22, 30, 0, 0, time.UTC)
	worker.SetNow(func() time.Time { return now })
	if err := worker.setupCommands(ctx); err != nil {
		t.Fatal(err)
	}
	chat := Chat{ID: -123, Type: "supergroup"}
	check := func(u Update, want string) request {
		t.Helper()
		worker.handleUpdate(ctx, u)
		select {
		case got := <-sent:
			if want == "" || !strings.Contains(got.Text, want) {
				t.Fatalf("want %q got %q", want, got.Text)
			}
			return got
		default:
			if want != "" {
				t.Fatalf("missing reply %q", want)
			}
			return request{}
		}
	}
	send := func(user int64, text, want string) request {
		t.Helper()
		return check(Update{Message: &Message{Chat: chat, From: User{ID: user}, Text: text}}, want)
	}
	send(1, "/start", "/connect@FamilyBot")
	send(1, "/help", "/tomorrow")
	send(1, "/today", notLinked)
	send(1, "/connect@OtherBot GOOD", "")
	send(1, "/connection GOOD", "")
	send(2, "/connect GOOD", adminOnly)
	send(1, "/connect BAD", "Код не найден")
	send(1, "/connect@familybot GOOD", "Чат подключён")
	send(1, "/connect GOOD", "другой семьёй")
	send(2, "/status", "Дом")
	send(2, "/status", "08:15")
	if got := send(2, "/today", "Семейное"); strings.Contains(got.Text, "Личное") || s.from != "2026-12-14" || s.to != s.from {
		t.Fatal(got.Text)
	}
	send(2, "/tomorrow", "завтра")
	if s.from != "2026-12-15" || s.to != s.from {
		t.Fatal(s.from, s.to)
	}
	s.binding.IncludePersonal = true
	now = now.AddDate(0, 0, 6)
	send(2, "/week", "Личное")
	if s.from != "2026-12-14" || s.to != "2026-12-20" {
		t.Fatal(s.from, s.to)
	}
	send(2, "/disconnect", adminOnly)
	prompt := func() request { return send(1, "/disconnect", "Отвязать семью") }
	click := func(req request, index int, user int64, want string) {
		t.Helper()
		check(Update{Callback: &Callback{ID: "test", From: User{ID: user}, Message: &Message{Chat: chat, ID: 11}, Data: req.Markup.Buttons[0][index].Data}}, want)
	}
	first := prompt()
	click(first, 0, 3, "автор команды")
	click(first, 1, 1, "отменена")
	click(first, 0, 1, "устарело")
	expired := prompt()
	now = now.Add(3 * time.Minute)
	click(expired, 0, 1, "устарело")
	send(2, "/status", "Дом")
	last := prompt()
	click(last, 0, 1, "Чат отвязан")
	click(last, 0, 1, "устарело")
	send(2, "/week", notLinked)
}
