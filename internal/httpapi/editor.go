package httpapi

import (
	"database/sql"
	_ "embed"
	"encoding/hex"
	"errors"
	"net/http"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/store"
)

//go:embed miniapp/editor.html
var editorHTML []byte

//go:embed miniapp/editor.js
var editorJS []byte

func editorPage(w http.ResponseWriter, _ *http.Request) { miniPage(w, editorHTML) }
func editorScript(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(editorJS)
}

// Check Telegram on every operation. This endpoint neither accepts the
// calendar session as proof nor grants a session for other endpoints.
func (s *Server) editor(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	r.Body = http.MaxBytesReader(w, r.Body, 65536)
	var in struct {
		InitData, Handle, Action string
		Edit                     *store.Edit
	}
	if !decode(w, r, &in) {
		return
	}
	deny := func() {
		writeError(w, 403, "Черновик недоступен. Откройте его заново из личного чата с ботом.")
	}
	l, ok := parseLaunch(in.InitData)
	if _, err := hex.DecodeString(in.Handle); !ok || err != nil || len(in.Handle) != 32 {
		deny()
		return
	}
	ctx := r.Context()
	e, err := s.store.Editor(ctx, l.owner, in.Handle)
	if errors.Is(err, sql.ErrNoRows) {
		deny()
		return
	}
	if err != nil {
		s.serviceError(w, err)
		return
	}
	if !l.valid(telegramPublicKey, e.Bot, e.Issued, time.Now()) {
		deny()
		return
	}
	switch in.Action {
	case "open":
		var view store.EditorView
		view, err = s.store.EditorView(ctx, e)
		if err == nil {
			writeJSON(w, 200, view)
			return
		}
	case "save":
		if in.Edit == nil {
			writeError(w, 400, "Заполните черновик")
			return
		}
		err = s.store.SubmitEditor(ctx, e, in.Edit)
	case "cancel":
		err = s.store.SubmitEditor(ctx, e, nil)
	default:
		writeError(w, 400, "Неизвестное действие")
		return
	}
	if errors.Is(err, sql.ErrNoRows) {
		deny()
		return
	}
	if err != nil {
		s.serviceError(w, err)
		return
	}
	writeJSON(w, 200, map[string]bool{"ok": true})
}
