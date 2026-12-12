package calendar

import (
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

var (
	ErrValidation = errors.New("проверьте поля записи")
	ErrNotFound   = errors.New("запись или семья не найдена")
	ErrConflict   = errors.New("запись уже изменена другим участником")
	colorPattern  = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
)

func ValidateEntry(in *EntryInput) error {
	in.Title = strings.TrimSpace(in.Title)
	in.Notes = strings.TrimSpace(in.Notes)
	in.StartTime = strings.TrimSpace(in.StartTime)
	if utf8.RuneCountInString(in.Title) == 0 || utf8.RuneCountInString(in.Title) > 160 || utf8.RuneCountInString(in.Notes) > 5000 {
		return ErrValidation
	}
	if _, err := time.Parse("2006-01-02", in.EntryDate); err != nil {
		return ErrValidation
	}
	if in.EndDate == "" {
		in.EndDate = in.EntryDate
	}
	if _, err := time.Parse("2006-01-02", in.EndDate); err != nil || in.EndDate < in.EntryDate || in.CalendarID < 0 || in.EntryDate < "0001-01-01" {
		return ErrValidation
	}
	if in.StartTime != "" {
		if _, err := time.Parse("15:04", in.StartTime); err != nil {
			return ErrValidation
		}
	}
	if in.Kind == "" {
		in.Kind = "task"
	}
	if in.Status == "" {
		in.Status = "open"
	}
	if in.Color == "" {
		in.Color = "#fffcc4"
	}
	if in.Kind != "task" && in.Kind != "event" && in.Kind != "reminder" {
		return ErrValidation
	}
	if in.Status != "open" && in.Status != "done" {
		return ErrValidation
	}
	if !colorPattern.MatchString(in.Color) {
		return ErrValidation
	}
	return nil
}

func ValidateFamily(name, timezone, background string) error {
	if strings.TrimSpace(name) == "" || utf8.RuneCountInString(strings.TrimSpace(name)) > 80 {
		return ErrValidation
	}
	if _, err := time.LoadLocation(timezone); err != nil {
		return ErrValidation
	}
	switch background {
	case "metal", "cream", "sage":
		return nil
	default:
		return ErrValidation
	}
}

func ValidateClock(value string) error {
	_, err := time.Parse("15:04", value)
	return err
}
