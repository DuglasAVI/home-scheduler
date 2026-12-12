package telegram

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPrivateService(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	m := Message{From: User{ID: 42}, Chat: Chat{ID: 42, Type: "private"}}
	if privateCommand(&m, "/service", dir, now) != "" {
		t.Fatal("unconfigured")
	}
	for name, value := range map[string]string{"owner": "42\n", "status": "private"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	if privateCommand(&m, "/service", dir, now) != "private" {
		t.Fatal("owner denied")
	}
	if privateCommand(&m, "/service", dir, now.Add(time.Hour)) == "private" {
		t.Fatal("stale")
	}
	for _, bad := range []Message{
		{From: User{ID: 43}, Chat: Chat{ID: 43, Type: "private"}},
		{From: User{ID: 42}, Chat: Chat{ID: 43, Type: "private"}},
		{From: User{ID: 42}, Chat: Chat{ID: 42, Type: "group"}},
		{From: User{ID: 42}, Chat: Chat{ID: 42, Type: "private"}, SenderChat: &Chat{}},
		{From: User{ID: 42, IsBot: true}, Chat: Chat{ID: 42, Type: "private"}},
	} {
		if privateCommand(&bad, "/service", dir, now) != "" {
			t.Fatal("unauthorized")
		}
	}
}
