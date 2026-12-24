package scheduletext

import (
	"strings"
	"time"
)

// Parts retains partial information for clarification. Only a single,
// unqualified date and time can be used to build a local proposal.
type Parts struct {
	Title, Date, Time                                   string
	MultipleDays, MultipleTimes, InvalidTime, Qualified bool
}

func (p Parts) Complete() bool {
	return p.Date != "" && p.Time != "" && p.Title != "" && !p.MultipleDays && !p.MultipleTimes && !p.InvalidTime && !p.Qualified
}

type words []string

func (w words) token(i int) string {
	if i < 0 || i >= len(w) {
		return ""
	}
	return strings.ToLower(strings.Trim(w[i], ",.!?"))
}
func digits(s string) bool { return s != "" && strings.Trim(s, "0123456789") == "" }

// Return the width even for a malformed time such as "в 25:80".
func (w words) clockAt(i int, clockContext bool) (string, int) {
	tok := w.token(i)
	inTime := w.token(i-1) == "в"
	n := 1
	if digits(tok) && len(tok) <= 2 && (inTime || clockContext) && w[i] == tok && len(w.token(i+1)) == 2 && digits(w.token(i+1)) {
		tok += " " + w.token(i+1)
		n++
	}
	pos := len(tok) - 3
	if pos < 1 || pos > 2 || !digits(tok[:pos]) || !digits(tok[pos+1:]) {
		return "", 0
	}
	if tok[pos] != ':' && (!strings.ContainsRune("-. ", rune(tok[pos])) || (!inTime && !clockContext)) {
		return "", 0
	}
	switch w.token(i + n) {
	case "руб", "рублей", "р", "₽", "коп", "кг", "г", "мл", "л", "шт", "штук", "см", "мм", "м", "км", "раз", "часов", "минут", "человек", "лет", "дней", "%":
		return "", 0
	}
	value, _ := Clock(tok)
	return value, n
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
		switch word {
		case "утра", "дня", "вечера", "ночи", "утром", "днем", "днём", "вечером", "ночью",
			"недели", "неделе", "следующую", "следующий", "следующее", "эту", "этот", "это",
			"через", "после", "до", "часов", "примерно", "около", "позже", "раньше", "или", "либо", "не":
			p.Qualified = true
		}
		date := Day(word, now)
		n := 1
		if date != "" {
			p.MultipleDays = p.Date != ""
			p.Date = date
			dayEnd = i + 1
		} else if clock, width := w.clockAt(i, i == dayEnd || (p.Time != "" && (prev == "или" || prev == "либо"))); width > 0 {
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
		case "к", "до", "после", "от", "с", "со", "за", "между", "около", "примерно", "раньше", "позже", "по", "или", "не":
			p.Qualified = true
		}
		// Commas bracketing the removed schedule are not part of the title.
		if len(title) > 0 && strings.HasSuffix(w[i+n-1], ",") {
			title[len(title)-1] = strings.TrimSuffix(title[len(title)-1], ",")
		}
		i += n
	}
	p.Title = strings.Trim(strings.Join(title, " "), " ,")
	return p
}
