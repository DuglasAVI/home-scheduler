package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/auth"
)

type loginWindow struct {
	count   int
	expires time.Time
}
type loginLimiter struct {
	mu    sync.Mutex
	users map[string]loginWindow
}

func (l *loginLimiter) allow(name string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.users == nil {
		l.users = make(map[string]loginWindow)
	}
	key := strings.ToLower(strings.TrimSpace(name))
	if len(key) > 160 {
		return false
	}
	now := time.Now()
	if len(l.users) >= 10000 {
		for k, v := range l.users {
			if !v.expires.After(now) {
				delete(l.users, k)
			}
		}
	}
	w, found := l.users[key]
	if !found && len(l.users) >= 10000 {
		return false
	}
	if !w.expires.After(now) {
		w = loginWindow{expires: now.Add(time.Minute)}
	}
	if w.count >= 6 {
		return false
	}
	w.count++
	l.users[key] = w
	return true
}
func (l *loginLimiter) clear(name string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.users, strings.ToLower(strings.TrimSpace(name)))
}
func tooMany(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "60")
	writeError(w, 429, "Слишком много попыток. Попробуйте через минуту.")
}
func (s *Server) changePassword(w http.ResponseWriter, r *http.Request, u auth.User) {
	var in struct{ Current, Next string }
	if !decode(w, r, &in) {
		return
	}
	if !s.takeSlot(w) {
		return
	}
	defer func() { <-s.passwordSlots }()
	if !s.attempts.allow(u.Username) {
		tooMany(w)
		return
	}
	cookie, _ := r.Cookie(sessionCookie)
	err := s.auth.ChangePassword(r.Context(), u, in.Current, in.Next, cookie.Value)
	if errors.Is(err, auth.ErrInvalidCredentials) {
		writeError(w, 400, "Неверный текущий пароль")
		return
	}
	if err != nil {
		s.serviceError(w, err)
		return
	}
	s.attempts.clear(u.Username)
	writeJSON(w, 200, map[string]bool{"ok": true})
}

func (s *Server) health(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.store.DB().PingContext(ctx); err != nil {
		writeJSON(w, 503, map[string]bool{"ok": false, "database": false})
		return
	}
	stamp, err := s.store.WorkerState(ctx, "heartbeat")
	poll, pollErr := s.store.WorkerState(ctx, "telegram_poll")
	cutoff := time.Now().Unix() - 90
	writeJSON(w, 200, map[string]bool{"ok": true, "database": true, "worker": err == nil && stamp > cutoff, "telegram": pollErr == nil && poll > cutoff})
}
func (s *Server) familyAccess(w http.ResponseWriter, r *http.Request, u auth.User) (int64, bool) {
	id, ok := pathID(r, "familyID")
	if !ok {
		writeError(w, 400, "Некорректная семья")
		return 0, false
	}
	if _, err := s.calendar.Family(r.Context(), id, u.ID); err != nil {
		s.serviceError(w, err)
		return 0, false
	}
	return id, true
}
func (s *Server) members(w http.ResponseWriter, r *http.Request, u auth.User) {
	id, ok := s.familyAccess(w, r, u)
	if !ok {
		return
	}
	list, err := s.store.Members(r.Context(), id)
	if err != nil {
		s.serviceError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"members": list})
}
func (s *Server) changeMember(w http.ResponseWriter, r *http.Request, u auth.User) {
	id, ok := s.familyAccess(w, r, u)
	if !ok {
		return
	}
	member, ok := pathID(r, "memberID")
	if !ok {
		writeError(w, 400, "Некорректный участник")
		return
	}
	var input struct{ Role string }
	if !decode(w, r, &input) {
		return
	}
	if err := s.store.ChangeMember(r.Context(), id, u.ID, member, input.Role); err != nil {
		s.serviceError(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
func (s *Server) search(w http.ResponseWriter, r *http.Request, u auth.User) {
	id, ok := s.familyAccess(w, r, u)
	if !ok {
		return
	}
	q := r.URL.Query()
	list, err := s.store.FindEntries(r.Context(), id, q.Get("trash") == "1", q.Get("q"))
	if err != nil {
		s.serviceError(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"entries": list})
}
func (s *Server) restore(w http.ResponseWriter, r *http.Request, u auth.User) {
	id, ok := s.familyAccess(w, r, u)
	if !ok {
		return
	}
	entry, ok := pathID(r, "entryID")
	if !ok {
		writeError(w, 400, "Некорректная запись")
		return
	}
	if err := s.store.RestoreEntry(r.Context(), id, entry, u.ID); err != nil {
		s.serviceError(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
