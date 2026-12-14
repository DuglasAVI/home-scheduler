package httpapi

import (
	"crypto/ed25519"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// https://core.telegram.org/bots/webapps#validating-data-for-third-party-use
var telegramPublicKey, _ = hex.DecodeString("e7bf03a2fa4602af4580703d88dda5bb59f32ed8b02a56c187fe7d34caed242d")

//go:embed miniapp/index.html
var probeHTML []byte

//go:embed miniapp/probe.js
var probeJS []byte

func miniAppPage(w http.ResponseWriter, _ *http.Request) { miniPage(w, probeHTML) }
func miniPage(w http.ResponseWriter, data []byte) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self' https://telegram.org; style-src 'unsafe-inline'; connect-src 'self'; base-uri 'none'; form-action 'none'")
	w.Write(data)
}

func miniAppScript(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Write(probeJS)
}

type launch struct {
	owner     int64
	date      int64
	signature []byte
	fields    []string
}

// The user ID is only a lookup hint until the signature has been checked.
func parseLaunch(raw string) (launch, bool) {
	var l launch
	data, err := url.ParseQuery(raw)
	if err != nil {
		return l, false
	}
	var user struct {
		ID int64 `json:"id"`
	}
	if json.Unmarshal([]byte(data.Get("user")), &user) != nil || user.ID <= 0 {
		return l, false
	}
	l.owner = user.ID
	l.date, err = strconv.ParseInt(data.Get("auth_date"), 10, 64)
	if err != nil {
		return l, false
	}
	l.signature, err = base64.RawURLEncoding.DecodeString(strings.TrimRight(data.Get("signature"), "="))
	if err != nil || len(l.signature) != ed25519.SignatureSize {
		return l, false
	}
	for k, values := range data {
		if k == "" || len(values) != 1 || strings.ContainsAny(k, "\r\n=") || strings.ContainsAny(values[0], "\r\n") {
			return l, false
		}
		if k != "hash" && k != "signature" {
			l.fields = append(l.fields, k+"="+values[0])
		}
	}
	sort.Strings(l.fields)
	return l, true
}

func (l launch) valid(key ed25519.PublicKey, bot int64, issued, now time.Time) bool {
	if bot <= 0 || l.date < issued.Unix()-10 || l.date < now.Unix()-300 || l.date > now.Unix()+10 {
		return false
	}
	signed := strconv.FormatInt(bot, 10) + ":WebAppData\n" + strings.Join(l.fields, "\n")
	return ed25519.Verify(key, []byte(signed), l.signature)
}

func (s *Server) miniAppProbe(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	r.Body = http.MaxBytesReader(w, r.Body, 16384)
	var in struct{ InitData string }
	if !decode(w, r, &in) {
		return
	}
	l, ok := parseLaunch(in.InitData)
	if ok {
		bot, issued, err := s.store.PendingProbe(r.Context(), l.owner)
		if err == nil && l.valid(telegramPublicKey, bot, issued, time.Now()) && s.store.ConsumeProbe(r.Context(), l.owner, issued) == nil {
			writeJSON(w, 200, map[string]bool{"ok": true})
			return
		}
	}
	writeError(w, 403, "Запуск не подтверждён")
}
