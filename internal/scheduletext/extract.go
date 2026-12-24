package scheduletext

import (
	"strings"
	"time"
	"unicode"
)

// Parts retains partial information for clarification. A proposal needs one
// date and either one clock or a title with no unresolved time expressions.
type Parts struct {
	Title, Date, Time                                                string
	MultipleDays, MultipleTimes, InvalidTime, InvalidDate, Qualified bool
	monthDay, dateContext                                            bool
}

func (p Parts) Complete() bool {
	if p.Date == "" || p.Title == "" || p.MultipleDays || p.MultipleTimes || p.InvalidTime || p.InvalidDate || p.Qualified {
		return false
	}
	return p.Time != "" || plainDayTitle(p.Title)
}

// An unresolved time must not silently become an all-day event.
func plainDayTitle(title string) bool {
	if !strings.ContainsFunc(title, unicode.IsLetter) || strings.ContainsFunc(title, unicode.IsDigit) || strings.ContainsAny(title, "?:–—") {
		return false
	}
	for _, word := range strings.Fields(strings.ToLower(title)) {
		switch strings.Trim(word, ".,!") {
		case "в", "во", "к", "с", "со", "по", "между", "полдень", "полночь":
			return false
		}
	}
	return true
}

type words []string

func (w words) token(i int) string {
	if i < 0 || i >= len(w) {
		return ""
	}
	return strings.ToLower(strings.Trim(w[i], ",.!?"))
}
func digits(s string) bool { return s != "" && strings.Trim(s, "0123456789") == "" }

// A building or class number after "в" can resemble a bare hour.
// Restrict this check to whole hours: "в 13:30 дом культуры" is unambiguous.
func (w words) bareHourAt(i int) bool {
	next := w.token(i + 1)
	switch next {
	case "класс", "классе", "школу", "школе", "дом", "доме", "кабинет", "кабинете", "квартиру", "квартире":
		return false
	}
	return w.token(i-1) == "в" && !digits(strings.TrimLeft(next, "-–—"))
}

// Return the width even for a malformed time such as "в 25:80".
func (w words) clockAt(i int, clockContext bool) (string, int) {
	tok := w.token(i)
	inTime := w.token(i-1) == "в"
	n := 1
	if digits(tok) && len(tok) <= 2 && (inTime || clockContext) {
		next := w.token(i + 1)
		switch {
		case w[i] == tok && len(next) == 2 && digits(next) && months[w.token(i+2)] == 0:
			tok += " " + next
			n++
		case w.bareHourAt(i):
			// A bare hour requires "в". Never truncate malformed minutes.
			tok += ":00"
		default:
			return "", 0
		}
	}
	pos := len(tok) - 3
	if pos < 1 || pos > 2 || !digits(tok[:pos]) || !digits(tok[pos+1:]) {
		return "", 0
	}
	if tok[pos] != ':' && (!strings.ContainsRune("-. ", rune(tok[pos])) || (!inTime && !clockContext)) {
		return "", 0
	}
	if quantityUnit(w.token(i + n)) {
		return "", 0
	}
	value, _ := Clock(tok)
	return value, n
}

func quantityUnit(unit string) bool {
	switch unit {
	case "руб", "рубль", "рубля", "рублей", "р", "₽", "коп", "кг", "г", "мл", "л", "шт", "штук", "см", "мм", "м", "км", "раз", "раза", "часов", "минут", "человек", "лет", "дней", "%":
		return true
	}
	return false
}

// Duration words can be separate or attached to the number ("30мин").
// Only interpret "день" as a duration after a preposition, not in "день рождения".
func (w words) durationAt(i int) bool {
	word := w.token(i)
	switch strings.TrimLeft(word, "0123456789") {
	case "мин", "минута", "минуту", "минуты", "минут", "ч", "час", "часа", "часов", "полчаса", "дней", "сутки", "недель":
		return true
	case "день", "неделю", "д", "нед":
		for _, prev := range []string{w.token(i - 1), w.token(i - 2)} {
			if prev == "на" || prev == "за" {
				return true
			}
		}
	}
	return false
}

func Extract(text string, now time.Time) Parts {
	w := words(strings.Fields(text))
	var p Parts
	var title []string
	dayEnd := -1
	for i := 0; i < len(w); {
		word := w.token(i)
		prev := w.token(i - 1)
		// Keep relative qualifiers and parts of day with the schedule.
		// In particular, "в 8-30 вечера" does not mean 08:30.
		// An explicit year in an unusual position needs full interpretation.
		if _, size := w.yearAt(i); size > 0 {
			p.dateContext = true
		}
		if w.durationAt(i) {
			p.Qualified = true
		}
		switch word {
		case "год", "года", "году", "лет", "прошлого", "прошлом", "прошедшего", "будущего", "следующего", "назад", "вчера", "позавчера":
			p.dateContext = true
		case "за":
			// A leading "за" after removing a reminder command indicates an
			// offset. Allow ordinary phrases such as "прийти за посылкой".
			if i == 0 || digits(w.token(i+1)) {
				p.Qualified = true
			}
		case "заранее", "момент",
			"-", "–", "—", "утра", "дня", "вечера", "ночи", "утром", "днем", "днём", "вечером", "ночью",
			"недели", "неделе", "следующую", "следующий", "следующее", "эту", "этот", "это",
			"через", "после", "до", "примерно", "около", "позже", "раньше", "или", "либо", "не":
			p.Qualified = true
		}
		clockContext := i == dayEnd || (p.Time != "" && (prev == "или" || prev == "либо"))
		date := Day(word, now)
		n := 1
		if date == "" {
			if value, width := w.monthDayAt(i, clockContext, now); width > 0 {
				if value == "" {
					p.InvalidDate = true
					i += width
					continue
				}
				date, n = value, width
				p.monthDay = true
			}
		} else if strings.ContainsAny(word, ".-") {
			p.monthDay = true
		}
		if date != "" {
			p.MultipleDays = p.Date != ""
			p.Date = date
			dayEnd = i + n
		} else if clock, width := w.clockAt(i, clockContext); width > 0 {
			// Numeric expressions like "3 в 1" are ambiguous even with a date.
			if width == 1 && i-1 != dayEnd && prev == "в" && digits(word) && digits(w.token(i-2)) {
				p.Qualified = true
			}
			if clock == "" {
				p.InvalidTime = true
			}
			p.MultipleTimes = p.MultipleTimes || p.Time != ""
			p.Time = clock
			n = width
		} else {
			title = append(title, w[i])
			i++
			continue
		}
		switch prev {
		case "в", "во", "на":
			if (prev == "на" || prev == "во") && date == "" {
				p.Qualified = true
			}
			if len(title) > 0 {
				title = title[:len(title)-1]
			}
		case "к", "до", "после", "перед", "от", "с", "со", "за", "между", "около", "примерно", "раньше", "позже", "по", "или", "не":
			p.Qualified = true
			if date != "" {
				p.dateContext = true
			}
		}
		// Commas bracketing the removed schedule are not part of the title.
		if len(title) > 0 && strings.HasSuffix(w[i+n-1], ",") {
			title[len(title)-1] = strings.TrimSuffix(title[len(title)-1], ",")
		}
		i += n
	}
	if p.monthDay && p.dateContext {
		p.Qualified = true
	}
	p.Title = strings.Trim(strings.Join(title, " "), " ,")
	return p
}
