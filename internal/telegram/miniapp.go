package telegram

import (
	"context"
	"github.com/DuglasAVI/home-scheduler/internal/store"
	"net/url"
	"os"
	"strings"
)

// This private diagnostic is intentionally absent from the shared command menu.
func (w *Worker) miniApp(ctx context.Context, m *Message) (string, error) {
	if !isOwner(m, os.Getenv("SCHEDULER_MONITOR_DIR")) {
		return "", nil
	}
	u, err := url.Parse(strings.TrimSpace(w.publicURL))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || w.botID <= 0 {
		return "Проверьте HTTPS-адрес приложения и подключение бота.", nil
	}
	if err = w.store.SetWorkerState(ctx, store.ProbeKey(m.From.ID), w.botID); err != nil {
		return "", err
	}
	button := map[string]any{"text": "Открыть Mini App", "web_app": map[string]string{"url": u.ResolveReference(&url.URL{Path: "/miniapp/"}).String()}}
	err = w.client.call(ctx, "sendMessage", map[string]any{"chat_id": m.Chat.ID, "text": "Проверка Mini App · один запуск в течение 5 минут. Календарь и покупки не изменятся.", "reply_markup": map[string]any{"inline_keyboard": [][]any{{button}}}}, nil)
	if err != nil {
		return "Не удалось показать кнопку Mini App. Проверьте адрес приложения.", nil
	}
	return "", nil
}
