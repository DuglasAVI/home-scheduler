//go:build integration

package httpapi

import (
	"github.com/DuglasAVI/home-scheduler/internal/auth"
	"github.com/DuglasAVI/home-scheduler/internal/calendar"
	"github.com/DuglasAVI/home-scheduler/internal/store"
	"github.com/DuglasAVI/home-scheduler/internal/testdb"
	"net/http/httptest"
	"testing"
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
	if !get()[0].Main {
		t.Fatal("default lost")
	}
	a.call("POST", house+"/items", item, nil, 404)
	a.call("PUT", house, map[string]string{"name": "Лето"}, nil, 204)
	if got := get()[1].Items[0]; got.Title != "Столик" || got.Planned {
		t.Fatal(got)
	}
	b.call("DELETE", url+"/2", nil, nil, 204)
	var count int
	if err := db.DB().QueryRow("SELECT count(*) FROM shopping_items WHERE id=$1", i.ID).Scan(&count); err != nil || count != 0 {
		t.Fatal(err, count)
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
	if got := get()[1].Items[0]; !got.Planned || got.CategoryID != 0 {
		t.Fatal(got)
	}
}
