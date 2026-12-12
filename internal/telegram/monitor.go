package telegram

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Only the operator's private chat may see the host snapshot.
// Both files are supplied by the host through a read-only mount.
func privateCommand(m *Message, cmd, dir string, now time.Time) string {
	if m.Chat.Type != "private" || m.SenderChat != nil || m.From.IsBot || m.From.ID <= 0 || m.From.ID != m.Chat.ID {
		return ""
	}
	if cmd == "/id" {
		return fmt.Sprintf("Ваш Telegram ID — %d", m.From.ID)
	}
	if cmd != "/service" || dir == "" {
		return ""
	}
	owner, err := os.ReadFile(filepath.Join(dir, "owner"))
	if err != nil || strings.TrimSpace(string(owner)) != strconv.FormatInt(m.From.ID, 10) {
		return ""
	}
	file := filepath.Join(dir, "status")
	info, err := os.Stat(file)
	if err == nil && info.Size() <= 12000 && now.Sub(info.ModTime()) < 3*time.Minute {
		if data, err := os.ReadFile(file); err == nil && len(data) > 0 {
			return string(data)
		}
	}
	return "Нет свежих данных мониторинга. Проверьте scheduler-monitor.timer на сервере."
}
