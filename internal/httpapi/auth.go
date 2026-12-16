package httpapi

import (
	"errors"
	"net/http"

	"github.com/DuglasAVI/home-scheduler/internal/auth"
	"github.com/DuglasAVI/home-scheduler/internal/store"
)

type credentialsRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

func (s *Server) register(w http.ResponseWriter, r *http.Request) {
	var request struct {
		credentialsRequest
		Code string `json:"code"`
	}
	if !decode(w, r, &request) {
		return
	}
	if !s.takeSlot(w) {
		return
	}
	defer func() { <-s.passwordSlots }()
	user, token, err := s.auth.Register(r.Context(), request.Username, request.Password, request.Code)
	if err != nil {
		s.serviceError(w, err)
		return
	}
	s.setSession(w, r, token)
	writeJSON(w, http.StatusCreated, map[string]any{"user": user})
}

func (s *Server) login(w http.ResponseWriter, r *http.Request) {
	var request credentialsRequest
	if !decode(w, r, &request) {
		return
	}
	if !s.takeSlot(w) {
		return
	}
	defer func() { <-s.passwordSlots }()
	if !s.attempts.allow(request.Username) {
		tooMany(w)
		return
	}
	user, token, err := s.auth.Login(r.Context(), request.Username, request.Password)
	if err != nil {
		s.serviceError(w, err)
		return
	}
	s.attempts.clear(request.Username)
	s.setSession(w, r, token)
	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

func (s *Server) logout(w http.ResponseWriter, r *http.Request, _ auth.User) {
	if cookie, err := r.Cookie(sessionCookie); err == nil {
		if err := s.auth.Logout(r.Context(), cookie.Value); err != nil {
			s.serviceError(w, err)
			return
		}
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: "", Path: "/", HttpOnly: true, MaxAge: -1,
		Secure: s.secure || r.TLS != nil || r.Header.Get("X-Forwarded-Proto") == "https", SameSite: http.SameSiteLaxMode})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) me(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var user *auth.User
	if cookie, err := r.Cookie(sessionCookie); err == nil && cookie.Value != "" {
		if resolved, resolveErr := s.auth.ResolveSession(r.Context(), cookie.Value); resolveErr == nil {
			user = &resolved
		} else if !errors.Is(resolveErr, store.ErrNotFound) {
			s.serviceError(w, resolveErr)
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

func (s *Server) serviceInvite(w http.ResponseWriter, r *http.Request, u auth.User) {
	var input struct{}
	if !decode(w, r, &input) {
		return
	}
	code, err := s.auth.Invite(r.Context(), u.ID)
	if err != nil {
		s.serviceError(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, map[string]string{"code": code})
}

// Bound concurrent Argon2 allocations across IPs and usernames.
func (s *Server) takeSlot(w http.ResponseWriter) bool {
	select {
	case s.passwordSlots <- struct{}{}:
		return true
	default:
		tooMany(w)
		return false
	}
}
