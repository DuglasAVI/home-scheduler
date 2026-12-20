package telegram

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/calendar"
	"github.com/DuglasAVI/home-scheduler/internal/store"
)

type Store interface {
	ReminderChats(context.Context) ([]store.TelegramBinding, error)
	ClaimReminder(context.Context, int64, int64, int, time.Time, time.Time) (bool, error)
	FinishReminder(context.Context, int64, int64, time.Time, *time.Time) error
	TelegramBinding(context.Context, int64) (store.TelegramBinding, error)
	DisconnectTelegramChat(context.Context, int64, int64) error
	EnabledTelegramChats(ctx context.Context) ([]calendar.TelegramSettings, error)
	CreatePublication(ctx context.Context, chatRowID int64, kind, localDate string) (bool, error)
	ResetStaleSending(ctx context.Context) error
	DuePublications(ctx context.Context, now time.Time) ([]store.Publication, error)
	ClaimPublication(ctx context.Context, job store.Publication) (bool, error)
	RecordPublicationPart(ctx context.Context, job store.Publication, payload string, messageID int64, last bool) error
	MarkPublicationSkipped(ctx context.Context, job store.Publication, payload string) error
	MarkPublicationFailed(ctx context.Context, job store.Publication, message string, retryAfter time.Duration, final bool) error
	ListEntries(ctx context.Context, familyID int64, from, to string) ([]calendar.Entry, error)
	ConnectTelegramChat(ctx context.Context, code string, chatID int64, title string) error
	WorkerState(ctx context.Context, key string) (int64, error)
	SetWorkerState(ctx context.Context, key string, value int64) error
}

type Worker struct {
	assistant *assistant
	botID     int64
	username  string
	pending   map[int64]disconnectRequest // accessed only by the polling loop
	store     Store
	client    *Client
	publicURL string
	log       *slog.Logger
	now       func() time.Time
}

func NewWorker(store Store, client *Client, publicURL string) *Worker {
	return &Worker{pending: make(map[int64]disconnectRequest), store: store, client: client, publicURL: publicURL, log: slog.Default(), now: time.Now}
}

// SetNow replaces the clock in deterministic integration tests.
func (w *Worker) SetNow(now func() time.Time) {
	w.now = now
}

func (w *Worker) Run(ctx context.Context) error {
	go w.pollLoop(ctx)
	return w.scheduleLoop(ctx)
}

func (w *Worker) scheduleLoop(ctx context.Context) error {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for {
		w.RunOnce(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-ticker.C:
		}
	}
}

// RunOnce schedules and processes all publications due at the current instant.
func (w *Worker) RunOnce(ctx context.Context) {
	if err := w.store.ResetStaleSending(ctx); err != nil {
		w.log.Error("recover stale publications", "error", err)
	}
	if w.assistant != nil {
		w.maintainAI(ctx)
	}
	w.reminders(ctx)
	w.scheduleDue(ctx)
	w.processDue(ctx)
	if err := w.store.SetWorkerState(ctx, "heartbeat", w.now().Unix()); err != nil {
		w.log.Error("heartbeat", "error", err)
	}
}

func (w *Worker) scheduleDue(ctx context.Context) {
	chats, err := w.store.EnabledTelegramChats(ctx)
	if err != nil {
		w.log.Error("list Telegram chats", "error", err)
		return
	}
	for _, chat := range chats {
		location, err := time.LoadLocation(chat.Timezone)
		if err != nil {
			w.log.Error("invalid chat timezone", "chat_id", chat.ChatID, "timezone", chat.Timezone)
			continue
		}
		local := w.now().In(location)
		date := local.Format("2006-01-02")
		clock := local.Format("15:04")
		if chat.DailyEnabled && clock >= chat.DailyTime {
			if _, err := w.store.CreatePublication(ctx, chat.ID, "daily", date); err != nil {
				w.log.Error("create daily publication", "error", err)
			}
		}
		if chat.WeeklyEnabled && local.Weekday() == time.Monday && clock >= chat.WeeklyTime {
			if _, err := w.store.CreatePublication(ctx, chat.ID, "weekly", date); err != nil {
				w.log.Error("create weekly publication", "error", err)
			}
		}
	}
}

