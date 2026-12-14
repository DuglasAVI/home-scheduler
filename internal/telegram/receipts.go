package telegram

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Only the worker has the bot token. A restart between commit and edit
// leaves a durable receipt, without ever repeating the calendar write.
func (w *Worker) receiptLoop(ctx context.Context) {
	ticker := time.NewTicker(3 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := w.deliverReceipts(ctx); err != nil {
				w.log.Warn("Telegram draft receipt pending")
			}
		}
	}
}
func (w *Worker) deliverReceipts(ctx context.Context) error {
	for i := 0; i < 8; i++ {
		r, err := w.assistant.db.NextReceipt(ctx, w.botID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		call, cancel := context.WithTimeout(ctx, 10*time.Second)
		err = w.client.call(call, "editMessageText", map[string]any{"chat_id": r.Chat, "message_id": r.Message, "text": r.Status, "link_preview_options": map[string]bool{"is_disabled": true}, "reply_markup": map[string]any{"inline_keyboard": [][]any{}}}, nil)
		cancel()
		if err != nil {
			return err
		}
		if err = w.assistant.db.ClearReceipt(ctx, w.botID, r); err != nil {
			return err
		}
	}
	return nil
}
