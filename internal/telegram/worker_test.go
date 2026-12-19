package telegram

import (
	"context"
	"testing"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/calendar"
	"github.com/DuglasAVI/home-scheduler/internal/store"
)

type scheduledJob struct {
	chatID int64
	kind   string
	date   string
}

type fakeStore struct {
	Store
	chats []calendar.TelegramSettings
	jobs  []scheduledJob
}

func (f *fakeStore) EnabledTelegramChats(context.Context) ([]calendar.TelegramSettings, error) {
	return f.chats, nil
}
func (f *fakeStore) CreatePublication(_ context.Context, chatID int64, kind, date string) (bool, error) {
	f.jobs = append(f.jobs, scheduledJob{chatID: chatID, kind: kind, date: date})
	return true, nil
}
func (f *fakeStore) ResetStaleSending(context.Context) error { return nil }
func (f *fakeStore) DuePublications(context.Context, time.Time) ([]store.Publication, error) {
	return nil, nil
}
func (f *fakeStore) ClaimPublication(context.Context, store.Publication) (bool, error) {
	return true, nil
}
func (f *fakeStore) RecordPublicationPart(context.Context, store.Publication, string, int64, bool) error {
	return nil
}
func (f *fakeStore) MarkPublicationSkipped(context.Context, store.Publication, string) error {
	return nil
}
func (f *fakeStore) MarkPublicationFailed(context.Context, store.Publication, string, time.Duration, bool) error {
	return nil
}
func (f *fakeStore) ListEntries(context.Context, int64, string, string) ([]calendar.Entry, error) {
	return nil, nil
}
func (f *fakeStore) ConnectTelegramChat(context.Context, string, int64, string) error { return nil }
func (f *fakeStore) WorkerState(context.Context, string) (int64, error)               { return 0, nil }
func (f *fakeStore) SetWorkerState(context.Context, string, int64) error              { return nil }

func TestScheduleDueDailyAndMondayWeekly(t *testing.T) {
	fake := &fakeStore{chats: []calendar.TelegramSettings{{
		ID: 11, DailyEnabled: true, DailyTime: "08:00", WeeklyEnabled: true,
		WeeklyTime: "09:00", Timezone: "Europe/Moscow",
	}}}
	worker := NewWorker(fake, nil, "")
	worker.now = func() time.Time { return time.Date(2026, 12, 14, 9, 30, 0, 0, time.FixedZone("MSK", 3*3600)) }
	worker.scheduleDue(context.Background())
	if len(fake.jobs) != 2 || fake.jobs[0].kind != "daily" || fake.jobs[1].kind != "weekly" || fake.jobs[0].date != "2026-12-14" {
		t.Fatalf("unexpected jobs: %#v", fake.jobs)
	}
}

func TestScheduleDueRespectsTimeAndWeekday(t *testing.T) {
	fake := &fakeStore{chats: []calendar.TelegramSettings{{
		ID: 11, DailyEnabled: true, DailyTime: "08:00", WeeklyEnabled: true,
		WeeklyTime: "08:00", Timezone: "Europe/Moscow",
	}}}
	worker := NewWorker(fake, nil, "")
	worker.now = func() time.Time { return time.Date(2026, 12, 15, 7, 59, 0, 0, time.FixedZone("MSK", 3*3600)) }
	worker.scheduleDue(context.Background())
	if len(fake.jobs) != 0 {
		t.Fatalf("unexpected jobs: %#v", fake.jobs)
	}
}
