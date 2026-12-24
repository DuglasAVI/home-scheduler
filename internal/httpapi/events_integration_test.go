//go:build integration

package httpapi

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	scheduler "github.com/DuglasAVI/home-scheduler"
	"github.com/DuglasAVI/home-scheduler/internal/auth"
	"github.com/DuglasAVI/home-scheduler/internal/calendar"
	"github.com/DuglasAVI/home-scheduler/internal/store"
	"github.com/DuglasAVI/home-scheduler/internal/testdb"
)

func TestStreamPurchases(t *testing.T) {
	db, url := testdb.New(t)
	server := httptest.NewServer(New(auth.NewService(db), calendar.NewService(db), db, nil, false))
	defer server.Close()
	a, b := newTestClient(t, server.URL), newTestClient(t, server.URL)
	u := registerUser(t, db, a, "StreamA")
	v := registerUser(t, db, b, "StreamB")
	family := createFamily(t, a, "Together")
	foreign := createFamily(t, b, "Foreign")
	path := "/api/families/" + id(family.ID) + "/homes"
	base := path + "/events?user="
	b.call("GET", base+id(v.ID), nil, nil, 404)
	a.call("GET", base+id(v.ID), nil, nil, 204)
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", server.URL+base+id(u.ID), nil)
	res, err := a.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.Header.Get("Content-Type") != "text/event-stream" || res.Header.Get("X-Accel-Buffering") != "no" {
		t.Fatal(res.Header)
	}
	signals := make(chan string, 8)
	go func() {
		defer close(signals)
		scan := bufio.NewScanner(res.Body)
		for scan.Scan() {
			if strings.HasPrefix(scan.Text(), "data:") {
				signals <- scan.Text()
			}
		}
	}()
	wait := func(want string) {
		t.Helper()
		select {
		case got := <-signals:
			if got != want {
				t.Fatal("unexpected event", got)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("stream timeout")
		}
	}
	wait("data: refresh") // LISTEN established
	writer, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Close()
	if err = writer.SaveHome(ctx, foreign.ID, 0, "Different", false); err != nil {
		t.Fatal(err)
	}
	tx, err := writer.DB().BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec("UPDATE homes SET name='Rollback' WHERE family_id=$1", family.ID); err != nil {
		t.Fatal(err)
	}
	if err = tx.Rollback(); err != nil {
		t.Fatal(err)
	}
	select {
	case msg := <-signals:
		t.Fatal("foreign family or rollback", msg)
	case <-time.After(250 * time.Millisecond):
	}
	if err = writer.SaveHome(ctx, family.ID, 0, "Second", false); err != nil {
		t.Fatal(err)
	}
	wait("data: refresh")
	homes, err := writer.Shopping(ctx, family.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = writer.ChangePurchase(ctx, family.ID, homes[0].ID, u.ID, store.Purchase{Title: "Other process"}, false); err != nil {
		t.Fatal(err)
	}
	wait("data: refresh")
	if _, err = writer.SaveShoppingCategory(ctx, family.ID, 0, "New"); err != nil {
		t.Fatal(err)
	}
	wait("data: refresh")
	// Fill one account's stream limit, then verify every subscriber sees
	// the same committed change without waiting for a polling interval.
	var scanners []*bufio.Scanner
	for i := 1; i < 8; i++ {
		extra, e := a.client.Do(req.Clone(ctx))
		if e != nil {
			t.Fatal(e)
		}
		defer extra.Body.Close()
		sc := bufio.NewScanner(extra.Body)
		if !sc.Scan() || sc.Text() != "retry: 5000" {
			t.Fatal("stream", i, extra.Status, sc.Text())
		}
		scanners = append(scanners, sc)
	}
	a.call("GET", base+id(u.ID), nil, nil, 429)
	start := time.Now()
	if err = writer.SaveHome(ctx, family.ID, 0, "Concurrent", false); err != nil {
		t.Fatal(err)
	}
	wait("data: refresh")
	for i, sc := range scanners {
		for sc.Scan() && sc.Text() != "data: refresh" {
		}
		if sc.Text() != "data: refresh" {
			t.Fatal("missed signal", i, sc.Err())
		}
	}
	t.Log("8 live streams notified in", time.Since(start))
	a.call("POST", "/api/logout", map[string]string{}, nil, 200)
	if err = writer.SaveHome(ctx, family.ID, 0, "AfterLogout", false); err != nil {
		t.Fatal(err)
	}
	wait("")
}

func TestFamilyStream(t *testing.T) {
	db, _ := testdb.New(t)
	server := httptest.NewServer(New(auth.NewService(db), calendar.NewService(db), db, nil, false))
	defer server.Close()
	a, b := newTestClient(t, server.URL), newTestClient(t, server.URL)
	u := registerUser(t, db, a, "FamilyStreamA")
	v := registerUser(t, db, b, "FamilyStreamB")
	f := createFamily(t, a, "Together")
	foreign := createFamily(t, b, "Other")
	base := "/api/families/" + id(f.ID) + "/events?user="
	b.call("GET", base+id(v.ID), nil, nil, 404)
	a.call("GET", base+id(v.ID), nil, nil, 204)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "GET", server.URL+base+id(u.ID), nil)
	res, err := a.client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.Header.Get("Content-Type") != "text/event-stream" || res.Header.Get("X-Accel-Buffering") != "no" {
		t.Fatal(res.Header)
	}
	signals := make(chan string, 16)
	go func() {
		defer close(signals)
		scan := bufio.NewScanner(res.Body)
		for scan.Scan() {
			if strings.HasPrefix(scan.Text(), "data:") {
				signals <- scan.Text()
			}
		}
	}()
	wait := func(expected string) {
		t.Helper()
		select {
		case msg := <-signals:
			if msg != expected {
				t.Fatalf("got %q, want %q", msg, expected)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("no event", expected)
		}
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.DB().ExecContext(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	wait("data: all")
	exec("UPDATE families SET name='Not visible' WHERE id=$1", foreign.ID)
	exec("BEGIN; UPDATE families SET name='Rolled back'; ROLLBACK")
	exec("INSERT INTO entries(family_id,title,entry_date,end_date,created_by,updated_by) VALUES($1,'Private',current_date,current_date,$2,$2)", f.ID, u.ID)
	wait("data: entries")
	exec("UPDATE entries SET deleted_at=now() WHERE family_id=$1", f.ID)
	wait("data: entries")
	exec("INSERT INTO member_calendars(family_id,owner_id,name) VALUES($1,$2,'Private')", f.ID, u.ID)
	wait("data: calendars")
	exec("UPDATE families SET name='Renamed' WHERE id=$1", f.ID)
	wait("data: family")
	exec("UPDATE homes SET name='Test' WHERE family_id=$1", f.ID)
	wait("data: shopping")
	exec("UPDATE family_members SET removed=true WHERE family_id=$1 AND user_id=$2", f.ID, u.ID)
	wait("")
}

func TestFamilyEventsRollback(t *testing.T) {
	db, _ := testdb.New(t)
	tx, err := db.DB().Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	for _, direction := range []string{"down", "up"} {
		migration, err := scheduler.Migrations.ReadFile("migrations/000014_family_events." + direction + ".sql")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(string(migration)); err != nil {
			t.Fatal(err)
		}
		var old, added int
		if err = tx.QueryRow(`SELECT count(*) FILTER(WHERE tgfoid=to_regproc('notify_shopping')),count(*) FILTER(WHERE tgfoid=to_regproc('notify_family_change')) FROM pg_trigger`).Scan(&old, &added); err != nil {
			t.Fatal(err)
		}
		if old != 3 || (direction == "down" && added != 0) || (direction == "up" && added != 4) {
			t.Fatal(direction, old, added)
		}
	}
}
