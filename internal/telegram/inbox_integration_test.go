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

	"github.com/DuglasAVI/home-scheduler/internal/ai"
	"github.com/DuglasAVI/home-scheduler/internal/store"
	"github.com/DuglasAVI/home-scheduler/internal/testdb"
)

func TestInbox(t *testing.T) {
	db, _ := testdb.New(t)
	ctx := context.Background()
	var uid int64
	if err := db.DB().QueryRow("INSERT INTO users(username,username_normalized,pass_hash) VALUES ('Inbox','inbox','n/a') RETURNING id").Scan(&uid); err != nil {
		t.Fatal(err)
	}
	f, err := db.CreateFamily(ctx, uid, "InboxFamily", "Europe/Moscow")
	if err != nil {
		t.Fatal(err)
	}
	code, err := db.DictationCode(ctx, uid, f.ID)
	if err != nil {
		t.Fatal(err)
	}
	const tg = 995151
	t.Cleanup(func() { db.DB().Exec("DELETE FROM ai_usage WHERE telegram_id=$1", tg) })
	if _, err = db.LinkDictation(ctx, tg, code); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	key := filepath.Join(t.TempDir(), "key")
	if err = os.WriteFile(key, []byte("fake"), 0600); err != nil {
		t.Fatal(err)
	}
	provider := ai.Client{Folder: "test", KeyFile: key, HTTP: &http.Client{Transport: localAI(func(r *http.Request) (*http.Response, error) {
		calls.Add(1)
		data, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(data), "завтра") || strings.Contains(string(data), "InboxFamily") {
			t.Error("wrong remote context")
		}
		raw := `{"kind":"shopping","titles":["арбуз"]}`
		body := fmt.Sprintf(`{"choices":[{"message":{"content":%q}}],"usage":{"prompt_tokens":50,"completion_tokens":11}}`, raw)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}}
	sent := make(chan string, 10)
	var fail atomic.Bool
	var seq atomic.Int64
	links := make(chan string, 10)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Markup struct {
				Keys [][]struct {
					Data string               `json:"callback_data"`
					App  struct{ URL string } `json:"web_app"`
				} `json:"inline_keyboard"`
			} `json:"reply_markup"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || len(body.Markup.Keys) == 0 {
			t.Error("missing draft")
			return
		}
		if len(body.Markup.Keys) > 1 {
			links <- body.Markup.Keys[1][0].App.URL
		}
		sent <- strings.TrimPrefix(body.Markup.Keys[0][0].Data, "note:save:")
		if fail.Swap(false) {
			fmt.Fprint(w, `{"ok":false,"error_code":502}`)
			return
		}
		fmt.Fprintf(w, `{"ok":true,"result":{"message_id":%d}}`, seq.Add(1))
	}))
	defer srv.Close()
	newWorker := func() *Worker {
		w := NewWorker(db, NewClient("fake", srv.URL), "https://example.test")
		w.botID = 71
		w.EnableDictation(db, provider)
		return w
	}
	w := newWorker()
	accept := func(n int64, text string) {
		t.Helper()
		err := w.acceptUpdate(ctx, Update{UpdateID: n, Message: &Message{ID: n, Text: text, From: User{ID: tg}, Chat: Chat{Type: "private", ID: tg}}})
		if err != nil {
			t.Fatal(err)
		}
		if got, err := db.WorkerState(ctx, "telegram_update_offset"); err != nil || got != n+1 {
			t.Fatal("cursor", got, err)
		}
	}
	claim := func(paid bool) store.InboxJob {
		t.Helper()
		j, err := db.ClaimMessage(ctx, w.botID, paid)
		if err != nil {
			t.Fatal(err)
		}
		return j
	}
	process := func(paid bool) {
		t.Helper()
		if err := w.processMessage(ctx, claim(paid)); err != nil {
			t.Fatal(err)
		}
	}
	expire := func() {
		t.Helper()
		if _, err := db.DB().Exec("UPDATE telegram_inbox SET available_at=now() WHERE bot_id=71"); err != nil {
			t.Fatal(err)
		}
	}
	link, err := db.DictationUser(ctx, tg)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"Купить " + strings.Repeat("сыр, ", 20) + "молоко", "Купить " + strings.Repeat("я", 161), "Купить хле\tб"} {
		p, paid := w.prepare(ctx, &Message{Text: text, ID: 80, From: User{ID: tg}}, link, &store.InboxJob{Attempts: 2})
		if paid || p.reply.Text != missingProduct || calls.Load() != 0 {
			t.Fatal("limit bypass", p.reply, paid)
		}
	}
	accept(1, "Купить арбуз завтра")
	accept(1, "Купить арбуз завтра")
	process(false)
	if calls.Load() != 0 {
		t.Fatal("local lane called Yandex")
	}
	paid := claim(true)
	accept(2, "сыр, хлеб")
	process(false)
	if calls.Load() != 0 {
		t.Fatal("clear list used AI")
	}
	if _, err = db.FinishDraft(ctx, tg, <-sent, true); err != nil {
		t.Fatal(err)
	}
	fail.Store(true)
	if err := w.processMessage(ctx, paid); err == nil {
		t.Fatal("expected 502")
	}
	token := <-sent
	w = newWorker()
	expire()
	process(true)
	if replay := <-sent; replay != token || calls.Load() != 1 {
		t.Fatal("repeated draft or billing", calls.Load())
	}
	if _, err = db.FinishDraft(ctx, tg, token, true); err != nil {
		t.Fatal(err)
	}
	if _, err = db.FinishDraft(ctx, tg, token, true); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("double write", err)
	}
	if homes, err := db.Shopping(ctx, f.ID); err != nil || len(homes[0].Items) != 3 {
		t.Fatal(homes, err)
	}
	accept(3, "Купить мёд")
	job := claim(false)
	if err = db.ReserveLocalCommand(ctx, tg, job.Message); err != nil {
		t.Fatal(err)
	}
	expire()
	process(false)
	if _, err = db.FinishDraft(ctx, tg, <-sent, false); err != nil {
		t.Fatal(err)
	}
	// Simulate a crash after a successful send and editor binding but
	// before acknowledgement of the inbox job.
	for len(links) > 0 {
		<-links
	}
	accept(4, "Купить сыр")
	job = claim(false)
	reply, err := db.StageReply(ctx, job.Link, &job, store.Draft{Shopping: &store.ShoppingDraft{Titles: []string{"сыр"}}}, store.Reply{Button: "Добавить", Editor: true, Text: "Сыр"})
	if err != nil || reply.Handle == "" || reply.Handle == reply.Token {
		t.Fatal(reply, err)
	}
	if err = w.deliver(ctx, &Message{Chat: Chat{ID: tg}}, reply); err != nil {
		t.Fatal(err)
	}
	original := <-links
	w = newWorker()
	expire()
	process(false)
	if replay := <-links; replay != original || !strings.HasSuffix(replay, "?draft="+reply.Handle) {
		t.Fatal("unstable editor", original, replay)
	}
	if _, err = db.Editor(ctx, tg, reply.Handle); err != nil {
		t.Fatal(err)
	}
	var latest int64
	if err = db.DB().QueryRow("SELECT preview_id FROM ai_drafts WHERE token=$1", reply.Token).Scan(&latest); err != nil || latest != seq.Load() {
		t.Fatal(latest, err)
	}
	accept(5, "Купить сыр")
	if err = db.UnlinkDictation(ctx, uid); err != nil {
		t.Fatal(err)
	}
	if _, err = db.ClaimMessage(ctx, w.botID, false); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal("unlinked", err)
	}
}
