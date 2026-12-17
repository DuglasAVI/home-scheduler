package telegram

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestPollFailureDetails(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(502)
		fmt.Fprint(w, "untrusted gateway response")
	}))
	defer server.Close()
	client := NewClient("private-token", server.URL)
	_, err := client.GetUpdates(context.Background(), 0)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Code != 502 || strings.Contains(err.Error(), "untrusted") {
		t.Errorf("expected safe gateway error, got %v", err)
	}
	ctx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()
	if _, err := client.GetUpdates(ctx, 0); err == nil || err.Error() != "Telegram request timed out" {
		t.Errorf("expected safe timeout, got %v", err)
	}
}

func TestPollRespectsTelegramRetryAfter(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
	defer cancel()
	attempts := make(chan time.Time, 2)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/getMe"):
			fmt.Fprint(w, `{"ok":true,"result":{"id":1,"username":"test_bot"}}`)
		case strings.HasSuffix(r.URL.Path, "/getUpdates"):
			attempts <- time.Now()
			if len(attempts) == 2 {
				cancel()
			}
			w.WriteHeader(429)
			fmt.Fprint(w, `{"ok":false,"error_code":429,"parameters":{"retry_after":5}}`)
		default:
			fmt.Fprint(w, `{"ok":true,"result":true}`)
		}
	}))
	defer server.Close()
	NewWorker(&fakeStore{}, NewClient("token", server.URL), "").pollLoop(ctx)
	if len(attempts) != 2 {
		t.Fatalf("expected a retry, got %d attempts", len(attempts))
	}
	first := <-attempts
	if delay := (<-attempts).Sub(first); delay < 5*time.Second {
		t.Fatalf("retry after %s, Telegram requested 5s", delay)
	}
}
