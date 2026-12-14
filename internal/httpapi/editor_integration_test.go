//go:build integration

package httpapi

import (
	"context"
	"crypto/ed25519"
	"database/sql"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/auth"
	"github.com/DuglasAVI/home-scheduler/internal/calendar"
	"github.com/DuglasAVI/home-scheduler/internal/store"
	"github.com/DuglasAVI/home-scheduler/internal/testdb"
)

func TestEditorPermissionsAndCommit(t *testing.T) {
	db, _ := testdb.New(t)
	ctx := context.Background()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	prev := telegramPublicKey
	telegramPublicKey = pub
	defer func() { telegramPublicKey = prev }()
	srv := httptest.NewServer(New(auth.NewService(db), calendar.NewService(db), db, nil, false))
	defer srv.Close()
	owner, guest := newTestClient(t, srv.URL), newTestClient(t, srv.URL)
	user := registerUser(t, db, owner, "EditorAlice")
	f := createFamily(t, owner, "Editors")
	other := createFamily(t, owner, "OtherEditors")
	friend := newTestClient(t, srv.URL)
	second := registerUser(t, db, friend, "EditorBob")
	var invite map[string]string
	owner.call("POST", "/api/families/"+id(f.ID)+"/invites", map[string]any{}, &invite, 201)
	friend.call("POST", "/api/families/join", map[string]string{"code": invite["code"]}, nil, 200)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	code, err := db.DictationCode(ctx, user.ID, f.ID)
	must(err)
	_, err = db.LinkDictation(ctx, 4042, code)
	must(err)
	l, err := db.DictationUser(ctx, 4042)
	must(err)
	mine, err := db.CreateMemberCalendar(ctx, f.ID, user.ID, "Работа", "#aadcff")
	must(err)
	theirs, err := db.CreateMemberCalendar(ctx, f.ID, second.ID, "Личное", "#aadcff")
	must(err)
	cat, err := db.SaveShoppingCategory(ctx, f.ID, 0, "Гости")
	must(err)
	foreign, err := db.SaveShoppingCategory(ctx, other.ID, 0, "Другое")
	must(err)
	must(db.SaveHome(ctx, f.ID, 0, "Дача", false))
	homes, err := db.Shopping(ctx, f.ID)
	must(err)
	away, err := db.Shopping(ctx, other.ID)
	must(err)
	const endpoint = "/api/miniapp/editor"
	handle := strings.Repeat("a", 32)
	launch := signedLaunch(priv, 4042, time.Now())
	call := func(action string, edit *store.Edit, out any, status int) {
		t.Helper()
		guest.call("POST", endpoint, map[string]any{"action": action, "handle": handle, "initData": launch, "edit": edit}, out, status)
	}
	token, err := db.SaveShoppingDraft(ctx, l.ID, store.ShoppingDraft{HomeID: homes[0].ID, HomeName: "Дом", Titles: []string{"сыр хлеб"}})
	must(err)
	must(db.BindEditor(ctx, token, handle, 987, 100))
	launch = signedLaunch(priv, 4043, time.Now())
	call("open", nil, nil, 403)
	launch = signedLaunch(priv, 4042, time.Now().Add(-6*time.Minute))
	call("open", nil, nil, 403)
	launch = signedLaunch(priv, 4042, time.Now())
	var v store.EditorView
	call("open", nil, &v, 200)
	if v.Cart == nil || v.Note != nil || len(v.Homes) != 2 || len(v.Categories) != 1 || v.Categories[0].ID != cat.ID || len(v.Calendars) != 0 {
		t.Fatal(v)
	}
	call("save", &store.Edit{Note: &calendar.EntryInput{Title: "no", EntryDate: "2027-01-03"}}, nil, 400)
	c := &store.Cart{HomeID: away[0].ID, CategoryID: cat.ID, Titles: []string{"сыр", "хлеб"}}
	edit := &store.Edit{Cart: c}
	call("save", edit, nil, 400)
	c.HomeID = homes[1].ID
	c.CategoryID = foreign.ID
	call("save", edit, nil, 400)
	c.CategoryID = cat.ID
	call("save", edit, nil, 200)
	call("save", edit, nil, 403)
	if _, err = db.FinishDraft(ctx, 4042, token, true); !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	got, err := db.Shopping(ctx, f.ID)
	must(err)
	if len(got[0].Items) != 0 || len(got[1].Items) != 2 || got[1].Items[0].Title != "сыр" || got[1].Items[1].CategoryID != cat.ID {
		t.Fatal(got)
	}
	receipt, err := db.NextReceipt(ctx, 987)
	must(err)
	if receipt.Chat != 4042 || receipt.Message != 100 || !strings.Contains(receipt.Status, "Дача · Гости") {
		t.Fatal(receipt)
	}
	must(db.ClearReceipt(ctx, 987, receipt))
	handle = strings.Repeat("b", 32)
	n := &calendar.EntryInput{Title: "Исходная", EntryDate: "2027-01-03"}
	token, err = db.SaveDraft(ctx, l.ID, *n)
	must(err)
	must(db.BindEditor(ctx, token, handle, 987, 101))
	var noteView store.EditorView
	call("open", nil, &noteView, 200)
	if noteView.Note == nil || noteView.Note.Title != "Исходная" || len(noteView.Calendars) != 2 || noteView.Calendars[1].ID != mine.ID || noteView.Cart != nil {
		t.Fatal(noteView)
	}
	n.CalendarID = theirs.ID
	edit = &store.Edit{Note: n}
	call("save", edit, nil, 400)
	n.CalendarID = mine.ID
	n.Title = "Груминг"
	n.EntryDate = "2027-01-04"
	n.EndDate = "2027-01-05"
	n.StartTime = "12:30"
	n.Notes = "На вторник"
	minutes := 60
	n.RemindMinutes = &minutes
	n.Repeat = "weekly"
	n.Weekdays = []int{1}
	call("save", edit, nil, 200)
	entries, err := db.ListEntries(ctx, f.ID, n.EntryDate, n.EndDate)
	must(err)
	if len(entries) != 1 || entries[0].Title != n.Title || entries[0].Notes != n.Notes || entries[0].CalendarID != mine.ID || entries[0].StartTime != n.StartTime || entries[0].Repeat != "weekly" || entries[0].RemindMinutes == nil || *entries[0].RemindMinutes != 60 {
		t.Fatal(entries)
	}
	for i, op := range []string{"cancel", "chat", "expiry", "unlink"} {
		handle = strings.Repeat(string(rune('c'+i)), 32)
		token, err = db.SaveDraft(ctx, l.ID, *n)
		must(err)
		must(db.BindEditor(ctx, token, handle, 987, int64(102+i)))
		call("open", nil, nil, 200)
		switch op {
		case "cancel":
			call("cancel", nil, nil, 200)
		case "chat":
			_, err = db.FinishDraft(ctx, 4042, token, false)
			must(err)
		case "expiry":
			_, err = db.DB().Exec("UPDATE ai_drafts SET expires_at=now() WHERE token=$1", token)
			must(err)
		case "unlink":
			must(db.UnlinkDictation(ctx, user.ID))
		}
		call("save", edit, nil, 403)
	}
	guest.call("GET", "/api/families", nil, nil, 401)
}
