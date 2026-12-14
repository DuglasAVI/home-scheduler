package telegram

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/DuglasAVI/home-scheduler/internal/store"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

type probeStore struct {
	fakeStore
	key string
	bot int64
}

func (p *probeStore) SetWorkerState(_ context.Context, k string, v int64) error {
	p.key = k
	p.bot = v
	return nil
}

func TestOwnerMiniApp(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("SCHEDULER_MONITOR_DIR", dir)
	if err := os.WriteFile(filepath.Join(dir, "owner"), []byte("42\n"), 0600); err != nil {
		t.Fatal(err)
	}
	sent := make(chan string, 8)
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/botfake/getMe":
			fmt.Fprint(w, `{"ok":true,"result":{"id":987,"username":"FamilyBot"}}`)
			return
		case "/botfake/setMyCommands":
		case "/botfake/sendMessage":
			var body struct {
				ChatID int64 `json:"chat_id"`
				Markup struct {
					Keys [][]struct {
						App struct{ URL string } `json:"web_app"`
					} `json:"inline_keyboard"`
				} `json:"reply_markup"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body.ChatID != 42 || len(body.Markup.Keys) != 1 || len(body.Markup.Keys[0]) != 1 {
				t.Error(body, err)
				return
			}
			sent <- body.Markup.Keys[0][0].App.URL
		default:
			t.Error(r.URL.Path)
		}
		fmt.Fprint(w, `{"ok":true,"result":true}`)
	}))
	defer api.Close()
	db := &probeStore{}
	worker := NewWorker(db, NewClient("fake", api.URL), "https://192.0.2.1/")
	ctx := context.Background()
	if err := worker.setupCommands(ctx); err != nil {
		t.Fatal(err)
	}
	for _, chat := range []Chat{{ID: 41, Type: "private"}, {ID: 42, Type: "group"}} {
		worker.handleUpdate(ctx, Update{Message: &Message{Text: "/miniapp", From: User{ID: chat.ID}, Chat: chat}})
	}
	if len(sent) != 0 || db.key != "" {
		t.Fatal("probe available outside owner's private chat")
	}
	worker.handleUpdate(ctx, Update{Message: &Message{Text: "/miniapp", From: User{ID: 42}, Chat: Chat{ID: 42, Type: "private"}}})
	if len(sent) != 1 || <-sent != "https://192.0.2.1/miniapp/" || db.key != store.ProbeKey(42) || db.bot != 987 {
		t.Fatal(db)
	}
}
