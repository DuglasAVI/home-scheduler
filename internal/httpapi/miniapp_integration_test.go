//go:build integration

package httpapi

import (
	"context"
	"crypto/ed25519"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/auth"
	"github.com/DuglasAVI/home-scheduler/internal/calendar"
	"github.com/DuglasAVI/home-scheduler/internal/store"
	"github.com/DuglasAVI/home-scheduler/internal/testdb"
)

func TestMiniAppOneShot(t *testing.T) {
	db, _ := testdb.New(t)
	ctx := context.Background()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	original := telegramPublicKey
	telegramPublicKey = pub
	defer func() { telegramPublicKey = original }()
	srv := httptest.NewServer(New(auth.NewService(db), calendar.NewService(db), db, nil, false))
	defer srv.Close()
	owner := newTestClient(t, srv.URL)
	user := registerUser(t, db, owner, "MiniAppTest")
	family := createFamily(t, owner, "MiniApp")
	code, err := db.DictationCode(ctx, user.ID, family.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = db.LinkDictation(ctx, 42, code); err != nil {
		t.Fatal(err)
	}
	guest := newTestClient(t, srv.URL)
	probe := func(id int64, expected int) {
		guest.call("POST", "/api/miniapp/probe", map[string]string{"initData": signedLaunch(priv, id, time.Now())}, nil, expected)
	}
	probe(42, 403)
	if err = db.SetWorkerState(ctx, store.ProbeKey(42), 987); err != nil {
		t.Fatal(err)
	}
	probe(43, 403)
	probe(42, 200)
	probe(42, 403)
	guest.call("GET", "/api/families", nil, nil, 401)
	if err = db.SetWorkerState(ctx, store.ProbeKey(42), 987); err != nil {
		t.Fatal(err)
	}
	if err = db.UnlinkDictation(ctx, user.ID); err != nil {
		t.Fatal(err)
	}
	probe(42, 403)
}
