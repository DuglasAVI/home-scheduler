package telegram

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/DuglasAVI/home-scheduler/internal/ai"
	"github.com/DuglasAVI/home-scheduler/internal/calendar"
	"github.com/DuglasAVI/home-scheduler/internal/store"
)

const changeHelp = "Уточните название и изменение. Например, «Измени запись к логопеду на завтра, новое время 15:00» или «Перенеси логопеда с 17.12.2026 на 18.12.2026»."
const changeDay = `(сегодня|завтра|послезавтра|понедельник|вторник|среду|четверг|пятницу|субботу|воскресенье|\d{2}\.\d{2}\.\d{4}|\d{4}-\d{2}-\d{2})`

var (
	changeField  = regexp.MustCompile(`(?i)[\s,;]+(новое название|новое описание|новый текст|новая заметка|описание)[\s:—-]+(.+)$`)
	changeClock  = regexp.MustCompile(`(?i)[\s,;]+(?:новое время[\s:—-]+(?:в\s+)?|(?:в|на)\s+)(\d{1,2}:\d{2})$`)
	changeTarget = regexp.MustCompile(`(?i)[\s,;]+(?:на|новая дата:?)\s+` + changeDay + `$`)
	changeSource = regexp.MustCompile(`(?i)[\s,;]+(?:(?:с|со|за|в|во)\s+)?` + changeDay + `$`)
	changeWords  = regexp.MustCompile(`[\p{L}\p{N}]+`)
)

type changeRequest struct {
	query, from, to, clock, title, notes string
}

func parseDay(value string, now time.Time) string {
	switch strings.ToLower(value) {
	case "сегодня":
		return now.Format(time.DateOnly)
	case "завтра":
		return now.AddDate(0, 0, 1).Format(time.DateOnly)
	case "послезавтра":
		return now.AddDate(0, 0, 2).Format(time.DateOnly)
	}
	for i, day := range []string{"воскресенье", "понедельник", "вторник", "среду", "четверг", "пятницу", "субботу"} {
		if strings.EqualFold(value, day) {
			return now.AddDate(0, 0, (7+i-int(now.Weekday()))%7).Format(time.DateOnly)
		}
	}
	for _, format := range []string{"02.01.2006", time.DateOnly} {
		if d, err := time.Parse(format, value); err == nil && d.Year() > 0 {
			return d.Format(time.DateOnly)
		}
	}
	return ""
}

// Parse replacements before dates: "новое описание: завтра в 17:00" is literal text.
func parseChange(text string, now time.Time) (changeRequest, bool) {
	var c changeRequest
	text = strings.Join(strings.Fields(text), " ")
	command := changeCommand.FindString(text)
	if command == "" {
		return c, false
	}
	body := text[len(command):]
	if m := changeField.FindStringSubmatch(body); m != nil {
		if strings.EqualFold(m[1], "новое название") {
			c.title = m[2]
		} else {
			c.notes = m[2]
		}
		body = strings.TrimSuffix(body, m[0])
	}
	body = strings.TrimRight(body, " .,;!?")
	if m := changeClock.FindStringSubmatch(body); m != nil {
		clock, err := time.Parse("15:04", m[1])
		if err != nil {
			return c, false
		}
		c.clock = clock.Format("15:04")
		body = strings.TrimSuffix(body, m[0])
	}
	if m := changeTarget.FindStringSubmatch(body); m != nil {
		c.to = parseDay(m[1], now)
		if c.to == "" {
			return c, false
		}
		body = strings.TrimSuffix(body, m[0])
	}
	if m := changeSource.FindStringSubmatch(body); m != nil {
		c.from = parseDay(m[1], now)
		if c.from == "" {
			return c, false
		}
		body = strings.TrimSuffix(body, m[0])
	}
	c.query = strings.Trim(body, " «»\".,:;!?")
	return c, c.query != "" && (c.to != "" || c.clock != "" || c.title != "" || c.notes != "")
}

func stem(word string) string {
	runes := []rune(word)
	if len(runes) >= 5 && strings.ContainsRune("ауяюеыи", runes[len(runes)-1]) {
		return string(runes[:len(runes)-1])
	}
	return word
}

