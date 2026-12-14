package httpapi

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
)

func signedLaunch(priv ed25519.PrivateKey, user int64, now time.Time) string {
	data := url.Values{}
	data.Set("user", fmt.Sprintf(`{"id":%d,"first_name":"Тест"}`, user))
	data.Set("auth_date", strconv.FormatInt(now.Unix(), 10))
	data.Set("query_id", "abc+123")
	data.Set("hash", "unused")
	msg := "987:WebAppData\nauth_date=" + data.Get("auth_date") + "\nquery_id=abc+123\nuser=" + data.Get("user")
	data.Set("signature", base64.URLEncoding.EncodeToString(ed25519.Sign(priv, []byte(msg))))
	return data.Encode()
}
func TestMiniAppSignature(t *testing.T) {
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Unix(1800000000, 0)
	raw := signedLaunch(priv, 42, now)
	l, ok := parseLaunch(raw)
	if !ok || l.owner != 42 || !l.valid(pub, 987, now, now) {
		t.Fatal("valid signed launch rejected")
	}
	if l.valid(pub, 988, now, now) || l.valid(telegramPublicKey, 987, now, now) || l.valid(pub, 987, now, now.Add(301*time.Second)) || l.valid(pub, 987, now, now.Add(-time.Minute)) || l.valid(pub, 987, now.Add(time.Minute), now.Add(time.Minute)) {
		t.Fatal("incorrect bot, key or time accepted")
	}
	for _, bad := range []string{"", raw + "&user=other", raw + "&hash=y", strings.Replace(raw, "abc", "def", 1), raw + "&extra=1"} {
		if parsed, ok := parseLaunch(bad); ok && parsed.valid(pub, 987, now, now) {
			t.Fatal("invalid launch accepted")
		}
	}
}
