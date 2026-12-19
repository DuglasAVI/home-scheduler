//go:build integration

package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/auth"
	"github.com/DuglasAVI/home-scheduler/internal/calendar"
	"github.com/DuglasAVI/home-scheduler/internal/store"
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

func seedInvite(t *testing.T, db *store.Postgres) string {
	t.Helper()
	code := strings.Repeat("a", 32)
	if _, err := db.DB().Exec("INSERT INTO service_invites(token_hash) VALUES ($1)", auth.TokenHash(code)); err != nil {
		t.Fatal(err)
	}
	return code
}

func registerUser(t *testing.T, db *store.Postgres, client *testClient, username string) auth.User {
	t.Helper()
	var result struct {
		User auth.User `json:"user"`
	}
	client.call(http.MethodPost, "/api/register", map[string]string{"code": seedInvite(t, db), "username": username, "password": "password123"}, &result, http.StatusCreated)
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
	registerUser(t, database, anya, "Аня")
	family := createFamily(t, anya, "Семья")
	registerUser(t, database, boris, "Борис")

	anya.call(http.MethodGet, "/api/families/"+id(family.ID)+"/entries?from=2026-12-14&to=2026-12-20", nil, nil, http.StatusOK)
	boris.call(http.MethodGet, "/api/families/"+id(family.ID)+"/entries?from=2026-12-14&to=2026-12-20", nil, nil, http.StatusNotFound)
	var invite map[string]string
	anya.call(http.MethodPost, "/api/families/"+id(family.ID)+"/invites", map[string]any{}, &invite, http.StatusCreated)
	boris.call(http.MethodPost, "/api/families/join", map[string]string{"code": invite["code"]}, nil, http.StatusOK)

	input := calendar.EntryInput{Title: "Купить молоко", EntryDate: "2026-12-14", StartTime: "18:00", Kind: "task", Color: "#fffcc4"}
	var created struct {
		Entry calendar.Entry `json:"entry"`
	}
	anya.call(http.MethodPost, "/api/families/"+id(family.ID)+"/entries", input, &created, http.StatusCreated)
	if created.Entry.StartTime != "18:00" {
		t.Fatalf("time after creation: %q", created.Entry.StartTime)
	}
	input.Title = "Купить молоко и хлеб"
	input.Version = created.Entry.Version
	var updated struct {
		Entry calendar.Entry `json:"entry"`
	}
	boris.call(http.MethodPut, "/api/families/"+id(family.ID)+"/entries/"+id(created.Entry.ID), input, &updated, http.StatusOK)
	if updated.Entry.CreatedBy != "Аня" || updated.Entry.UpdatedBy != "Борис" || updated.Entry.Version != 2 || updated.Entry.StartTime != "18:00" {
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
	account := registerUser(t, database, user, "Телеграм")
	family := createFamily(t, user, "Публикации")
	// Choose a future Monday so the database's real now() is never ahead of the test clock.
	monday := time.Now().UTC().AddDate(0, 0, 7)
	monday = monday.AddDate(0, 0, int(time.Monday)-int(monday.Weekday()))
	entry := calendar.EntryInput{Title: "Дело из Телеграма", EntryDate: monday.Format("2006-01-02"), Kind: "task", Color: "#aadcff"}
	user.call(http.MethodPost, "/api/families/"+id(family.ID)+"/entries", entry, nil, http.StatusCreated)
	personal, err := database.CreateMemberCalendar(context.Background(), family.ID, account.ID, "Работа", "#aadcff")
	if err != nil {
		t.Fatal(err)
	}
	entry.CalendarID = personal.ID
	entry.Title = "Встреча в офисе"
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
	worker.SetNow(func() time.Time { return time.Date(monday.Year(), monday.Month(), monday.Day(), 10, 0, 0, 0, time.UTC) })
	worker.RunOnce(context.Background())
	worker.RunOnce(context.Background())
	if sent != 2 {
		t.Fatalf("expected daily and weekly messages once, got %d", sent)
	}
	var status, payload string
	if err := database.DB().QueryRow(`SELECT status, payload FROM publications WHERE kind='daily'`).Scan(&status, &payload); err != nil {
		t.Fatal(err)
	}
	if status != "sent" || !strings.Contains(payload, "Дело из Телеграма") || strings.Contains(payload, "Встреча в офисе") {
		t.Fatalf("unexpected publication %s: %s", status, payload)
	}
}

func id(value int64) string {
	return strconv.FormatInt(value, 10)
}

func TestMultipartPublicationResume(t *testing.T) {
	db, _ := testdb.New(t)
	ctx := context.Background()
	user, _, err := auth.NewService(db).Register(ctx, "multipart", "password123", seedInvite(t, db))
	if err != nil {
		t.Fatal(err)
	}
	family, err := db.CreateFamily(ctx, user.ID, "Parts", "UTC")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Add(24 * time.Hour)
	date := now.Format(time.DateOnly)
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.DB().Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`INSERT INTO telegram_chats(family_id,chat_id,daily_enabled,daily_time,timezone)
		VALUES ($1,101,true,'00:00','UTC'),($1,102,true,'00:00','UTC')`, family.ID)
	exec(`INSERT INTO entries(family_id,created_by,updated_by,title,entry_date,end_date)
		SELECT $1,$2,$2,n::text || repeat('я',150),$3,$3 FROM generate_series(1,50) n`, family.ID, user.ID, date)
	received := map[int64][]string{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var m struct {
			Chat int64  `json:"chat_id"`
			Text string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&m); err != nil {
			t.Error(err)
			return
		}
		received[m.Chat] = append(received[m.Chat], m.Text)
		n := len(received[m.Chat])
		if n == 2 {
			w.WriteHeader(429)
			_, _ = w.Write([]byte(`{"ok":false,"error_code":429,"parameters":{"retry_after":90}}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": map[string]int{"message_id": n}})
	}))
	defer server.Close()
	run := func() {
		worker := telegram.NewWorker(db, telegram.NewClient("test-token", server.URL), "")
		worker.SetNow(func() time.Time { return now })
		worker.RunOnce(ctx)
	}
	check := func(chat int64, status, ids string) string {
		t.Helper()
		var state, payload, messages string
		err := db.DB().QueryRow(`SELECT p.status,p.payload,p.message_ids::text FROM publications p
			JOIN telegram_chats c ON c.id=p.telegram_chat_id WHERE c.chat_id=$1 AND p.local_date=$2`, chat, date).Scan(&state, &payload, &messages)
		if err != nil || state != status || messages != ids {
			t.Fatalf("chat %d: status=%q ids=%q error=%v", chat, state, messages, err)
		}
		return payload
	}
	run()
	parts := telegram.SplitMessage(check(101, "pending", "[1]"), 3500)
	check(102, "pending", "[1]")
	if len(parts) != 3 {
		t.Fatal("expected 3 parts", len(parts))
	}
	// Recover a stale claim after a restart. No progress is held in memory.
	exec(`UPDATE publications SET status='sending', updated_at=now()-interval '3 minutes'
		WHERE telegram_chat_id=(SELECT id FROM telegram_chats WHERE chat_id=101)`)
	run()
	check(101, "sent", "[1, 3, 4]")
	if !slices.Equal(received[101], []string{parts[0], parts[1], parts[1], parts[2]}) {
		t.Error("did not resume at the failed part")
	}
	// If the delivered prefix changed, continuing by index would lose or repeat entries.
	exec(`UPDATE entries SET title='Изменено' WHERE id=(SELECT min(id) FROM entries WHERE family_id=$1)`, family.ID)
	exec(`UPDATE publications SET next_attempt_at=now() WHERE telegram_chat_id=(SELECT id FROM telegram_chats WHERE chat_id=102)`)
	run()
	check(102, "failed", "[1]")
	if len(received[102]) != 2 || len(received[101]) != 4 {
		t.Fatal("unexpected additional sends")
	}
}

func TestTelegramRetryAndRecovery(t *testing.T) {
	db, _ := testdb.New(t)
	ctx := context.Background()
	user, _, err := auth.NewService(db).Register(ctx, "queueuser", "password123", seedInvite(t, db))
	if err != nil {
		t.Fatal(err)
	}
	family, err := db.CreateFamily(ctx, user.ID, "Queue", "Europe/Moscow")
	if err != nil {
		t.Fatal(err)
	}
	var chat int64
	if err := db.DB().QueryRow(`INSERT INTO telegram_chats(family_id,chat_id,daily_enabled) VALUES ($1,123456,true) RETURNING id`, family.ID).Scan(&chat); err != nil {
		t.Fatal(err)
	}
	if _, err := db.CreatePublication(ctx, chat, "daily", "2026-12-15"); err != nil {
		t.Fatal(err)
	}
	jobs, err := db.DuePublications(ctx, time.Now().Add(time.Second))
	if err != nil || len(jobs) != 1 {
		t.Fatalf("jobs: %v %v", jobs, err)
	}
	job := jobs[0]
	if _, err := db.DB().Exec("UPDATE telegram_chats SET include_personal=true WHERE id=$1", chat); err != nil {
		t.Fatal(err)
	}
	if claimed, err := db.ClaimPublication(ctx, job); err != nil || claimed {
		t.Fatalf("claimed with stale visibility: %v %v", claimed, err)
	}
	if _, err := db.DB().Exec("UPDATE telegram_chats SET include_personal=false WHERE id=$1", chat); err != nil {
		t.Fatal(err)
	}
	for _, want := range []bool{true, false} {
		if got, err := db.ClaimPublication(ctx, job); err != nil || got != want {
			t.Fatalf("claim: %v %v", got, err)
		}
	}
	if err := db.MarkPublicationFailed(ctx, job, "retry", time.Minute, false); err != nil {
		t.Fatal(err)
	}
	var seconds float64
	if err := db.DB().QueryRow("SELECT extract(epoch from next_attempt_at-updated_at) FROM publications WHERE id=$1", job.ID).Scan(&seconds); err != nil || seconds != 60 {
		t.Fatalf("retry: %v seconds, %v", seconds, err)
	}
	for _, attempts := range []int{1, 5} {
		if _, err := db.DB().Exec("UPDATE publications SET attempts=$2,status='sending',updated_at=now()-interval '3 minutes' WHERE id=$1", job.ID, attempts); err != nil {
			t.Fatal(err)
		}
		if err := db.ResetStaleSending(ctx); err != nil {
			t.Fatal(err)
		}
		var status string
		want := "pending"
		if attempts == 5 {
			want = "failed"
		}
		if err := db.DB().QueryRow("SELECT status FROM publications WHERE id=$1", job.ID).Scan(&status); err != nil || status != want {
			t.Fatalf("recovered: %v %v", status, err)
		}
	}
}

func TestSharedMemberCalendarsAndRanges(t *testing.T) {
	db, _ := testdb.New(t)
	server := httptest.NewServer(New(auth.NewService(db), calendar.NewService(db), db, nil, false))
	defer server.Close()
	a, b := newTestClient(t, server.URL), newTestClient(t, server.URL)
	owner := registerUser(t, db, a, "Катя")
	registerUser(t, db, b, "Саша")
	family := createFamily(t, a, "Дом")
	other := createFamily(t, b, "Другая")
	base := "/api/families/" + id(family.ID)
	var created struct{ Calendar calendar.MemberCalendar }
	for _, name := range []string{"Работа", "Учёба"} {
		a.call("POST", base+"/calendars", map[string]string{"name": name, "color": "#d8edc2"}, &created, 201)
		if created.Calendar.OwnerID != owner.ID || created.Calendar.Owner != "Катя" {
			t.Fatal(created)
		}
	}
	b.call("GET", base+"/calendars", nil, nil, 404)
	var invite map[string]string
	a.call("POST", base+"/invites", map[string]any{}, &invite, 201)
	b.call("POST", "/api/families/join", map[string]string{"code": invite["code"]}, nil, 200)
	var list struct{ Calendars []calendar.MemberCalendar }
	b.call("GET", base+"/calendars", nil, &list, 200)
	if len(list.Calendars) != 2 {
		t.Fatal(list)
	}
	input := calendar.EntryInput{Title: "Гости", EntryDate: "2026-12-30", EndDate: "2027-01-03", CalendarID: created.Calendar.ID}
	b.call("POST", "/api/families/"+id(other.ID)+"/entries", input, nil, 404)
	var result struct{ Entry calendar.Entry }
	b.call("POST", base+"/entries", input, &result, 201)
	if family.Color != "#fffcc4" || result.Entry.Color != "#d8edc2" {
		t.Fatalf("colors %q, %q", family.Color, result.Entry.Color)
	}
	colorPath := base + "/calendars/" + id(created.Calendar.ID)
	b.call("PATCH", colorPath, map[string]string{"color": "#ffcedb"}, nil, 404)
	a.call("PATCH", colorPath, map[string]string{"color": "invalid"}, nil, 400)
	a.call("PATCH", colorPath, map[string]string{"color": "#ffcedb"}, nil, 200)
	b.call("PATCH", colorPath, map[string]string{"name": "Чужой"}, nil, 404)
	for _, bad := range []string{"", "  ", strings.Repeat("я", 61), "Работа", "работа"} {
		a.call("PATCH", colorPath, map[string]string{"name": bad, "color": "#fffcc4"}, nil, 400)
	}
	a.call("PATCH", colorPath, map[string]string{"name": "  Проекты  "}, nil, 200)
	b.call("GET", base+"/calendars", nil, &list, 200)
	var renamed calendar.MemberCalendar
	for _, c := range list.Calendars {
		if c.ID == input.CalendarID {
			renamed = c
		}
	}
	if renamed.Name != "Проекты" || renamed.Color != "#ffcedb" || renamed.State != "active" {
		t.Fatal(renamed)
	}
	a.call("PATCH", colorPath, map[string]string{"state": "archived"}, nil, 200)
	a.call("PATCH", colorPath, map[string]string{"state": "active"}, nil, 200)
	a.call("PATCH", base, map[string]string{"name": family.Name, "timezone": family.Timezone, "background": family.Background, "color": "#d9d1ef"}, nil, 200)
	for _, day := range []string{"2026-12-30", "2027-01-01", "2027-01-03", "2027-01-04"} {
		var got struct{ Entries []calendar.Entry }
		a.call("GET", base+"/entries?from="+day+"&to="+day, nil, &got, 200)
		if day > "2027-01-03" {
			if len(got.Entries) != 0 {
				t.Fatal(got)
			}
			continue
		}
		if len(got.Entries) != 1 || got.Entries[0].Color != "#ffcedb" || got.Entries[0].Version != 1 || got.Entries[0].CreatedBy != "Саша" || got.Entries[0].CalendarID != input.CalendarID || got.Entries[0].EndDate != input.EndDate {
			t.Fatal(got)
		}
	}
	input.Version = 1
	input.EndDate = "2026-12-29"
	path := base + "/entries/" + id(result.Entry.ID)
	a.call("PUT", path, input, nil, 400)
	input.EndDate = input.EntryDate
	input.CalendarID = 0
	a.call("PUT", path, input, &result, 200)
	if result.Entry.Color != "#d9d1ef" || result.Entry.CalendarID != 0 || result.Entry.CreatedBy != "Саша" || result.Entry.UpdatedBy != "Катя" || result.Entry.EndDate != input.EntryDate {
		t.Fatal(result)
	}
}

func TestTelegramBindingIsolation(t *testing.T) {
	db, _ := testdb.New(t)
	ctx := context.Background()
	user, _, err := auth.NewService(db).Register(ctx, "chatowner", "password123", seedInvite(t, db))
	if err != nil {
		t.Fatal(err)
	}
	family := func(name string) calendar.Family {
		f, err := db.CreateFamily(ctx, user.ID, name, "Asia/Tokyo")
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	a, b := family("Дом"), family("Дача")
	code := func(f calendar.Family) string {
		c, err := db.CreateTelegramConnectCode(ctx, f.ID, user.ID)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	if err := db.ConnectTelegramChat(ctx, code(a), -811, "A"); err != nil {
		t.Fatal(err)
	}
	if err := db.ConnectTelegramChat(ctx, code(b), -812, "B"); err != nil {
		t.Fatal(err)
	}
	if err := db.ConnectTelegramChat(ctx, code(b), -811, "B"); err != calendar.ErrConflict {
		t.Fatal(err)
	}
	original, err := db.TelegramBinding(ctx, -811)
	if err != nil || original.FamilyID != a.ID || original.Timezone != "Asia/Tokyo" {
		t.Fatal(original, err)
	}
	if err := db.DisconnectTelegramChat(ctx, -811, original.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.ConnectTelegramChat(ctx, code(b), -811, "B"); err != nil {
		t.Fatal(err)
	}
	if err := db.DisconnectTelegramChat(ctx, -811, original.ID); err != calendar.ErrNotFound {
		t.Fatal(err)
	}
	for _, chatID := range []int64{-811, -812} {
		chat, err := db.TelegramBinding(ctx, chatID)
		if err != nil || chat.FamilyID != b.ID || chat.DailyEnabled || chat.IncludePersonal {
			t.Fatal(chat, err)
		}
	}
}

func TestReminderSeriesAndMembership(t *testing.T) {
	database, _ := testdb.New(t)
	server := httptest.NewServer(New(auth.NewService(database), calendar.NewService(database), database, nil, false))
	defer server.Close()
	owner := newTestClient(t, server.URL)
	account := registerUser(t, database, owner, "OwnerTest")
	family := createFamily(t, owner, "Home")
	root := "/api/families/" + id(family.ID)
	other := newTestClient(t, server.URL)
	member := registerUser(t, database, other, "GuestTest")
	var invite map[string]string
	owner.call("POST", root+"/invites", map[string]any{}, &invite, 201)
	other.call("POST", "/api/families/join", map[string]string{"code": invite["code"]}, nil, 200)
	other.call("PATCH", root+"/members/"+id(account.ID), map[string]string{"role": "remove"}, nil, 404)
	owner.call("PATCH", root+"/members/"+id(member.ID), map[string]string{"role": "remove"}, nil, 200)
	other.call("GET", root+"/members", nil, nil, 404)

	m := 30
	input := calendar.EntryInput{Title: "Visit", EntryDate: "2030-01-01", StartTime: "12:30", Schedule: calendar.Schedule{Repeat: "daily", Until: "2030-01-03", RemindMinutes: &m}}
	var result struct{ Entry calendar.Entry }
	owner.call("POST", root+"/entries", input, &result, 201)
	path := root + "/entries/" + id(result.Entry.ID)
	input.Version = result.Entry.Version
	input.Occurrence = "2030-01-02"
	input.EntryDate = "2030-01-04"
	input.Repeat = "none"
	input.Until = ""
	input.RemindMinutes = nil
	owner.call("PUT", path, input, &result, 200)
	var list struct{ Entries []calendar.Entry }
	owner.call("GET", root+"/entries?from=2030-01-01&to=2030-01-07", nil, &list, 200)
	if len(list.Entries) != 3 || list.Entries[1].EntryDate != "2030-01-03" || list.Entries[2].RemindMinutes != nil {
		t.Fatal(list)
	}
	path = root + "/entries/" + id(result.Entry.ID)
	owner.call("DELETE", path+"?version="+id(int64(result.Entry.Version)), nil, nil, 200)
	owner.call("GET", root+"/search?trash=1&q=visit", nil, &list, 200)
	if len(list.Entries) != 1 {
		t.Fatal(list)
	}
	owner.call("POST", path+"/restore", map[string]any{}, nil, 200)

	ctx := context.Background()
	code, err := database.CreateTelegramConnectCode(ctx, family.ID, account.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = database.ConnectTelegramChat(ctx, code, -100999, "Test"); err != nil {
		t.Fatal(err)
	}
	chats, err := database.TelegramSettings(ctx, family.ID)
	if err != nil || len(chats) != 1 {
		t.Fatal(err)
	}
	c := chats[0]
	c.DailyEnabled = false
	c.WeeklyEnabled = false
	c.IncludePersonal = false
	if err = database.UpdateTelegramSettings(ctx, family.ID, c); err != nil {
		t.Fatal(err)
	}
	personal, err := database.CreateMemberCalendar(ctx, family.ID, account.ID, "Personal", "#aadcff")
	if err != nil {
		t.Fatal(err)
	}
	owner.call("POST", root+"/entries", calendar.EntryInput{Title: "Private", CalendarID: personal.ID, EntryDate: "2030-01-01", Schedule: calendar.Schedule{RemindMinutes: new(int)}}, nil, 201)
	sent := 0
	mock := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {

		var msg struct {
			Chat int64  `json:"chat_id"`
			Text string `json:"text"`
		}
		if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
			t.Error(err)
		}
		if msg.Chat == -100999 {
			if !strings.Contains(msg.Text, "Visit") {
				t.Errorf("unexpected reminder %q", msg.Text)
			}
			sent++
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": map[string]any{"message_id": sent}})
	}))
	defer mock.Close()
	worker := telegram.NewWorker(database, telegram.NewClient("test-token", mock.URL), "")
	now := time.Date(2030, 1, 1, 6, 0, 0, 0, time.UTC)
	worker.SetNow(func() time.Time { return now })
	worker.RunOnce(ctx)
	if sent != 0 {
		t.Fatal("personal reminder leaked")
	}
	for day, want := range []int{1, 1, 2, 2} {
		now = time.Date(2030, 1, day+1, 9, 0, 0, 0, time.UTC)
		worker.RunOnce(ctx)
		worker.RunOnce(ctx)
		if sent != want {
			t.Fatalf("day %d got %d messages, want %d", day+1, sent, want)
		}
	}
	other.call("POST", "/api/login", map[string]string{"username": "OwnerTest", "password": "password123"}, nil, 200)
	owner.call("POST", "/api/password", map[string]string{"current": "password123", "next": "replacement123"}, nil, 200)
	other.call("GET", root+"/members", nil, nil, 401)
	owner.call("GET", root+"/members", nil, nil, 200)
	for i := 0; i < 6; i++ {
		other.call("POST", "/api/login", map[string]string{"username": "OwnerTest", "password": "password123"}, nil, 401)
	}
	other.call("POST", "/api/login", map[string]string{"username": "OwnerTest", "password": "password123"}, nil, 429)
}

func TestServiceInvites(t *testing.T) {
	db, _ := testdb.New(t)
	svc := auth.NewService(db)
	server := httptest.NewServer(New(svc, calendar.NewService(db), db, nil, false))
	defer server.Close()
	guest := newTestClient(t, server.URL)
	owner := newTestClient(t, server.URL)
	input := map[string]string{"username": "Owner", "password": "password123"}
	guest.call("POST", "/api/service-invites", map[string]string{}, nil, 401)
	guest.call("POST", "/api/register", input, nil, 400)
	registerUser(t, db, owner, "Owner")
	family := createFamily(t, owner, "Private")
	var invite struct{ Code string }
	owner.call("POST", "/api/families/"+strconv.FormatInt(family.ID, 10)+"/invites", map[string]string{}, &invite, 201)
	input["code"] = invite.Code
	guest.call("POST", "/api/register", input, nil, 400)
	owner.call("POST", "/api/service-invites", map[string]string{}, &invite, 201)
	input["code"] = invite.Code
	guest.call("POST", "/api/register", input, nil, 409)
	input["username"] = "Guest"
	guest.call("POST", "/api/register", input, nil, 201)
	input["username"] = "Again"
	guest.call("POST", "/api/register", input, nil, 400)
	var list struct{ Families []calendar.Family }
	guest.call("GET", "/api/families", nil, &list, 200)
	if len(list.Families) != 0 {
		t.Fatal("unexpected family access")
	}
	guest.call("POST", "/api/service-invites", map[string]string{}, &invite, 201)
	if _, err := db.DB().Exec("UPDATE service_invites SET expires_at=now()"); err != nil {
		t.Fatal(err)
	}
	input["code"] = invite.Code
	guest.call("POST", "/api/register", input, nil, 400)
	guest.call("POST", "/api/service-invites", map[string]string{}, &invite, 201)
	results := make(chan error, 2)
	for _, name := range []string{"RaceA", "RaceB"} {
		go func(name string) {
			_, _, err := svc.Register(context.Background(), name, "password123", invite.Code)
			results <- err
		}(name)
	}
	a, b := <-results, <-results
	if !(a == nil && b == auth.ErrInvite || b == nil && a == auth.ErrInvite) {
		t.Fatalf("race: %v %v", a, b)
	}
}
