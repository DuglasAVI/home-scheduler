package ai

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode"

	"github.com/DuglasAVI/home-scheduler/internal/scheduletext"
)

// Problem codes are finite. Neither provider output nor user text can
// become feedback instructions or diagnostic labels.
type Problem string

const (
	ReminderLimit Problem = "reminder_limit"
	Malformed     Problem = "invalid_json_or_schema"
	BadTime       Problem = "invalid_time"
	BadDate       Problem = "invalid_date"
	BadTitle      Problem = "invalid_title_or_notes"
	BadSchedule   Problem = "invalid_schedule"
	BadEdit       Problem = "invalid_edit"
	BadBasket     Problem = "invalid_shopping"
	WrongAction   Problem = "wrong_action"
)

func (p Problem) Error() string { return string(p) }

var corrections = map[Problem]string{
	Malformed:   "Верни ровно один объект JSON по указанной схеме, без лишних полей и разметки.",
	BadTime:     "Неверное время. Используй HH:MM (00:00–23:59). В контексте времени «в 13-30», «в 13.30» и «в 13 30» означают 13:30.",
	BadDate:     "Проверь дату относительно now и weekday. Нужна существующая дата в формате YYYY-MM-DD.",
	BadTitle:    "Укажи название до 160 символов без переносов строк и описание до 600 символов.",
	BadSchedule: "Проверь даты, правила повтора и напоминание. Не добавляй неуказанные поля расписания.",
	BadEdit:     "Для правки укажи query и хотя бы одно изменение из запроса.",
	BadBasket:   "Проверь список товаров, сохрани все позиции. От 1 до 20 непустых названий до 160 символов.",
	WrongAction: "Явно запрошено создание карточки календаря. Проверь тип действия.",
}

func Diagnose(err error) Problem {
	switch {
	case err == nil:
		return "ok"
	case errors.Is(err, ReminderLimit):
		return ReminderLimit
	case errors.Is(err, ErrUnclear):
		return "model_unclear"
	case errors.Is(err, ErrFormat):
		return Malformed
	case errors.Is(err, ErrCalendar):
		return "unknown_calendar"
	case errors.Is(err, ErrDisabled):
		return "disabled"
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return "interrupted"
	}
	var p Problem
	if errors.As(err, &p) && corrections[p] != "" {
		return p
	}
	return "provider_error"
}
func (p Problem) Repairable() bool { return corrections[p] != "" }
func (p Problem) feedback() string {
	if !p.Repairable() {
		return ""
	}
	return "\nПредыдущий ответ не прошёл проверку. " + corrections[p] + " Если исходных данных недостаточно, верни {\"unclear\":true}. Не выдумывай данные."
}

func normalizeClock(s *string) error {
	if *s == "" {
		return nil
	}
	clock, ok := scheduletext.Clock(*s)
	if !ok {
		return BadTime
	}
	*s = clock
	return nil
}

// Validate model fields before resolving names against the family database.
// Real ambiguity (such as two entries with the same title) is not a schema error.
func validateAction(i *Intent) error {
	switch i.Kind {
	case "shopping":
		titles := i.Shopping.Titles
		if len(titles) == 0 || len(titles) > 20 {
			return BadBasket
		}
		for _, title := range titles {
			if strings.TrimSpace(title) == "" || len([]rune(title)) > 160 || strings.ContainsFunc(title, unicode.IsControl) {
				return BadBasket
			}
		}
	case "change":
		e := &i.Change
		if strings.TrimSpace(e.Query) == "" || (e.To == "" && e.Clock == "" && e.Notes == "" && e.Title == "") {
			return BadEdit
		}
		for _, date := range []string{e.From, e.To} {
			if date != "" {
				if d, err := time.Parse(time.DateOnly, date); err != nil || d.Year() < 1 {
					return BadDate
				}
			}
		}
		if len([]rune(e.Title)) > 160 || strings.ContainsFunc(e.Title, unicode.IsControl) || len([]rune(e.Notes)) > 600 {
			return BadTitle
		}
		return normalizeClock(&e.Clock)
	}
	return nil
}
