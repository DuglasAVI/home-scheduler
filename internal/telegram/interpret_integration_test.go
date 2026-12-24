//go:build integration

package telegram

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/ai"
	"github.com/DuglasAVI/home-scheduler/internal/store"
	"github.com/DuglasAVI/home-scheduler/internal/testdb"
)

func TestSchedulePipeline(t *testing.T) {
	ctx := context.Background()
	db, _ := testdb.New(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	var uid int64
	must(db.DB().QueryRow("INSERT INTO users(username,username_normalized,pass_hash) VALUES ('Schedule','schedule','n/a') RETURNING id").Scan(&uid))
	f, err := db.CreateFamily(ctx, uid, "PrivateFamily", "Europe/Moscow")
	must(err)
	const tg = 713951
	code, err := db.DictationCode(ctx, uid, f.ID)
	must(err)
	_, err = db.LinkDictation(ctx, tg, code)
	must(err)
	key := filepath.Join(t.TempDir(), "fake")
	must(os.WriteFile(key, []byte("fake"), 0600))
	var logs bytes.Buffer
	var speech, calls int
	transcript := "PrivateSpeech в субботу в 13-30"
	var responses []string
	const bad = `{"title":"RejectedSecret","entryDate":"2026-12-26","startTime":"26-05"}`
	const good = `{"title":"PrivateTitle","entryDate":"2026-12-26","startTime":"13-30"}`
	const unsure = `{"unclear":true}`
	aiClient := ai.Client{Folder: "fake", KeyFile: key, HTTP: &http.Client{Transport: localAI(func(req *http.Request) (*http.Response, error) {
		data, _ := io.ReadAll(req.Body)
		if req.URL.Host == "stt.api.cloud.yandex.net" {
			speech++
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(fmt.Sprintf(`{"result":%q}`, transcript)))}, nil
		}
		calls++
		if strings.Contains(string(data), "RejectedSecret") || strings.Contains(string(data), "PrivateFamily") {
			t.Fatal("data leaked to correction")
		}
		if calls == 2 && !strings.Contains(string(data), "Неверное время") {
			t.Fatal("missing failure reason")
		}
		if len(responses) == 0 {
			t.Fatal("unexpected LLM call")
		}
		response := responses[0]
		responses = responses[1:]
		if response == "transport" {
			return nil, errors.New("ProviderSecret")
		}
		body := fmt.Sprintf(`{"choices":[{"message":{"content":%q}}],"usage":{"prompt_tokens":50,"completion_tokens":11}}`, response)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}}
	type reply struct {
		Text   string
		Markup struct {
			Keys [][]struct {
				Data string `json:"callback_data"`
			} `json:"inline_keyboard"`
		} `json:"reply_markup"`
	}
	sent := make(chan reply, 8)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/botfake/getFile":
			fmt.Fprint(w, `{"ok":true,"result":{"file_path":"voice/a.oga"}}`)
		case "/file/botfake/voice/a.oga":
			fmt.Fprint(w, "OggSmock")
		case "/botfake/sendMessage":
			var s reply
			if err := json.NewDecoder(r.Body).Decode(&s); err != nil {
				t.Error(err)
			}
			sent <- s
			fmt.Fprint(w, `{"ok":true,"result":{"message_id":51}}`)
		default:
			t.Error("unexpected Telegram method")
		}
	}))
	defer srv.Close()
	w := NewWorker(db, NewClient("fake", srv.URL), "")
	w.botID = 155
	w.log = slog.New(slog.NewJSONHandler(&logs, nil))
	w.EnableDictation(db, aiClient)
	when := time.Date(2026, 12, 24, 14, 56, 9, 0, time.FixedZone("MSK", 10800))
	run := func(id int64, text string, voice bool, outputs ...string) reply {
		t.Helper()
		responses = outputs
		msg := Message{ID: id, Text: text, From: User{ID: tg}, Chat: Chat{ID: tg, Type: "private"}}
		if voice {
			msg.Voice = &Voice{FileID: "id", Duration: 12}
		}
		must(w.acceptUpdate(ctx, Update{UpdateID: id, Message: &msg}))
		job, e := db.ClaimMessage(ctx, w.botID, voice)
		must(e)
		job.Received = when
		must(w.processMessage(ctx, job))
		if !voice && len(sent) == 0 {
			job, e = db.ClaimMessage(ctx, w.botID, true)
			must(e)
			job.Received = when
			must(w.processMessage(ctx, job))
		}
		if len(sent) != 1 || len(responses) != 0 {
			t.Fatalf("id %d: unexpected delivery/call count %d/%d", id, len(sent), len(responses))
		}
		return <-sent
	}
	local := run(1, "забрать стулья из озона в городе в субботу в 13-30", false)
	if calls != 0 || !strings.Contains(local.Text, "суббота, 26.12.2026 в 13:30") || !strings.Contains(local.Text, "Правильно понял?") || len(local.Markup.Keys) == 0 {
		t.Fatal(local)
	}
	// Keep the other three real phrasing patterns on the free path, even
	// with no provider call available. Confirm each only after checking the preview.
	hour := run(9, "забрать стулья из озона в субботу в 13", false)
	allDay := run(10, "тест завтра", false)
	reminder := run(11, "напоминание забрать стулья из озона в субботу в 13.30", false)
	if calls != 0 || !strings.Contains(hour.Text, "26.12.2026 в 13:00") || !strings.Contains(allDay.Text, "25.12.2026 · весь день") || !strings.Contains(allDay.Text, "Без напоминания") || !strings.Contains(reminder.Text, "Напомнить в момент события") || !strings.Contains(reminder.Text, "26.12.2026 в 13:30") {
		t.Fatal(hour, allDay, reminder, calls)
	}
	march := run(12, "напомни 15 марта", false)
	if calls != 0 || !strings.Contains(march.Text, "📅 Напоминание") || !strings.Contains(march.Text, "15.03.2027 · весь день") || !strings.Contains(march.Text, "15.03.2027 в 09:00") {
		t.Fatal(march, calls)
	}
	var localCount int
	must(db.DB().QueryRow("SELECT count(*) FROM ai_usage WHERE telegram_id=$1 AND local_command", tg).Scan(&localCount))
	if localCount != 5 {
		t.Fatal(localCount)
	}
	corrected := run(2, "", true, bad, good)
	if calls != 2 || speech != 1 || !strings.Contains(corrected.Text, "PrivateTitle") || !strings.Contains(corrected.Text, "13:30") || len(corrected.Markup.Keys) == 0 {
		t.Fatal(corrected, calls, speech)
	}
	var num int
	var cost int64
	must(db.DB().QueryRow("SELECT count(*),sum(cost_micro) FROM ai_usage WHERE telegram_id=$1 AND NOT local_command AND completed", tg).Scan(&num, &cost))
	if num != 2 || cost != 162600+2*(5000+2200) {
		t.Fatal(num, cost)
	}
	must(db.DB().QueryRow("SELECT count(*) FROM entries WHERE family_id=$1", f.ID).Scan(&num))
	if num != 0 {
		t.Fatal("saved before confirmation")
	}
	for _, expected := range []struct {
		preview    reply
		day, clock string
		remind     bool
	}{
		{march, "2027-03-15", "", true},
		{local, "2026-12-26", "13:30", false},
		{hour, "2026-12-26", "13:00", false},
		{allDay, "2026-12-25", "", false},
		{reminder, "2026-12-26", "13:30", true},
		{corrected, "2026-12-26", "13:30", false},
	} {
		s := expected.preview
		if len(s.Markup.Keys) == 0 || len(s.Markup.Keys[0]) == 0 {
			t.Fatal("missing confirmation", s)
		}
		token := strings.TrimPrefix(s.Markup.Keys[0][0].Data, "note:save:")
		e, err := db.FinishDraft(ctx, tg, token, true)
		must(err)
		if e.EntryDate != expected.day || e.StartTime != expected.clock || (e.RemindMinutes != nil) != expected.remind || e.RemindMinutes != nil && *e.RemindMinutes != 0 {
			t.Fatal(e)
		}
		if _, err = db.FinishDraft(ctx, tg, token, true); !errors.Is(err, sql.ErrNoRows) {
			t.Fatal("not single use", err)
		}
	}
	question := run(3, "PrivateMessage в 13-30", false, unsure)
	if !strings.Contains(question.Text, "На какой день") || len(question.Markup.Keys) != 0 {
		t.Fatal(question)
	}
	down := run(4, "PrivateMessage", false, "transport")
	if !strings.Contains(down.Text, "недоступен") {
		t.Fatal(down)
	}
	limited := run(5, "PrivateMessage", false, bad)
	if calls != 5 || len(limited.Markup.Keys) != 0 || !strings.Contains(logs.String(), "quota") {
		t.Fatal("correction bypassed quota", calls, limited)
	}
	_, err = db.DB().Exec("UPDATE ai_usage SET created_at=now()-interval '2 minutes' WHERE telegram_id=$1", tg)
	must(err)
	invalid := run(6, "PrivateMessage", false, "not-json", bad)
	if calls != 7 || len(invalid.Markup.Keys) != 0 || !strings.Contains(invalid.Text, "Во сколько") {
		t.Fatal(invalid)
	}
	// Check deduplication before later calls exhaust the per-minute quota.
	if err = db.ReserveAI(ctx, tg, correctionID(6), 0); !errors.Is(err, store.ErrDuplicate) {
		t.Fatal("retry not protected", err)
	}
	transcript = "Завтра в 15:00 врач, напомни за 8 дней"
	localLimit := run(7, transcript, false)
	if calls != 7 || !strings.Contains(localLimit.Text, "7 дней") || len(localLimit.Markup.Keys) != 0 {
		t.Fatal("expected local reminder limit", localLimit, calls)
	}
	voiceLimit := run(8, "", true, good)
	if calls != 8 || speech != 2 || !strings.Contains(voiceLimit.Text, "7 дней") || len(voiceLimit.Markup.Keys) != 0 {
		t.Fatal("unexpected repeat for reminder limit", voiceLimit, calls, speech)
	}
	transcript = "Напомни 15 марта"
	marchVoice := run(13, "", true, `{"title":"Напоминание","entryDate":"2026-03-15"}`)
	if calls != 9 || speech != 3 || marchVoice.Text != march.Text || len(marchVoice.Markup.Keys) == 0 {
		t.Fatal(marchVoice, calls, speech)
	}
	token := strings.TrimPrefix(marchVoice.Markup.Keys[0][0].Data, "note:save:")
	entry, err := db.FinishDraft(ctx, tg, token, true)
	must(err)
	if entry.EntryDate != "2027-03-15" || entry.EndDate != entry.EntryDate || entry.RemindMinutes == nil || *entry.RemindMinutes != 0 {
		t.Fatal(entry)
	}
	withNote := run(14, "Создай карточку врач 15 марта в 14, в заметку добавь анализы 16 марта", false, `{"title":"Врач","entryDate":"2026-03-15","startTime":"14:00"}`)
	if calls != 10 || !strings.Contains(withNote.Text, "15.03.2027 в 14:00") || len(withNote.Markup.Keys) == 0 {
		t.Fatal(withNote, calls)
	}
	token = strings.TrimPrefix(withNote.Markup.Keys[0][0].Data, "note:save:")
	entry, err = db.FinishDraft(ctx, tg, token, true)
	must(err)
	if entry.EntryDate != "2027-03-15" || entry.EndDate != entry.EntryDate || entry.Notes != "анализы 16 марта" || entry.StartTime != "14:00" {
		t.Fatal(entry)
	}
	for _, secret := range []string{"RejectedSecret", "PrivateTitle", "PrivateMessage", "PrivateFamily", "PrivateSpeech", "ProviderSecret", "713951", "стуль"} {
		if strings.Contains(logs.String(), secret) {
			t.Error("private data in log", secret)
		}
	}
	for _, reason := range []string{"reminder_limit", "invalid_time", "invalid_json_or_schema", "model_unclear", "provider_error", `"correction":true`} {
		if !strings.Contains(logs.String(), reason) {
			t.Error("missing log code", reason)
		}
	}
	must(db.DB().QueryRow("SELECT count(*) FROM ai_drafts").Scan(&num))
	if num != 0 {
		t.Fatal("unexpected drafts")
	}
}
