package telegram

import (
	"context"
	"errors"
	"fmt"
	"github.com/DuglasAVI/home-scheduler/internal/calendar"
	"time"
)

func reminderTime(e calendar.Entry, location *time.Location) (time.Time, time.Time, error) {
	clock := e.StartTime
	if clock == "" {
		clock = "09:00"
	}
	start, err := time.ParseInLocation("2006-01-02 15:04", e.EntryDate+" "+clock, location)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	return start, start.Add(-time.Duration(*e.RemindMinutes) * time.Minute), nil
}

func (w *Worker) reminders(ctx context.Context) {
	chats, err := w.store.ReminderChats(ctx)
	if err != nil {
		w.log.Error("load reminder chats", "error", err)
		return
	}
	now := w.now()
	var family int64
	var entries []calendar.Entry
	for _, chat := range chats {
		loc, err := time.LoadLocation(chat.Timezone)
		if err != nil {
			continue
		}
		if chat.FamilyID != family {
			entries, err = w.store.ListEntries(ctx, chat.FamilyID, now.Add(-10*time.Minute).In(loc).Format(time.DateOnly), now.Add(7*24*time.Hour).In(loc).Format(time.DateOnly))
			if err != nil {
				w.log.Error("load reminders", "error", err)
				continue
			}
			family = chat.FamilyID
		}
		for _, e := range entries {
			if e.RemindMinutes == nil || e.CalendarID != 0 && !chat.IncludePersonal {
				continue
			}
			start, due, err := reminderTime(e, loc)
			if err != nil || due.After(now) || now.Sub(due) >= 10*time.Minute {
				continue
			}
			claimed, err := w.store.ClaimReminder(ctx, chat.ID, e.ID, e.Version, due, now)
			if err != nil {
				w.log.Error("claim reminder", "error", err)
				continue
			}
			if !claimed {
				continue
			}
			text := fmt.Sprintf("🔔 %s\n%s в %s (%s)", e.Title, humanDate(start), start.Format("15:04"), chat.Timezone)
			if e.StartTime == "" {
				text = "🔔 " + e.Title + "\n" + humanDate(start) + " · весь день"
			}
			if w.publicURL != "" {
				text += "\n" + w.publicURL
			}
			_, err = w.client.SendMessage(ctx, chat.ChatID, text)
			var retry *time.Time
			if err != nil {
				w.log.Error("send reminder", "entry", e.ID, "error", err)
				var api *APIError
				delay := time.Minute
				if errors.As(err, &api) && api.RetryAfter > delay {
					delay = api.RetryAfter
				}
				next := now.Add(delay)
				if api == nil || api.Code >= 500 || api.Code == 429 {
					retry = &next
				}
			}
			if err := w.store.FinishReminder(ctx, chat.ID, e.ID, due, retry); err != nil {
				w.log.Error("finish reminder", "error", err)
			}
		}
	}
}
