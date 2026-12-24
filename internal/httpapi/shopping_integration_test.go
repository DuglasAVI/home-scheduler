//go:build integration

package httpapi

import (
	"context"
	"github.com/DuglasAVI/home-scheduler/internal/auth"
	"github.com/DuglasAVI/home-scheduler/internal/calendar"
	"github.com/DuglasAVI/home-scheduler/internal/store"
	"github.com/DuglasAVI/home-scheduler/internal/testdb"
	"net/http/httptest"
	"testing"
	"time"
)

func TestShopping(t *testing.T) {
	db, _ := testdb.New(t)
	srv := httptest.NewServer(New(auth.NewService(db), calendar.NewService(db), db, nil, false))
	defer srv.Close()
	a, b := newTestClient(t, srv.URL), newTestClient(t, srv.URL)
	registerUser(t, db, a, "ShopAlice")
	registerUser(t, db, b, "ShopBob")
	f := createFamily(t, a, "Shopping")
	root := "/api/families/" + id(f.ID)
	path := root + "/homes"
	other := "/api/families/" + id(createFamily(t, b, "Other").ID) + "/homes"
	b.call("GET", path, nil, nil, 404)
	var invite map[string]string
	a.call("POST", root+"/invites", map[string]any{}, &invite, 201)
	b.call("POST", "/api/families/join", map[string]string{"code": invite["code"]}, nil, 200)
	get := func() []store.Home { var homes []store.Home; b.call("GET", path, nil, &homes, 200); return homes }
	if h := get(); len(h) != 1 || !h[0].Main || h[0].Name != "Дом" {
		t.Fatal(h)
	}
	a.call("POST", path, map[string]string{"name": "Дача"}, nil, 204)
	b.call("POST", path, map[string]string{"name": " Дача "}, nil, 409)
	h := get()
	if len(h) != 2 {
		t.Fatal(h)
	}
	suffix := "/" + id(h[1].ID)
	house := path + suffix
	b.call("PUT", other+suffix+"/main", nil, nil, 404)
	b.call("PUT", house+"/main", nil, nil, 204)
	if get()[0].ID != h[1].ID {
		t.Fatal(get())
	}
	item := map[string]any{"title": "Стол", "planned": true}
	b.call("POST", other+suffix+"/items", item, nil, 404)
	a.call("POST", house+"/items", item, nil, 204)
	homes := get()
	if len(homes[1].Items) != 0 || len(homes[0].Items) != 1 {
		t.Fatal(homes)
	}
	i := homes[0].Items[0]
	if !i.Planned || i.Author != "ShopAlice" {
		t.Fatal(i)
	}
	url := house + "/items/" + id(i.ID)
	b.call("PUT", url, map[string]any{"title": "Столик", "version": 1}, nil, 204)
	a.call("DELETE", url+"/1", nil, nil, 409)
	arch := map[string]any{"name": "Дача", "archived": true}
	b.call("PUT", house, arch, nil, 404)
	b.call("PUT", path+"/"+id(h[0].ID)+"/main", nil, nil, 204)
	b.call("PUT", house, arch, nil, 204)
	b.call("PUT", house+"/main", nil, nil, 404)
	a.call("DELETE", url+"/2/discard", nil, nil, 404)
	a.call("POST", house+"/history/clear", map[string]any{"planned": false, "categoryId": 0}, nil, 404)
	if !get()[0].Main {
		t.Fatal("default lost")
	}
	a.call("POST", house+"/items", item, nil, 404)
	a.call("PUT", house, map[string]string{"name": "Лето"}, nil, 204)
	if got := get()[1].Items[0]; got.Title != "Столик" || got.Planned {
		t.Fatal(got)
	}
	b.call("DELETE", url+"/2", nil, nil, 204)
	if len(get()[1].Items) != 0 {
		t.Fatal("legacy client still sees a completed item")
	}
	history := func() []store.Purchase {
		var result struct{ Homes []store.Home }
		a.call("GET", path+"?categories=1&bought=recent", nil, &result, 200)
		return result.Homes[1].Bought
	}
	if done := history(); len(done) != 1 || done[0].Buyer != "ShopBob" || done[0].Author != "ShopAlice" || done[0].BoughtAt == nil || done[0].Version != 3 {
		t.Fatal("legacy purchase", done)
	}
	a.call("DELETE", url+"/3/discard", nil, nil, 409)
	var conflict struct{ Current store.Purchase }
	a.call("PUT", url, map[string]any{"title": "Столик", "version": 2}, &conflict, 409)
	if conflict.Current.ID != i.ID || conflict.Current.Buyer != "ShopBob" || conflict.Current.Version != 3 || conflict.Current.BoughtAt == nil {
		t.Fatal("missing conflict snapshot", conflict)
	}
	a.call("PUT", url, map[string]any{"title": "Столик", "version": 3}, nil, 204)
	if len(history()) != 0 || len(get()[1].Items) != 1 {
		t.Fatal("undo")
	}
	bought := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	a.call("PUT", url, map[string]any{"title": "Столик", "version": 4, "boughtAt": bought, "buyer": "ShopBob"}, nil, 400)
	a.call("PUT", url, map[string]any{"title": "Столик", "version": 4, "boughtAt": bought}, nil, 204)
	if done := history(); len(done) != 1 || done[0].Buyer != "ShopAlice" || done[0].BoughtAt.UTC().Format("2006-01-02T15:04:05Z") != bought {
		t.Fatal("offline timestamp", done)
	}

	categories := root + "/shopping-categories"
	var category store.ShoppingCategory
	a.call("POST", categories, map[string]string{"name": "Новый год"}, &category, 200)
	if category.ID <= 0 {
		t.Fatal(category)
	}
	for _, name := range []string{"новый  ГОД", "Ближайшие", "ЗАПЛАНИРОВАННЫЕ"} {
		b.call("POST", categories, map[string]string{"name": name}, nil, 409)
	}
	target := categories + "/" + id(category.ID)
	b.call("PUT", target, map[string]string{"name": "Гости"}, nil, 200)
	var foreign []store.Home
	b.call("GET", other, nil, &foreign, 200)
	custom := map[string]any{"title": "Гирлянда", "categoryId": category.ID}
	b.call("POST", other+"/"+id(foreign[0].ID)+"/items", custom, nil, 404)
	b.call("POST", house+"/items", custom, nil, 204)
	if len(get()[1].Items) != 0 {
		t.Fatal("old client exposed custom purchases as immediate")
	}
	var board struct {
		Homes      []store.Home
		Categories []store.ShoppingCategory
	}
	a.call("GET", path+"?categories=1", nil, &board, 200)
	if len(board.Categories) != 1 || board.Categories[0].Name != "Гости" || len(board.Homes[1].Items) != 1 || board.Homes[1].Items[0].CategoryID != category.ID {
		t.Fatal(board)
	}
	a.call("DELETE", target, nil, nil, 409)
	a.call("PUT", house+"/items/"+id(board.Homes[1].Items[0].ID), map[string]any{"title": "Гирлянда", "version": 1, "planned": true}, nil, 204)
	a.call("DELETE", target, nil, nil, 204)
	moved := board.Homes[1].Items[0]
	var stale struct{ Current store.Purchase }
	b.call("PUT", house+"/items/"+id(moved.ID), map[string]any{"title": moved.Title, "categoryId": category.ID, "version": moved.Version, "boughtAt": bought}, &stale, 409)
	if stale.Current.ID != moved.ID || !stale.Current.Planned || stale.Current.CategoryID != 0 || stale.Current.Version != moved.Version+1 {
		t.Fatal("stale destination", stale)
	}
	b.call("PUT", house+"/items/"+id(moved.ID), map[string]any{"title": moved.Title, "categoryId": category.ID, "version": stale.Current.Version}, nil, 404)
	if got := get()[1].Items[0]; !got.Planned || got.CategoryID != 0 {
		t.Fatal(got)
	}
	a.call("POST", categories, map[string]string{"name": "Зима"}, &category, 200)
	b.call("POST", house+"/items", map[string]any{"title": "Снегокат", "categoryId": category.ID, "boughtAt": bought}, nil, 204)
	a.call("DELETE", categories+"/"+id(category.ID), nil, nil, 204)
	if done := history(); len(done) != 2 || done[1].Title != "Снегокат" || done[1].Buyer != "ShopBob" || done[1].CategoryID != 0 {
		t.Fatal("history of deleted category", done)
	}
	// Recent history is capped per list. A busy planned list cannot hide
	// immediate purchases, even when timestamps tie.
	if _, err := db.DB().Exec(`INSERT INTO shopping_items(home_id,title,planned,created_by,bought_by,bought_at)
 SELECT home_id,'Тест '||n,true,created_by,created_by,now()
 FROM shopping_items CROSS JOIN generate_series(1,55) n WHERE home_id=$1 AND title='Снегокат'`, h[1].ID); err != nil {
		t.Fatal(err)
	}
	if done := history(); len(done) != 53 || done[1].Title != "Снегокат" {
		t.Fatal("recent per list", len(done))
	}
	var all struct {
		Homes       []store.Home
		FullHistory bool
	}
	a.call("GET", path+"?categories=1&bought=all", nil, &all, 200)
	if !all.FullHistory || len(all.Homes[1].Bought) != 57 || len(all.Homes[1].Items) != 1 {
		t.Fatal("full history", all.FullHistory, len(all.Homes[1].Bought))
	}

	clear := house + "/history/clear"
	planned := map[string]any{"planned": true, "categoryId": 0}
	b.call("POST", other+suffix+"/history/clear", planned, nil, 404)
	for _, invalid := range []map[string]any{{}, {"categoryId": 0}, {"planned": false}, {"categoryId": 1, "planned": true}} {
		b.call("POST", clear, invalid, nil, 400)
	}
	b.call("POST", clear, planned, nil, 204)
	if done := history(); len(done) != 2 || len(get()[1].Items) != 1 {
		t.Fatal("clear whole planned history only", done)
	}
	discard := house + "/items/" + id(moved.ID) + "/"
	b.call("DELETE", discard+id(moved.Version)+"/discard", nil, nil, 409)
	b.call("DELETE", discard+id(stale.Current.Version)+"/discard", nil, nil, 204)
	if len(history()) != 2 || len(get()[1].Items) != 0 {
		t.Fatal("removed item entered history")
	}
}

