package httpapi

import (
	"net/http"
	"strconv"

	"github.com/DuglasAVI/home-scheduler/internal/auth"
	"github.com/DuglasAVI/home-scheduler/internal/calendar"
)

func (s *Server) families(w http.ResponseWriter, r *http.Request, user auth.User) {
	families, err := s.calendar.Families(r.Context(), user.ID)
	if err != nil {
		s.serviceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"families": families})
}

type familyRequest struct {
	Color      string `json:"color"`
	Name       string `json:"name"`
	Timezone   string `json:"timezone"`
	Background string `json:"background"`
}

func (s *Server) createFamily(w http.ResponseWriter, r *http.Request, user auth.User) {
	var request familyRequest
	if !decode(w, r, &request) {
		return
	}
	family, err := s.calendar.CreateFamily(r.Context(), user.ID, request.Name, request.Timezone)
	if err != nil {
		s.serviceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"family": family})
}

func (s *Server) joinFamily(w http.ResponseWriter, r *http.Request, user auth.User) {
	var request struct {
		Code string `json:"code"`
	}
	if !decode(w, r, &request) {
		return
	}
	family, err := s.calendar.Join(r.Context(), user.ID, request.Code)
	if err != nil {
		s.serviceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"family": family})
}

func (s *Server) updateFamily(w http.ResponseWriter, r *http.Request, user auth.User) {
	familyID, ok := pathID(r, "familyID")
	if !ok {
		writeError(w, http.StatusBadRequest, "некорректная семья")
		return
	}
	var request familyRequest
	if !decode(w, r, &request) {
		return
	}
	family, err := s.calendar.UpdateFamily(r.Context(), familyID, user.ID, request.Name, request.Timezone, request.Background, request.Color)
	if err != nil {
		s.serviceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"family": family})
}

func (s *Server) createInvite(w http.ResponseWriter, r *http.Request, user auth.User) {
	familyID, ok := pathID(r, "familyID")
	if !ok {
		writeError(w, http.StatusBadRequest, "некорректная семья")
		return
	}
	code, err := s.calendar.Invite(r.Context(), familyID, user.ID)
	if err != nil {
		s.serviceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"code": code})
}

func (s *Server) listEntries(w http.ResponseWriter, r *http.Request, user auth.User) {
	familyID, ok := pathID(r, "familyID")
	if !ok {
		writeError(w, http.StatusBadRequest, "некорректная семья")
		return
	}
	entries, err := s.calendar.Entries(r.Context(), familyID, user.ID, r.URL.Query().Get("from"), r.URL.Query().Get("to"))
	if err != nil {
		s.serviceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entries": entries})
}

func (s *Server) createEntry(w http.ResponseWriter, r *http.Request, user auth.User) {
	familyID, ok := pathID(r, "familyID")
	if !ok {
		writeError(w, http.StatusBadRequest, "некорректная семья")
		return
	}
	var input calendar.EntryInput
	if !decode(w, r, &input) {
		return
	}
	entry, err := s.calendar.CreateEntry(r.Context(), familyID, user.ID, input)
	if err != nil {
		s.serviceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"entry": entry})
}

func (s *Server) updateEntry(w http.ResponseWriter, r *http.Request, user auth.User) {
	familyID, familyOK := pathID(r, "familyID")
	entryID, entryOK := pathID(r, "entryID")
	if !familyOK || !entryOK {
		writeError(w, http.StatusBadRequest, "некорректная запись")
		return
	}
	var input calendar.EntryInput
	if !decode(w, r, &input) {
		return
	}
	entry, err := s.calendar.UpdateEntry(r.Context(), familyID, entryID, user.ID, input)
	if err != nil {
		s.serviceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"entry": entry})
}

func (s *Server) deleteEntry(w http.ResponseWriter, r *http.Request, user auth.User) {
	familyID, familyOK := pathID(r, "familyID")
	entryID, entryOK := pathID(r, "entryID")
	version, err := strconv.Atoi(r.URL.Query().Get("version"))
	if !familyOK || !entryOK || err != nil {
		writeError(w, http.StatusBadRequest, "некорректная запись")
		return
	}
	if err := s.calendar.DeleteEntry(r.Context(), familyID, entryID, user.ID, version, r.URL.Query().Get("occurrence")); err != nil {
		s.serviceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) entryHistory(w http.ResponseWriter, r *http.Request, user auth.User) {
	familyID, familyOK := pathID(r, "familyID")
	entryID, entryOK := pathID(r, "entryID")
	if !familyOK || !entryOK {
		writeError(w, http.StatusBadRequest, "некорректная запись")
		return
	}
	history, err := s.calendar.History(r.Context(), familyID, entryID, user.ID)
	if err != nil {
		s.serviceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"revisions": history})
}

func (s *Server) memberCalendars(w http.ResponseWriter, r *http.Request, user auth.User) {
	id, ok := pathID(r, "familyID")
	if !ok {
		writeError(w, http.StatusBadRequest, "Некорректная семья")
		return
	}
	list, err := s.calendar.MemberCalendars(r.Context(), id, user.ID)
	if err != nil {
		s.serviceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"calendars": list})
}

func (s *Server) createMemberCalendar(w http.ResponseWriter, r *http.Request, user auth.User) {
	id, ok := pathID(r, "familyID")
	if !ok {
		writeError(w, http.StatusBadRequest, "Некорректная семья")
		return
	}
	var input struct {
		Name  string `json:"name"`
		Color string `json:"color"`
	}
	if !decode(w, r, &input) {
		return
	}
	c, err := s.calendar.CreateMemberCalendar(r.Context(), id, user.ID, input.Name, input.Color)
	if err == calendar.ErrValidation {
		writeError(w, http.StatusBadRequest, "Проверьте цвет и укажите уникальное название длиной до 60 символов")
		return
	}
	if err != nil {
		s.serviceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"calendar": c})
}

func (s *Server) updateMemberCalendar(w http.ResponseWriter, r *http.Request, user auth.User) {
	familyID, ok := pathID(r, "familyID")
	calendarID, valid := pathID(r, "calendarID")
	if !ok || !valid {
		writeError(w, http.StatusBadRequest, "Некорректный календарь")
		return
	}
	var input struct {
		Color string `json:"color"`
		Name  string `json:"name"`
		State string `json:"state"`
	}
	if !decode(w, r, &input) {
		return
	}
	if _, err := s.calendar.Family(r.Context(), familyID, user.ID); err != nil {
		s.serviceError(w, err)
		return
	}
	if input.Name != "" || input.State != "" {
		if err := s.store.ManageCalendar(r.Context(), familyID, user.ID, calendarID, input.Name, input.State); err != nil {
			s.serviceError(w, err)
			return
		}
	} else if err := s.calendar.UpdateMemberCalendarColor(r.Context(), familyID, user.ID, calendarID, input.Color); err != nil {
		s.serviceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
