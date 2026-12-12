package telegram

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/DuglasAVI/home-scheduler/internal/calendar"
)

func TestFormatPublication(t *testing.T) {
	entries := []calendar.Entry{
		{Title: "Купить молоко", EntryDate: "2026-12-14", StartTime: "18:00", Status: "open"},
		{Title: "Позвонить бабушке", EntryDate: "2026-12-15", Status: "done"},
	}
	daily, err := FormatPublication(entries[:1], "daily", "2026-12-14", "https://192.0.2.1")
	if err != nil || !strings.Contains(daily, "18:00 — Купить молоко") || !strings.Contains(daily, "понедельник") {
		t.Fatalf("unexpected daily message:\n%s\nerror: %v", daily, err)
	}
	weekly, err := FormatPublication(entries, "weekly", "2026-12-14", "")
	if err != nil || !strings.Contains(weekly, "14 декабря — 20 декабря") || !strings.Contains(weekly, "[выполнено]") {
		t.Fatalf("unexpected weekly message:\n%s\nerror: %v", weekly, err)
	}
}

func TestSplitMessagePreservesCyrillic(t *testing.T) {
	text := strings.Repeat("Строка с русским текстом\n", 50)
	parts := SplitMessage(text, 100)
	if len(parts) < 2 {
		t.Fatal("message was not split")
	}
	for _, part := range parts {
		if !utf8.ValidString(part) || utf8.RuneCountInString(part) > 100 {
			t.Fatalf("invalid part: %q", part)
		}
	}
}

func TestPublicationSpansWeek(t *testing.T) {
	text, err := FormatPublication([]calendar.Entry{{Title: "Гости", EntryDate: "2026-12-12", EndDate: "2026-12-16"}}, "weekly", "2026-12-14", "")
	if err != nil || !strings.Contains(text, "понедельник, 14 декабря") || !strings.Contains(text, "Гости (12 декабря — 16 декабря)") {
		t.Fatalf("%s %v", text, err)
	}
}