func TestShoppingRetention(t *testing.T) {
	db, _ := testdb.New(t)
	srv := httptest.NewServer(New(auth.NewService(db), calendar.NewService(db), db, nil, false))
	defer srv.Close()
	a, b := newTestClient(t, srv.URL), newTestClient(t, srv.URL)
	user := registerUser(t, db, a, "ListOwner")
	registerUser(t, db, b, "Outsider")
	family := createFamily(t, a, "Lists")
	root := "/api/families/" + id(family.ID)
	path := root + "/homes"
	a.call("POST", path, map[string]string{"name": "Дача"}, nil, 204)
	var homes []store.Home
	a.call("GET", path, nil, &homes, 200)
	var cat store.ShoppingCategory
	a.call("POST", root+"/shopping-categories", map[string]string{"name": "Праздник"}, &cat, 200)
	for _, h := range homes {
		_, err := db.DB().Exec(`INSERT INTO shopping_items(home_id,title,created_by,bought_by,bought_at,category_id) VALUES
  ($1,'Старая',$2,$2,now()-interval '2160 hours',NULL),
  ($1,'Недавняя',$2,$2,now()-interval '2159 hours',NULL),
  ($1,'Подарок',$2,$2,now(),$3),
  ($1,'Активная',$2,NULL,NULL,NULL)`, h.ID, user.ID, cat.ID)
		if err != nil {
			t.Fatal(err)
		}
	}
	house := path + "/" + id(homes[0].ID)
	clear := house + "/history/clear"
	scope := map[string]any{"planned": false, "categoryId": cat.ID}
	b.call("POST", clear, scope, nil, 404)
	var expired, active int64
	if err := db.DB().QueryRow("SELECT min(id) FILTER (WHERE title='Старая'),min(id) FILTER (WHERE bought_at IS NULL) FROM shopping_items WHERE home_id=$1", homes[0].ID).Scan(&expired, &active); err != nil {
		t.Fatal(err)
	}
	b.call("DELETE", house+"/items/"+id(active)+"/1/discard", nil, nil, 404)
	a.call("PUT", house+"/items/"+id(expired), map[string]any{"title": "Вернуть", "version": 1}, nil, 409)
	for _, mode := range []string{"recent", "all"} {
		var board struct{ Homes []store.Home }
		a.call("GET", path+"?categories=1&bought="+mode, nil, &board, 200)
		for _, h := range board.Homes {
			if len(h.Bought) != 2 || len(h.Items) != 1 {
				t.Fatal("wrong history window", h)
			}
		}
	}
	if err := db.PurgePurchaseHistory(context.Background()); err != nil {
		t.Fatal(err)
	}
	var count int
	if err := db.DB().QueryRow("SELECT count(*) FROM shopping_items WHERE home_id IN ($1,$2)", homes[0].ID, homes[1].ID).Scan(&count); err != nil || count != 6 {
		t.Fatal(count, err)
	}
	a.call("POST", clear, scope, nil, 204)
	var board struct{ Homes []store.Home }
	a.call("GET", path+"?categories=1&bought=all", nil, &board, 200)
	if len(board.Homes[0].Items) != 1 || len(board.Homes[0].Bought) != 1 || board.Homes[0].Bought[0].Title != "Недавняя" || len(board.Homes[1].Bought) != 2 {
		t.Fatal(board)
	}
}
