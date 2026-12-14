package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/DuglasAVI/home-scheduler/internal/auth"
	"github.com/DuglasAVI/home-scheduler/internal/store"
)

func (s *Server) shopping(w http.ResponseWriter, r *http.Request, u auth.User) {
	family, ok := s.familyAccess(w, r, u)
	if !ok {
		return
	}
	homes, err := s.store.Shopping(r.Context(), family)
	if err != nil {
		s.serviceError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Query().Get("categories") == "1" {
		categories, err := s.store.ShoppingCategories(r.Context(), family)
		if err != nil {
			s.serviceError(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"homes": homes, "categories": categories})
		return
	}
	// Older clients treat all unplanned purchases as immediate.
	for i := range homes {
		visible := homes[i].Items[:0]
		for _, item := range homes[i].Items {
			if item.CategoryID == 0 {
				visible = append(visible, item)
			}
		}
		homes[i].Items = visible
	}
	writeJSON(w, 200, homes)
}
func validLabel(text string, limit int) bool {
	return text != "" && utf8.RuneCountInString(text) <= limit && !strings.ContainsFunc(text, unicode.IsControl)
}

func (s *Server) saveHome(w http.ResponseWriter, r *http.Request, u auth.User) {
	family, ok := s.familyAccess(w, r, u)
	if !ok {
		return
	}
	var in struct {
		Name     string
		Archived bool
	}
	if !decode(w, r, &in) {
		return
	}
	in.Name = strings.TrimSpace(in.Name)
	home, valid := pathID(r, "homeID")
	if !validLabel(in.Name, 60) || (r.Method == "PUT" && !valid) || (r.Method == "POST" && in.Archived) {
		writeError(w, 400, "Проверьте название и статус дома")
		return
	}
	err := s.store.SaveHome(r.Context(), family, home, in.Name, in.Archived)
	if errors.Is(err, store.ErrHomeName) {
		writeError(w, 409, err.Error())
		return
	}
	if err != nil {
		s.serviceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) purchase(w http.ResponseWriter, r *http.Request, u auth.User) {
	family, ok := s.familyAccess(w, r, u)
	if !ok {
		return
	}
	home, ok := pathID(r, "homeID")
	if !ok {
		writeError(w, 400, "Выберите дом")
		return
	}
	var input struct {
		Title      string
		Planned    bool
		CategoryID int64
		Version    int64
	}
	remove := r.Method == "DELETE"
	if remove {
		input.Version, _ = pathID(r, "version")
	} else {
		if !decode(w, r, &input) {
			return
		}
		if input.CategoryID < 0 || (input.CategoryID > 0 && input.Planned) {
			writeError(w, 400, "Выберите одну категорию")
			return
		}
		input.Title = strings.TrimSpace(input.Title)
		if !validLabel(input.Title, 160) {
			writeError(w, 400, "Введите название покупки до 160 символов")
			return
		}
	}
	item, valid := pathID(r, "itemID")
	if r.Method != "POST" && (!valid || input.Version <= 0) {
		writeError(w, 400, "Проверьте покупку и её версию")
		return
	}
	err := s.store.ChangePurchase(r.Context(), family, home, u.ID, store.Purchase{ID: item, CategoryID: input.CategoryID, Title: input.Title, Planned: input.Planned, Version: input.Version}, remove)
	if err != nil {
		s.serviceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) mainHome(w http.ResponseWriter, r *http.Request, u auth.User) {
	family, ok := s.familyAccess(w, r, u)
	if !ok {
		return
	}
	home, ok := pathID(r, "homeID")
	if !ok {
		writeError(w, 400, "Выберите дом")
		return
	}
	if err := s.store.SetMainHome(r.Context(), family, home); err != nil {
		s.serviceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) shoppingCategory(w http.ResponseWriter, r *http.Request, u auth.User) {
	family, ok := s.familyAccess(w, r, u)
	if !ok {
		return
	}
	id, valid := pathID(r, "categoryID")
	if r.Method != "POST" && !valid {
		writeError(w, 400, "Выберите категорию")
		return
	}
	var c store.ShoppingCategory
	var err error
	if r.Method == "DELETE" {
		err = s.store.DeleteShoppingCategory(r.Context(), family, id)
	} else {
		var in struct{ Name string }
		if !decode(w, r, &in) {
			return
		}
		name := strings.Join(strings.Fields(in.Name), " ")
		if !validLabel(name, 48) {
			writeError(w, 400, "Введите название категории до 48 символов")
			return
		}
		c, err = s.store.SaveShoppingCategory(r.Context(), family, id, name)
	}
	if errors.Is(err, store.ErrCategoryName) || errors.Is(err, store.ErrCategoryUsed) {
		writeError(w, 409, err.Error())
		return
	}
	if err != nil {
		s.serviceError(w, err)
		return
	}
	if r.Method == "DELETE" {
		w.WriteHeader(204)
		return
	}
	writeJSON(w, 200, c)
}