// Compare complete words, allowing a single case ending on longer words.
// In particular, "к логопеду" matches both "Логопед" and "Приём у логопеда".
func matchesTitle(query string, e calendar.Entry) bool {
	if strings.HasPrefix(query, "#") {
		return query == "#"+strconv.FormatInt(e.ID, 10)
	}
	words := changeWords.FindAllString(categoryKey(e.Title), -1)
	count := 0
	for _, term := range changeWords.FindAllString(categoryKey(query), -1) {
		switch term {
		case "к", "ко", "у", "в", "на":
			continue
		}
		count++
		found := false
		for _, word := range words {
			if word == term || stem(term) == stem(word) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return count > 0
}

func (c changeRequest) candidates(entries []calendar.Entry, names map[int64]string, today string) []calendar.Entry {
	var exact, other []calendar.Entry
	day := c.from
	if day == "" {
		day = c.to
	}
	for _, e := range entries {
		if names[e.CalendarID] == "" || !matchesTitle(c.query, e) {
			continue
		}
		if e.Repeats() {
			// Never edit a whole series or infer an occurrence to move.
			if day != "" {
				for _, one := range e.Occurrences(day, day) {
					if one.EntryDate == day {
						exact = append(exact, one)
					}
				}
			} else {
				other = append(other, e)
			}
			continue
		}
		if e.EntryDate == day {
			exact = append(exact, e)
		} else if c.from == "" && e.EndDate >= today {
			other = append(other, e)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	return other
}

func (c changeRequest) apply(e calendar.Entry) (calendar.EntryInput, error) {
	in := calendar.EntryInput{Title: e.Title, Notes: e.Notes, EntryDate: e.EntryDate, EndDate: e.EndDate, StartTime: e.StartTime,
		CalendarID: e.CalendarID, Kind: e.Kind, Version: e.Version, Schedule: e.Schedule}
	if e.Repeats() {
		if e.SeriesStart == "" {
			return in, calendar.ErrValidation
		}
		in.Occurrence = e.EntryDate
		in.Schedule = calendar.Schedule{Repeat: "none", RemindMinutes: e.RemindMinutes}
	}
	if c.to != "" {
		start, _ := time.Parse(time.DateOnly, e.EntryDate)
		end, _ := time.Parse(time.DateOnly, e.EndDate)
		next, _ := time.Parse(time.DateOnly, c.to)
		in.EntryDate = c.to
		in.EndDate = next.AddDate(0, 0, int((end.Unix()-start.Unix())/86400)).Format(time.DateOnly)
	}
	if c.clock != "" {
		in.StartTime = c.clock
	}
	if c.title != "" {
		in.Title = c.title
	}
	if c.notes != "" {
		in.Notes = c.notes
	}
	return in, calendar.ValidateEntry(&in)
}

func changeStamp(date, end, clock string) string {
	d, _ := time.Parse(time.DateOnly, date)
	label := d.Format("02.01.2006")
	if end != date {
		last, _ := time.Parse(time.DateOnly, end)
		label += " — " + last.Format("02.01.2006")
	}
	if clock == "" {
		clock = "весь день"
	}
	return label + " · " + clock
}

func explicitNumber(text, query string) bool {
	tokens := strings.FieldsFunc(text, func(r rune) bool { return r != '#' && !unicode.IsDigit(r) })
	return slices.Contains(tokens, query)
}

func (w *Worker) resolveEdit(ctx context.Context, r request, edit ai.Edit) plan {
	l, now, own := r.link, r.now, r.calendars
	c := changeRequest{query: strings.TrimSpace(edit.Query), from: edit.From, to: edit.To, clock: edit.Clock, title: edit.Title, notes: edit.Notes}
	if len(changeWords.FindAllString(c.query, -1)) == 0 || (c.to == "" && c.clock == "" && c.title == "" && c.notes == "") {
		return clarify(changeHelp)
	}
	if (c.from != "" && parseDay(c.from, now) != c.from) || (c.to != "" && parseDay(c.to, now) != c.to) {
		return clarify(changeHelp)
	}
	if strings.HasPrefix(c.query, "#") && !explicitNumber(r.text, c.query) {
		return clarify(changeHelp)
	}
	if c.clock != "" {
		if _, err := time.Parse("15:04", c.clock); err != nil {
			return clarify(changeHelp)
		}
	}
	names := map[int64]string{0: "Семейный"}
	for _, cal := range own {
		names[cal.ID] = cal.Name
	}
	entries, err := w.assistant.db.FindEntries(ctx, l.FamilyID, false, "")
	if err != nil {
		return answer(unavailable)
	}
	matches := c.candidates(entries, names, now.Format(time.DateOnly))
	if len(matches) == 0 {
		return clarify("Не нашёл подходящую запись в семейном или вашем личном календаре. Проверьте название и исходную дату. Ничего не изменено.")
	}
	if len(matches) > 1 {
		var b strings.Builder
		b.WriteString("Нашёл несколько записей. Уточните номер вместо названия и дату, например «Измени запись #")
		fmt.Fprintf(&b, "%d, новое время 15:00».", matches[0].ID)
		for _, e := range matches[:min(len(matches), 6)] {
			fmt.Fprintf(&b, "\n#%d · %s · %s · %s", e.ID, e.Title, changeStamp(e.EntryDate, e.EndDate, e.StartTime), names[e.CalendarID])
		}
		return clarify(b.String())
	}
	e := matches[0]
	if e.Repeats() && e.SeriesStart == "" {
		return clarify("Это серия. Укажите дату нужного повтора, например «Измени запись Музыка на завтра, новое время 15:00».")
	}
	in, err := c.apply(e)
	if err != nil {
		return clarify(changeHelp)
	}
	if in.EntryDate == e.EntryDate && in.StartTime == e.StartTime && in.Title == e.Title && in.Notes == e.Notes {
		return answer("В записи уже указаны эти данные. Ничего не изменено.")
	}
	body := fmt.Sprintf("✏️ %s · %s (%s)\n\nБыло · %s\n%s\n\nСтанет · %s\n%s", l.Family, names[e.CalendarID], l.Zone, e.Title, changeStamp(e.EntryDate, e.EndDate, e.StartTime), in.Title, changeStamp(in.EntryDate, in.EndDate, in.StartTime))
	if c.notes != "" {
		body += "\nНовое описание · " + in.Notes
	}
	if e.SeriesStart != "" {
		body += "\nИзменится только этот повтор."
	}
	body += "\n\nПодтвердите изменение в течение 15 минут."
	return plan{draft: store.Draft{Entry: in, ChangeID: e.ID}, reply: store.Reply{Text: body, Button: "✅ Изменить"}}
}
