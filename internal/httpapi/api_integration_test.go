//go:build integration

package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/auth"
	"github.com/DuglasAVI/home-scheduler/internal/calendar"
	"github.com/DuglasAVI/home-scheduler/internal/telegram"
	"github.com/DuglasAVI/home-scheduler/internal/testdb"
)

type testClient struct {
	t      *testing.T
	client *http.Client
	base   string
}

func newTestClient(t *testing.T, base string) *testClient {
	jar, _ := cookiejar.New(nil)
	return &testClient{t: t, client: &http.Client{Jar: jar}, base: base}
}

func (c *testClient) call(method, path string, body any, target any, expected int) {
	c.t.Helper()
	var reader *bytes.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		reader = bytes.NewReader(data)
	} else {
		reader = bytes.NewReader(nil)
	}
	req, _ := http.NewRequest(method, c.base+path, reader)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.client.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != expected {
		var errorBody map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&errorBody)
		c.t.Fatalf("%s %s: expected %d, got %d: %#v", method, path, expected, resp.StatusCode, errorBody)
	}
	if target != nil {
		if err := json.NewDecoder(resp.Body).Decode(target); err != nil {
			c.t.Fatal(err)
		}
	}
}

func registerUser(t *testing.T, client *testClient, username string) auth.User {
	t.Helper()
	var result struct {
		User auth.User `json:"user"`
	}
	client.call(http.MethodPost, "/api/register", map[string]string{"username": username, "password": "password123"}, &result, http.StatusCreated)
	return result.User
}

func createFamily(t *testing.T, client *testClient, name string) calendar.Family {
	t.Helper()
	var result struct {
		Family calendar.Family `json:"family"`
	}
	client.call(http.MethodPost, "/api/families", map[string]string{"name": name, "timezone": "Europe/Moscow"}, &result, http.StatusCreated)
	return result.Family
}

func TestFamilyEntriesHistoryAndConflicts(t *testing.T) {
	database, _ := testdb.New(t)
	server := httptest.NewServer(New(auth.NewService(database), calendar.NewService(database), database, nil, false))
	defer server.Close()
	anya := newTestClient(t, server.URL)
	boris := newTestClient(t, server.URL)
	registerUser(t, anya, "Аня")
	family := createFamily(t, anya, "Семья")
	registerUser(t, boris, "Борис")

	anya.call(http.MethodGet, "/api/families/"+id(family.ID)+"/entries?from=2026-12-14&to=2026-12-20", nil, nil, http.StatusOK)
	boris.call(http.MethodGet, "/api/families/"+id(family.ID)+"/entries?from=2026-12-14&to=2026-12-20", nil, nil, http.StatusNotFound)
	var invite map[string]string
	anya.call(http.MethodPost, "/api/families/"+id(family.ID)+"/invites", map[string]any{}, &invite, http.StatusCreated)
	boris.call(http.MethodPost, "/api/families/join", map[string]string{"code": invite["code"]}, nil, http.StatusOK)

	input := calendar.EntryInput{Title: "Купить молоко", EntryDate: "2026-12-14", StartTime: "18:00", Kind: "task", Status: "open", Color: "#fffcc4"}
	var created struct {
		Entry calendar.Entry `json:"entry"`
	}
	anya.call(http.MethodPost, "/api/families/"+id(family.ID)+"/entries", input, &created, http.StatusCreated)
	input.Title = "Купить молоко и хлеб"
	input.Status = "done"
	input.Version = created.Entry.Version
	var updated struct {
		Entry calendar.Entry `json:"entry"`
	}
	boris.call(http.MethodPut, "/api/families/"+id(family.ID)+"/entries/"+id(created.Entry.ID), input, &updated, http.StatusOK)
	if updated.Entry.UpdatedBy != "Борис" || updated.Entry.Version != 2 {
		t.Fatalf("unexpected update: %#v", updated.Entry)
	}
	boris.call(http.MethodPut, "/api/families/"+id(family.ID)+"/entries/"+id(created.Entry.ID), input, nil, http.StatusConflict)
	var history struct {
		Revisions []calendar.Revision `json:"revisions"`
	}
	anya.call(http.MethodGet, "/api/families/"+id(family.ID)+"/entries/"+id(created.Entry.ID)+"/history", nil, &history, http.StatusOK)
	if len(history.Revisions) != 2 || history.Revisions[0].Actor != "Борис" {
		t.Fatalf("unexpected history: %#v", history.Revisions)
	}
	boris.call(http.MethodDelete, "/api/families/"+id(family.ID)+"/entries/"+id(created.Entry.ID)+"?version=2", nil, nil, http.StatusOK)
	var listed struct {
		Entries []calendar.Entry `json:"entries"`
	}
	anya.call(http.MethodGet, "/api/families/"+id(family.ID)+"/entries?from=2026-12-14&to=2026-12-20", nil, &listed, http.StatusOK)
	if len(listed.Entries) != 0 {
		t.Fatal("deleted entry is still listed")
	}
	var hash string
	if err := database.DB().QueryRow(`SELECT pass_hash FROM users WHERE username='Аня'`).Scan(&hash); err != nil || !strings.HasPrefix(hash, "$argon2id$") {
		t.Fatalf("password is not Argon2id hashed: %q, %v", hash, err)
	}
}

