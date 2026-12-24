package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/auth"
	"github.com/DuglasAVI/home-scheduler/internal/calendar"
	"github.com/DuglasAVI/home-scheduler/internal/store"
)

const sessionCookie = "hs_session"

type Server struct {
	passwordSlots chan struct{}
	attempts      loginLimiter
	auth          *auth.Service
	calendar      *calendar.Service
	store         *store.Postgres
	static        fs.FS
	secure        bool
	mux           *http.ServeMux
	log           *slog.Logger
}

type contextKey string

const userKey contextKey = "user"

func New(authService *auth.Service, calendarService *calendar.Service, database *store.Postgres, static fs.FS, secureCookie bool) http.Handler {
	s := &Server{passwordSlots: make(chan struct{}, 2), auth: authService, calendar: calendarService, store: database, static: static, secure: secureCookie, mux: http.NewServeMux(), log: slog.Default()}
	s.routes()
	return s.recoverMiddleware(s.mux)
}

func (s *Server) routes() {
	const categories = "/api/families/{familyID}/shopping-categories"
	s.mux.Handle("POST "+categories, s.require(s.shoppingCategory))
	s.mux.Handle("PUT "+categories+"/{categoryID}", s.require(s.shoppingCategory))
	s.mux.Handle("DELETE "+categories+"/{categoryID}", s.require(s.shoppingCategory))
	const homes = "/api/families/{familyID}/homes"
	s.mux.Handle("PUT "+homes+"/{homeID}/main", s.require(s.mainHome))
	const purchases = homes + "/{homeID}/items"
	s.mux.Handle("GET /api/families/{familyID}/events", s.require(s.familyEvents))
	s.mux.Handle("GET "+homes+"/events", s.require(s.familyEvents)) // Older PWA builds.
	s.mux.Handle("GET "+homes, s.require(s.shopping))
	s.mux.Handle("POST "+homes, s.require(s.saveHome))
	s.mux.Handle("PUT "+homes+"/{homeID}", s.require(s.saveHome))
	s.mux.Handle("POST "+purchases, s.require(s.purchase))
	s.mux.Handle("PUT "+purchases+"/{itemID}", s.require(s.purchase))
	s.mux.Handle("DELETE "+purchases+"/{itemID}/{version}", s.require(s.purchase))
	s.mux.Handle("DELETE "+purchases+"/{itemID}/{version}/discard", s.require(s.discardPurchase))
	s.mux.Handle("POST "+homes+"/{homeID}/history/clear", s.require(s.clearPurchaseHistory))
	s.mux.HandleFunc("GET /healthz", s.health)
	s.mux.HandleFunc("GET /miniapp/{$}", miniAppPage)
	s.mux.HandleFunc("GET /miniapp/probe.js", miniAppScript)
	s.mux.HandleFunc("POST /api/miniapp/probe", s.miniAppProbe)
	s.mux.HandleFunc("GET /miniapp/editor/{$}", editorPage)
	s.mux.HandleFunc("GET /miniapp/editor/app.js", editorScript)
	s.mux.HandleFunc("POST /api/miniapp/editor", s.editor)
	s.mux.Handle("POST /api/service-invites", s.require(s.serviceInvite))
	s.mux.Handle("POST /api/password", s.require(s.changePassword))
	s.mux.Handle("GET /api/families/{familyID}/members", s.require(s.members))
	s.mux.Handle("PATCH /api/families/{familyID}/members/{memberID}", s.require(s.changeMember))
	s.mux.Handle("GET /api/families/{familyID}/search", s.require(s.search))
	s.mux.Handle("POST /api/families/{familyID}/entries/{entryID}/restore", s.require(s.restore))
	s.mux.HandleFunc("POST /api/register", s.register)
	s.mux.HandleFunc("POST /api/login", s.login)
	s.mux.Handle("POST /api/logout", s.require(s.logout))
	s.mux.HandleFunc("GET /api/me", s.me)
	s.mux.Handle("GET /api/families", s.require(s.families))
	s.mux.Handle("POST /api/families", s.require(s.createFamily))
	s.mux.Handle("POST /api/families/join", s.require(s.joinFamily))
	s.mux.Handle("PATCH /api/families/{familyID}", s.require(s.updateFamily))
	s.mux.Handle("POST /api/families/{familyID}/invites", s.require(s.createInvite))
	s.mux.Handle("GET /api/families/{familyID}/calendars", s.require(s.memberCalendars))
	s.mux.Handle("PATCH /api/families/{familyID}/calendars/{calendarID}", s.require(s.updateMemberCalendar))
	s.mux.Handle("POST /api/families/{familyID}/calendars", s.require(s.createMemberCalendar))
	s.mux.Handle("GET /api/families/{familyID}/entries", s.require(s.listEntries))
	s.mux.Handle("POST /api/families/{familyID}/entries", s.require(s.createEntry))
	s.mux.Handle("PUT /api/families/{familyID}/entries/{entryID}", s.require(s.updateEntry))
	s.mux.Handle("DELETE /api/families/{familyID}/entries/{entryID}", s.require(s.deleteEntry))
	s.mux.Handle("GET /api/families/{familyID}/entries/{entryID}/history", s.require(s.entryHistory))
	for _, method := range []string{"GET", "POST", "DELETE"} {
		s.mux.Handle(method+" /api/families/{familyID}/dictation", s.require(s.dictation))
	}
	s.mux.Handle("GET /api/families/{familyID}/telegram", s.require(s.telegramSettings))
	s.mux.Handle("PUT /api/families/{familyID}/telegram/{chatID}", s.require(s.updateTelegram))
	s.mux.Handle("POST /api/families/{familyID}/telegram/connect-code", s.require(s.connectCode))
	s.mux.Handle("/api/", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "API-метод не найден")
	}))
	if s.static != nil {
		s.mux.Handle("/", s.staticHandler())
	}
}

