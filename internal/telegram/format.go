package telegram

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/DuglasAVI/home-scheduler/internal/calendar"
)

var months = [...]string{"", "января", "февраля", "марта", "апреля", "мая", "июня", "июля", "августа", "сентября", "октября", "ноября", "декабря"}
var weekdays = [...]string{"воскресенье", "понедельник", "вторник", "среда", "четверг", "пятница", "суббота"}

func humanDate(date time.Time) string {
	return fmt.Sprintf("%d %s", date.Day(), months[int(date.Month())])
}

func FormatPublication(entries []calendar.Entry, kind, localDate, publicURL string) (string, error) {
	date, err := time.Parse("2006-01-02", localDate)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if kind == "weekly" {
		end := date.AddDate(0, 0, 6)
		fmt.Fprintf(&b, "Дела на неделю, %s — %s\n", humanDate(date), humanDate(end))
	} else if kind == "tomorrow" {
		fmt.Fprintf(&b, "Дела на завтра, %s, %s\n", humanDate(date), weekdays[int(date.Weekday())])
	} else {
		fmt.Fprintf(&b, "Дела на сегодня, %s, %s\n", humanDate(date), weekdays[int(date.Weekday())])
	}
	if len(entries) == 0 {
		b.WriteString("\nДел нет.\n")
	}
	currentDay := ""
	for _, entry := range entries {
		displayDay := entry.EntryDate
		if displayDay < localDate {
			displayDay = localDate
		}
		if kind == "weekly" && displayDay != currentDay {
			day, _ := time.Parse("2006-01-02", displayDay)
			fmt.Fprintf(&b, "\n%s, %s\n", weekdays[int(day.Weekday())], humanDate(day))
			currentDay = displayDay
		}
		b.WriteString("\n")
		if entry.StartTime != "" {
			b.WriteString(entry.StartTime + " — ")
		} else {
			b.WriteString("• ")
		}
		b.WriteString(entry.Title)
		if entry.EndDate > entry.EntryDate {
			start, _ := time.Parse("2006-01-02", entry.EntryDate)
			end, _ := time.Parse("2006-01-02", entry.EndDate)
			fmt.Fprintf(&b, " (%s — %s)", humanDate(start), humanDate(end))
		}
		if entry.Status == "done" {
			b.WriteString(" [выполнено]")
		}
		b.WriteString("\n")
	}
	if publicURL != "" {
		b.WriteString("\nОткрыть расписание: ")
		b.WriteString(strings.TrimRight(publicURL, "/"))
		b.WriteString("\n")
	}
	return strings.TrimSpace(b.String()), nil
}

func SplitMessage(text string, limit int) []string {
	if limit < 100 {
		limit = 100
	}
	if utf8.RuneCountInString(text) <= limit {
		return []string{text}
	}
	var parts []string
	for utf8.RuneCountInString(text) > limit {
		runes := []rune(text)
		cut := limit
		for index := limit - 1; index >= limit/2; index-- {
			if runes[index] == '\n' {
				cut = index
				break
			}
		}
		part := strings.TrimSpace(string(runes[:cut]))
		if part != "" {
			parts = append(parts, part)
		}
		text = strings.TrimSpace(string(runes[cut:]))
	}
	if text != "" {
		parts = append(parts, text)
	}
	return parts
}
