//go:build integration

package httpapi

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/auth"
	"github.com/DuglasAVI/home-scheduler/internal/calendar"
	"github.com/DuglasAVI/home-scheduler/internal/testdb"
)

func TestOfflineReplay(t *testing.T) {
	db, _ := testdb.New(t)
	server := httptest.NewServer(New(auth.NewService(db), calendar.NewService(db), db, nil, false))
	defer server.Close()
	c := newTestClient(t, server.URL)
	user := registerUser(t, db, c, "OfflineReplay")
	f := createFamily(t, c, "Offline")
	base := "/api/families/" + id(f.ID)
	send := func(method, path, body string, key int, owner int64, want int) {
		t.Helper()
		req, err := http.NewRequest(method, server.URL+base+path, strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("X-Scheduler-User", id(owner))
		req.Header.Set("Idempotency-Key", fmt.Sprintf("00000000-0000-4000-8000-%012d", key))
		res, err := c.client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("%s %s: got %d, want %d", method, path, res.StatusCode, want)
		}
	}
	body := `{"title":"Local","entryDate":"2026-12-16","version":1}`
	send("POST", "/entries", body, 1, user.ID+1, 401)
	send("POST", "/entries", body, 1, user.ID, 201)
	send("POST", "/entries", body, 1, user.ID, 204)
	send("POST", "/entries", strings.Replace(body, "Local", "Other", 1), 1, user.ID, 409)
	var entry, home int64
	if err := db.DB().QueryRow("SELECT min(id) FROM entries WHERE family_id=$1 HAVING count(*)=1", f.ID).Scan(&entry); err != nil {
		t.Fatal(err)
	}
	path := "/entries/" + id(entry)
	send("PUT", path, body, 2, user.ID, 200)
	send("PUT", path, body, 2, user.ID, 204)
	send("PUT", path, body, 3, user.ID, 409)
	send("DELETE", path+"?version=2", "", 3, user.ID, 200)
	send("DELETE", path+"?version=2", "", 3, user.ID, 204)
	series := `{"title":"Weekly","entryDate":"2026-12-14","repeat":"weekly","weekdays":[1,3],"until":"2026-12-21","deletedOccurrences":["2026-12-16","2026-12-21"]}`
	// A bad second date rolls back both the series and the first trash item.
	send("POST", "/entries", strings.Replace(series, `"2026-12-21"]`, `"2026-12-20"]`, 1), 6, user.ID, 404)
	send("POST", "/entries", series, 6, user.ID, 201)
	send("POST", "/entries", series, 6, user.ID, 204)
	var list struct{ Entries []calendar.Entry }
	c.call("GET", base+"/entries?from=2026-12-14&to=2026-12-21", nil, &list, 200)
	if len(list.Entries) != 1 || list.Entries[0].EntryDate != "2026-12-14" || list.Entries[0].Version != 3 {
		t.Fatal("wrong series after replay", list)
	}
	seriesPath := "/entries/" + id(list.Entries[0].ID)
	var trash struct{ Entries []calendar.Entry }
	c.call("GET", base+"/search?trash=1&q=Weekly", nil, &trash, 200)
	if len(trash.Entries) != 2 {
		t.Fatal("wrong trash after replay", trash)
	}
	restored := trash.Entries[0]
	c.call("POST", base+"/entries/"+id(restored.ID)+"/restore", nil, nil, 200)
	send("DELETE", seriesPath+"?version=3&occurrence=", "", 7, user.ID, 200)
	var after struct{ Entries []calendar.Entry }
	c.call("GET", base+"/entries?from=2026-12-14&to=2026-12-21", nil, &after, 200)
	if len(after.Entries) != 1 || after.Entries[0].SeriesStart != "" || after.Entries[0].ID != restored.ID {
		t.Fatal("only the restored occurrence should remain", after)
	}
	if err := db.DB().QueryRow("SELECT id FROM homes WHERE family_id=$1", f.ID).Scan(&home); err != nil {
		t.Fatal(err)
	}
	path = "/homes/" + id(home) + "/items"
	for i := 0; i < 2; i++ {
		send("POST", path, `{"title":"Milk"}`, 4, user.ID, 204)
	}
	var item int64
	if err := db.DB().QueryRow("SELECT min(id) FROM shopping_items WHERE home_id=$1 HAVING count(*)=1", home).Scan(&item); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		send("DELETE", path+"/"+id(item)+"/1", "", 5, user.ID, 204)
	}
	completion := func(at time.Time) string {
		return fmt.Sprintf(`{"title":"Milk","version":3,"boughtAt":"%s"}`, at.UTC().Format(time.RFC3339))
	}
	expired := completion(time.Now().Add(-90 * 24 * time.Hour))
	recent := completion(time.Now().Add(-time.Hour))
	send("PUT", path+"/"+id(item), `{"title":"Milk","version":2}`, 8, user.ID, 204)
	send("POST", path, expired, 12, user.ID, 400)
	send("PUT", path+"/"+id(item), expired, 9, user.ID, 400)
	var active bool
	if err := db.DB().QueryRow("SELECT bought_at IS NULL AND version=3 FROM shopping_items WHERE id=$1", item).Scan(&active); err != nil || !active {
		t.Fatal("expired timestamp lost active purchase", active, err)
	}
	for i := 0; i < 2; i++ {
		send("PUT", path+"/"+id(item), `{"title":"Milk","version":2}`, 8, user.ID, 204)
		send("PUT", path+"/"+id(item), recent, 9, user.ID, 204)
	}
	var version int
	if err := db.DB().QueryRow("SELECT version FROM shopping_items WHERE id=$1 AND bought_by=$2 AND bought_at IS NOT NULL", item, user.ID).Scan(&version); err != nil || version != 4 {
		t.Fatal("duplicate completion", version, err)
	}
	send("POST", path, `{"title":"Discard me"}`, 10, user.ID, 204)
	if err := db.DB().QueryRow("SELECT id FROM shopping_items WHERE home_id=$1 AND title='Discard me'", home).Scan(&item); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		send("DELETE", path+"/"+id(item)+"/1/discard", "", 11, user.ID, 204)
	}
}

func TestSessionDatabaseFailureDoesNotSignOut(t *testing.T) {
	db, _ := testdb.New(t)
	server := httptest.NewServer(New(auth.NewService(db), calendar.NewService(db), db, nil, false))
	defer server.Close()
	c := newTestClient(t, server.URL)
	registerUser(t, db, c, "SessionStorageFailure")
	c.call("GET", "/api/me", nil, nil, 200)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	c.call("GET", "/api/me", nil, nil, 500)
	c.call("GET", "/api/families", nil, nil, 500)
}
