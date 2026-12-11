package httpapi

import (
	"net/http"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/auth"
	"github.com/DuglasAVI/home-scheduler/internal/calendar"
)

func (s *Server) telegramSettings(w http.ResponseWriter, r *http.Request, user auth.User) {
	familyID, ok := pathID(r, "familyID")
	if !ok {
		writeError(w, http.StatusBadRequest, "некорректная семья")
		return
	}
	if _, err := s.calendar.Family(r.Context(), familyID, user.ID); err != nil {
		s.serviceError(w, err)
		return
	}
	settings, err := s.store.TelegramSettings(r.Context(), familyID)
	if err != nil {
		s.serviceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"chats": settings})
}

func (s *Server) updateTelegram(w http.ResponseWriter, r *http.Request, user auth.User) {
	familyID, familyOK := pathID(r, "familyID")
	chatID, chatOK := pathID(r, "chatID")
	if !familyOK || !chatOK {
		writeError(w, http.StatusBadRequest, "некорректный чат")
		return
	}
	if _, err := s.calendar.Family(r.Context(), familyID, user.ID); err != nil {
		s.serviceError(w, err)
		return
	}
	var input calendar.TelegramSettings
	if !decode(w, r, &input) {
		return
	}
	input.ID = chatID
	if calendar.ValidateClock(input.DailyTime) != nil || calendar.ValidateClock(input.WeeklyTime) != nil {
		s.serviceError(w, calendar.ErrValidation)
		return
	}
	if _, err := time.LoadLocation(input.Timezone); err != nil {
		s.serviceError(w, calendar.ErrValidation)
		return
	}
	if err := s.store.UpdateTelegramSettings(r.Context(), familyID, input); err != nil {
		s.serviceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) connectCode(w http.ResponseWriter, r *http.Request, user auth.User) {
	familyID, ok := pathID(r, "familyID")
	if !ok {
		writeError(w, http.StatusBadRequest, "некорректная семья")
		return
	}
	if _, err := s.calendar.Family(r.Context(), familyID, user.ID); err != nil {
		s.serviceError(w, err)
		return
	}
	code, err := s.store.CreateTelegramConnectCode(r.Context(), familyID, user.ID)
	if err != nil {
		s.serviceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"code": code})
}
