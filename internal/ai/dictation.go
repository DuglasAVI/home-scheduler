package ai

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/calendar"
)

// Isolate explicitly dictated notes before the model sees the schedule.
// Dates, times and calendar names in this field are just text.
const (
	remindVerb = `(?:напомни(?:те)?|предупреди(?:те)?|уведоми(?:те)?|напоминание|с напоминанием)(?:\s+мне)?\s+`
	separator  = `[\s,.:;!?—–-]+`
	noteVerb   = `(?:добавь|добавьте|запиши|запишите|напиши|напишите|укажи|укажите|впиши|впишите|внеси|внесите|допиши|допишите)`
	noteField  = `(?:в|во)\s+(?:заметк(?:у|е|и|ах)|примечани(?:е|я|и|ях)|описани[еи]|комментари(?:й|и|ях))`
)

var (
	createPrefix     = regexp.MustCompile(`(?i)^(?:пожалуйста` + separator + `)?(?:поставь|поставьте|создай|создайте|сделай|сделайте|добавь|добавьте|установи|установите|заведи|заведите)\s+(?:мне\s+)?(?:новую\s+|новое\s+)?(?:напоминание|напоминалку|карточку|заметку|событие)(?:` + separator + `|$)`)
	notesMarker      = regexp.MustCompile(`(?i)(?:^|` + separator + `)(?:` + noteVerb + separator + noteField + `|` + noteField + separator + noteVerb + `|(?:заметка|примечание|описание|комментарий)\s*:)(?:` + separator + `|$)`)
	reminderMarker   = regexp.MustCompile(`(?i)(?:^|` + separator + `)(?:(?:и|а)\s+)?` + remindVerb + `(?:за\s+|в момент|заранее)`)
	offset           = regexp.MustCompile(`(?i)(?:^|` + separator + `)` + remindVerb + `за\s+(?:(\d{1,5}|один|одну|два|две|три|четыре|пять|десять|пятнадцать|тридцать)\s+)?(час(?:а|ов)?|минут(?:у|ы)?|день|дня|дней|сутки|полчаса)[\s.!?,]*$`)
	noteIntro        = regexp.MustCompile(`(?i)^что\s+`)
	appointment      = regexp.MustCompile(`(?i)(?:^|\s)записать(?:\s|$)`)
	appointmentDate  = regexp.MustCompile(`(?i)^на\s+(?:понедельник|вторник|среду|четверг|пятницу|субботу|воскресенье|завтра|послезавтра|[0-9])`)
	weekdayQualifier = regexp.MustCompile(`(?i)^(?:следующ|будущ|этой|через|по\s|до\s|[0-9]+\s+[а-я]+я)`)
	weekdayPrefix    = regexp.MustCompile(`(?i)^(?:на|во?)\s+(понедельник|вторник|среду|четверг|пятницу|субботу|воскресенье)` + separator)
)

type dictation struct {
	text, notes string
	minutes     *int
}

func splitDictation(text string, now time.Time) (dictation, error) {
	text = strings.TrimSpace(text)
	tail := ""
	parts := notesMarker.Split(text, -1)
	main := strings.TrimSpace(parts[0])
	var notes []string
	for _, part := range parts[1:] {
		if idx := reminderMarker.FindStringIndex(part); idx != nil {
			tail += " " + strings.TrimSpace(strings.TrimLeft(part[idx[0]:], " ,.;:!?—–-"))
			part = part[:idx[0]]
		}
		part = noteIntro.ReplaceAllString(strings.TrimSpace(part), "")
		if part == "" {
			return dictation{}, ErrUnclear
		}
		// "Записать собаку ... в заметку добавь что на вторник".
		if appointment.MatchString(main) && appointmentDate.MatchString(part) {
			part = "Записать " + part
		}
		notes = append(notes, part)
	}
	main = createPrefix.ReplaceAllString(main, "")
	if main == "" {
		return dictation{}, ErrUnclear
	}
	// Anchor a leading weekday to the family's local week, including today.
	if m := weekdayPrefix.FindStringSubmatch(main); m != nil && !weekdayQualifier.MatchString(main[len(m[0]):]) {
		weekdays := []string{"воскресенье", "понедельник", "вторник", "среду", "четверг", "пятницу", "субботу"}
		for day, name := range weekdays {
			if strings.EqualFold(name, m[1]) {
				date := now.AddDate(0, 0, (day-int(now.Weekday())+7)%7)
				main = date.Format(time.DateOnly) + " " + main[len(m[0]):]
				break
			}
		}
	}
	d := dictation{text: main + tail, notes: strings.Join(notes, "\n")}
	if match := offset.FindStringSubmatch(strings.ToLower(d.text)); match != nil {
		n, ok := map[string]int{"": 1, "один": 1, "одну": 1, "два": 2, "две": 2, "три": 3, "четыре": 4, "пять": 5, "десять": 10, "пятнадцать": 15, "тридцать": 30}[match[1]]
		if !ok {
			n, _ = strconv.Atoi(match[1])
		}
		switch match[2] {
		case "полчаса":
			n = 30
		case "час", "часа", "часов":
			n *= 60
		case "день", "дня", "дней", "сутки":
			n *= 1440
		}
		d.minutes = &n
	}
	return d, nil
}

func (d dictation) apply(in *calendar.EntryInput) error {
	if d.notes != "" {
		in.Notes = d.notes
	}
	if d.minutes != nil {
		in.RemindMinutes = d.minutes
	}
	if calendar.ValidateEntry(in) != nil {
		return ErrUnclear
	}
	return nil
}