var operationID = regexp.MustCompile(`^[a-fA-F0-9]{8}(-[a-fA-F0-9]{4}){3}-[a-fA-F0-9]{12}$`)

func (s *Server) require(next func(http.ResponseWriter, *http.Request, auth.User)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookie)
		if err != nil || cookie.Value == "" {
			writeError(w, http.StatusUnauthorized, "нужен вход")
			return
		}
		user, err := s.auth.ResolveSession(r.Context(), cookie.Value)
		if err != nil {
			if !errors.Is(err, store.ErrNotFound) {
				s.serviceError(w, err)
				return
			}
			writeError(w, http.StatusUnauthorized, "сессия недействительна")
			return
		}
		ctx := context.WithValue(r.Context(), userKey, user)
		owner := r.Header.Get("X-Scheduler-User")
		if owner != "" && owner != strconv.FormatInt(user.ID, 10) {
			writeError(w, http.StatusUnauthorized, "аккаунт изменился")
			return
		}
		if key := r.Header.Get("Idempotency-Key"); key != "" {
			if owner == "" || !operationID.MatchString(key) {
				writeError(w, http.StatusBadRequest, "некорректный ключ операции")
				return
			}
			body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
			if err != nil {
				writeError(w, http.StatusBadRequest, "не удалось прочитать запрос")
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
			hash := sha256.Sum256(append([]byte(r.Method+" "+r.URL.RequestURI()+"\n"), body...))
			ctx = store.WithOperation(ctx, key, hash)
		}
		next(w, r.WithContext(ctx), user)
	})
}

func (s *Server) setSession(w http.ResponseWriter, r *http.Request, token string) {
	secure := s.secure || r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", HttpOnly: true,
		Secure: secure, SameSite: http.SameSiteLaxMode, MaxAge: int(auth.SessionTTL / time.Second)})
}

func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeError(w, http.StatusBadRequest, "некорректный JSON")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func (s *Server) serviceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrAlreadyApplied):
		w.WriteHeader(http.StatusNoContent)
	case errors.Is(err, auth.ErrInvalidCredentials):
		writeError(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, auth.ErrUsernameTaken):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, auth.ErrInvite), errors.Is(err, auth.ErrInvalidUsername), errors.Is(err, auth.ErrWeakPassword), errors.Is(err, calendar.ErrValidation):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, calendar.ErrConflict):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, calendar.ErrNotFound), errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, "не найдено или срок действия истёк")
	default:
		s.log.Error("request failed", "error", err)
		writeError(w, http.StatusInternalServerError, "внутренняя ошибка")
	}
}

func pathID(r *http.Request, key string) (int64, bool) {
	value, err := strconv.ParseInt(r.PathValue(key), 10, 64)
	return value, err == nil && value > 0
}

func (s *Server) recoverMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				s.log.Error("HTTP panic", "path", r.URL.Path, "panic", recovered)
				writeError(w, http.StatusInternalServerError, "внутренняя ошибка")
			}
		}()
		next.ServeHTTP(w, r)
	})
}
