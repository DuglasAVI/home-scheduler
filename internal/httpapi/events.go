package httpapi

import (
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/auth"
)

// An invalidation stream, never an alternate way to read a shopping list.
// Revalidate the original cookie and membership before each signal.
func (s *Server) shoppingEvents(w http.ResponseWriter, r *http.Request, user auth.User) {
	family, ok := s.familyAccess(w, r, user)
	if !ok {
		return
	}
	if r.URL.Query().Get("user") != strconv.FormatInt(user.ID, 10) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	cookie, err := r.Cookie(sessionCookie)
	if err != nil {
		return
	}
	hash := auth.TokenHash(cookie.Value)
	changes, unsubscribe := s.store.SubscribeShopping(family, user.ID)
	if changes == nil {
		writeError(w, http.StatusTooManyRequests, "Список обновится автоматически")
		return
	}
	defer unsubscribe()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "private, no-store, no-transform")
	w.Header().Set("X-Accel-Buffering", "no")
	controller := http.NewResponseController(w)
	write := func(data string) bool {
		_ = controller.SetWriteDeadline(time.Now().Add(5 * time.Second))
		defer controller.SetWriteDeadline(time.Time{})
		if _, err := fmt.Fprint(w, data); err != nil {
			return false
		}
		return controller.Flush() == nil
	}
	if !write("retry: 5000\n: connected\n\n") {
		return
	}
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		message := ": heartbeat\n\n"
		select {
		case <-r.Context().Done():
			return
		case _, ok := <-changes:
			if !ok {
				return
			}
			message = "event: shopping\ndata: refresh\n\n"
		case <-ticker.C:
		}
		if !s.store.ShoppingAccess(r.Context(), family, user.ID, hash) || !write(message) {
			return
		}
	}
}