func TestTelegramScheduledPublication(t *testing.T) {
	database, _ := testdb.New(t)
	server := httptest.NewServer(New(auth.NewService(database), calendar.NewService(database), database, nil, false))
	defer server.Close()
	user := newTestClient(t, server.URL)
	account := registerUser(t, user, "Телеграм")
	family := createFamily(t, user, "Публикации")
	entry := calendar.EntryInput{Title: "Дело из Телеграма", EntryDate: "2026-12-14", Kind: "task", Status: "open", Color: "#aadcff"}
	user.call(http.MethodPost, "/api/families/"+id(family.ID)+"/entries", entry, nil, http.StatusCreated)
	code, err := database.CreateTelegramConnectCode(context.Background(), family.ID, account.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := database.ConnectTelegramChat(context.Background(), code, -100123, "Семейный чат"); err != nil {
		t.Fatal(err)
	}
	chats, _ := database.TelegramSettings(context.Background(), family.ID)
	if len(chats) != 1 {
		t.Fatalf("chat not connected: %#v", chats)
	}
	settings := chats[0]
	settings.DailyEnabled = true
	settings.DailyTime = "08:00"
	settings.WeeklyEnabled = true
	settings.WeeklyTime = "09:00"
	settings.SkipEmpty = false
	if err := database.UpdateTelegramSettings(context.Background(), family.ID, settings); err != nil {
		t.Fatal(err)
	}

	sent := 0
	telegramServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent++
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": map[string]any{"message_id": sent, "chat": map[string]any{"id": -100123}}})
	}))
	defer telegramServer.Close()
	worker := telegram.NewWorker(database, telegram.NewClient("test-token", telegramServer.URL), "https://192.0.2.1")
	worker.SetNow(func() time.Time { return time.Date(2026, 12, 14, 10, 0, 0, 0, time.FixedZone("MSK", 3*3600)) })
	worker.RunOnce(context.Background())
	worker.RunOnce(context.Background())
	if sent != 2 {
		t.Fatalf("expected daily and weekly messages once, got %d", sent)
	}
	var status, payload string
	if err := database.DB().QueryRow(`SELECT status, payload FROM publications WHERE kind='daily'`).Scan(&status, &payload); err != nil {
		t.Fatal(err)
	}
	if status != "sent" || !strings.Contains(payload, "Дело из Телеграма") {
		t.Fatalf("unexpected publication %s: %s", status, payload)
	}
}

func id(value int64) string {
	return strconv.FormatInt(value, 10)
}
