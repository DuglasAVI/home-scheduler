//go:build integration

package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/DuglasAVI/home-scheduler/internal/ai"
	"github.com/DuglasAVI/home-scheduler/internal/testdb"
)

func TestEditorTelegramMessages(t *testing.T) {
	db, _ := testdb.New(t)
	ctx := context.Background()
	var user int64
	if err := db.DB().QueryRow("INSERT INTO users(username,username_normalized,pass_hash) VALUES ('MiniBuyer','minibuyer','n/a') RETURNING id").Scan(&user); err != nil {
		t.Fatal(err)
	}
	f, err := db.CreateFamily(ctx, user, "MiniFamily", "Europe/Moscow")
	if err != nil {
		t.Fatal(err)
	}
	code, err := db.DictationCode(ctx, user, f.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.LinkDictation(ctx, 4545, code); err != nil {
		t.Fatal(err)
	}
	l, err := db.DictationUser(ctx, 4545)
	if err != nil {
		t.Fatal(err)
	}
	cat, err := db.SaveShoppingCategory(ctx, f.ID, 0, "Новый год")
	if err != nil {
		t.Fatal(err)
	}
	buttons := make(chan [2]string, 3)
	receipts := make(chan string, 2)
	retry := make(chan bool, 1)
	retry <- true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Chat    int64 `json:"chat_id"`
			Message int64 `json:"message_id"`
			Text    string
			Markup  struct {
				Keys [][]struct {
					Data string               `json:"callback_data"`
					App  struct{ URL string } `json:"web_app"`
				} `json:"inline_keyboard"`
			} `json:"reply_markup"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.Chat != 4545 {
			t.Error(body, err)
			return
		}
		if r.URL.Path == "/botfake/sendMessage" {
			if !strings.Contains(body.Text, "Дом · Новый год") || !strings.Contains(body.Text, "• мандарины") {
				t.Error(body.Text)
			}
			keys := body.Markup.Keys
			if len(keys) < 2 || len(keys[1]) < 1 {
				t.Error("missing button")
				return
			}
			link, _ := url.Parse(keys[1][0].App.URL)
			token := strings.TrimPrefix(keys[0][0].Data, "note:save:")
			if link.Path != "/miniapp/editor/" || link.Host != "example.test" || strings.Contains(link.String(), token) {
				t.Error("bad editor URL")
			}
			buttons <- [2]string{token, link.Query().Get("draft")}
		} else if r.URL.Path == "/botfake/editMessageText" && body.Message == 20 {
			select {
			case <-retry:
				fmt.Fprint(w, `{"ok":false,"error_code":500}`)
				return
			default:
				receipts <- body.Text
			}
		} else {
			t.Error(r.URL.Path)
		}
		fmt.Fprint(w, `{"ok":true,"result":{"message_id":20}}`)
	}))
	defer srv.Close()
	worker := NewWorker(db, NewClient("fake", srv.URL), "https://example.test")
	worker.botID = 666
	worker.EnableDictation(db, ai.Client{})
	msg := &Message{From: User{ID: 4545}, Chat: Chat{ID: 4545, Type: "private"}}
	send := func() [2]string {
		msg.ID++
		msg.Text = "Купить мандарины в категорию Новый год"
		if result := worker.draft(ctx, msg, l); result != "" || len(buttons) != 1 {
			t.Fatal(result)
		}
		return <-buttons
	}
	pair := send()
	e, err := db.Editor(ctx, 4545, pair[1])
	if err != nil {
		t.Fatal(err)
	}
	if err = db.SubmitEditor(ctx, e, nil); err != nil {
		t.Fatal(err)
	}
	if err = worker.deliverReceipts(ctx); err == nil {
		t.Fatal("failed delivery was lost")
	}
	if _, err = db.DB().Exec("UPDATE draft_receipts SET next_try=now() WHERE bot_id=666 AND message_id=20 AND attempts=1"); err != nil {
		t.Fatal(err)
	}
	if err = worker.deliverReceipts(ctx); err != nil || len(receipts) != 1 || <-receipts != "Черновик отменён" {
		t.Fatal("no cancellation receipt", err)
	}
	pair = send()
	if _, err = db.FinishDraft(ctx, 4545, pair[0], true); err != nil {
		t.Fatal(err)
	}
	homes, err := db.Shopping(ctx, f.ID)
	if err != nil || len(homes[0].Items) != 1 || homes[0].Items[0].CategoryID != cat.ID {
		t.Fatal(homes, err)
	}
}