func (w *Worker) processDue(ctx context.Context) {
	jobs, err := w.store.DuePublications(ctx, w.now())
	if err != nil {
		w.log.Error("list due publications", "error", err)
		return
	}
	for _, job := range jobs {
		if err := w.process(ctx, job); err != nil {
			w.log.Error("publish schedule", "publication_id", job.ID, "error", err)
		}
	}
}

func (w *Worker) process(ctx context.Context, job store.Publication) error {
	if claimed, err := w.store.ClaimPublication(ctx, job); err != nil || !claimed {
		return err
	}
	from := job.LocalDate
	to := from
	if job.Kind == "weekly" {
		date, _ := time.Parse("2006-01-02", from)
		to = date.AddDate(0, 0, 6).Format("2006-01-02")
	}
	entries, err := w.scheduleEntries(ctx, job.FamilyID, from, to, job.IncludePersonal)
	if err != nil {
		return w.fail(ctx, job, err)
	}
	text, err := FormatPublication(entries, job.Kind, job.LocalDate, w.publicURL)
	if err != nil {
		return w.fail(ctx, job, err)
	}
	const partLimit = 3500
	parts := SplitMessage(text, partLimit)
	if job.SentParts > 0 {
		// Respect current calendar visibility on retry. Never blindly skip a
		// different prefix or replay private data from an outdated snapshot.
		previous := SplitMessage(job.Payload, partLimit)
		n := job.SentParts
		if n >= len(parts) || n >= len(previous) || !slices.Equal(previous[:n], parts[:n]) {
			return w.store.MarkPublicationFailed(ctx, job, "schedule changed after partial delivery", 0, true)
		}
	} else if len(entries) == 0 && job.SkipEmpty {
		return w.store.MarkPublicationSkipped(ctx, job, text)
	}
	for job.SentParts < len(parts) {
		id, err := w.client.SendMessage(ctx, job.ChatID, parts[job.SentParts])
		if err != nil {
			return w.fail(ctx, job, err)
		}
		if err := w.store.RecordPublicationPart(ctx, job, text, id, job.SentParts+1 == len(parts)); err != nil {
			return err
		}
		job.SentParts++
	}
	return nil
}

func (w *Worker) fail(ctx context.Context, job store.Publication, err error) error {
	retry := time.Minute << min(job.Attempts, 4)
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.RetryAfter > 0 {
		retry = apiErr.RetryAfter
	}
	final := job.Attempts+1 >= 5
	// Permanent client errors will not be fixed by another request.
	if errors.As(err, &apiErr) && apiErr.Code >= 400 && apiErr.Code < 500 && apiErr.Code != 429 {
		final = true
	}
	if markErr := w.store.MarkPublicationFailed(ctx, job, err.Error(), retry, final); markErr != nil {
		return markErr
	}
	return err
}

func (w *Worker) pollLoop(ctx context.Context) {
	for ctx.Err() == nil {
		if err := w.setupCommands(ctx); err == nil {
			break
		} else {
			w.log.Error("initialize Telegram commands", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(10 * time.Second):
		}
	}
	if w.assistant != nil && w.botID > 0 {
		go w.receiptLoop(ctx)
		go w.inboxLoop(ctx, false)
		for i := 0; i < 2; i++ {
			go w.inboxLoop(ctx, true)
		}
	}
	var offset int64
	for ctx.Err() == nil {
		saved, err := w.store.WorkerState(ctx, "telegram_update_offset")
		if err == nil {
			offset = saved
			break
		}
		w.log.Error("read Telegram offset", "error", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
	for ctx.Err() == nil {
		updates, err := w.client.GetUpdates(ctx, offset)
		if err != nil {
			if ctx.Err() == nil {
				w.log.Error("poll Telegram", "error", err)
				delay := 3 * time.Second
				var apiErr *APIError
				if errors.As(err, &apiErr) && apiErr.RetryAfter > delay {
					delay = apiErr.RetryAfter
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(delay):
				}
			}
			continue
		}
		if err := w.store.SetWorkerState(ctx, "telegram_poll", w.now().Unix()); err != nil {
			w.log.Error("save poll time", "error", err)
		}
		for _, update := range updates {
			if err := w.acceptUpdate(ctx, update); err != nil {
				w.log.Error("persist Telegram update")
				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Second):
				}
				break
			}
			offset = update.UpdateID + 1
		}
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
