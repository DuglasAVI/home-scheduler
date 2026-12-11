package telegram

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClientSendMessageAndErrorRedaction(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/getUpdates") {
			var request map[string]any
			_ = json.NewDecoder(r.Body).Decode(&request)
			_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": []any{map[string]any{"update_id": 42}}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": false, "error_code": 429, "description": "Too Many Requests", "parameters": map[string]int{"retry_after": 7}})
	}))
	defer server.Close()
	client := NewClient("secret-token", server.URL)
	updates, err := client.GetUpdates(context.Background(), 0)
	if err != nil || len(updates) != 1 || updates[0].UpdateID != 42 {
		t.Fatalf("unexpected updates %#v, %v", updates, err)
	}
	_, err = client.SendMessage(context.Background(), 123, "test")
	apiErr, ok := err.(*APIError)
	if !ok || apiErr.RetryAfter.Seconds() != 7 {
		t.Fatalf("unexpected error %#v", err)
	}
	if strings.Contains(err.Error(), "secret-token") {
		t.Fatal("bot token leaked into error")
	}
}
