package ai

import (
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/DuglasAVI/home-scheduler/internal/calendar"
)

// Isolate explicitly dictated notes before the model sees the schedule.
// Dates, times and calendar names in this field are just text.
const (
	weekdayName = `понедельник|вторник|среду|четверг|пятницу|субботу|воскресенье`
	remindVerb  = `(?:напомни(?:те)?|предупреди(?:те)?|уведоми(?:те)?|напоминание|с напоминанием)(?:\s+мне)?\s+`
	separator   = `[\s,.:;!?—–-]+`
	noteVerb    = `(?:добавь|добавьте|запиши|запишите|напиши|напишите|укажи|укажите|впиши|впишите|внеси|внесите|допиши|допишите)`
	noteField   = `(?:в|во)\s+(?:заметк(?:у|е|и|ах)|примечани(?:е|я|и|ях)|описани[еи]|комментари(?:й|и|ях))`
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
	weekdayPrefix    = regexp.MustCompile(`(?i)^(?:на|во?)\s+(` + weekdayName + `)` + separator)
	cardDate         = regexp.MustCompile(`(?i)^(?:на\s+)?(?:\d{4}-\d{2}-\d{2}|сегодня|завтра|послезавтра)` + separator)
	bookingVerb      = regexp.MustCompile(`(?i)(?:^|\s)(записать(?:ся)?|забронировать)(?:\s|$)`)
	bookingDay       = regexp.MustCompile(`(?i)` + separator + `(?:на|во?)\s+((?:` + weekdayName + `)(?:\s+(?:следующей|этой) недели)?(?:\s+в\s+\d{1,2}(?::\d{2})?(?:\s+(?:утра|вечера|дня))?)?)[\s,.!?]*$`)
)

// Creation separates an explicit calendar instruction from its contents.
// The caller must preserve reminder semantics when stripping the prefix.
func Creation(text string) (body string, reminder bool) {
	prefix := createPrefix.FindString(text)
	return text[len(prefix):], strings.Contains(strings.ToLower(prefix), "напомин")
}

// QuestionBody excludes literal note contents from suggested dates and times.
func QuestionBody(text string) string {
	return notesMarker.Split(text, 2)[0]
}

// HasCalendarCommand lets the bot recognize explicit dictation instructions
// before interpreting commas or newlines as list separators.
func HasCalendarCommand(text string) bool {
	return createPrefix.MatchString(text) || notesMarker.MatchString(text) || reminderMarker.MatchString(text)
}

// BookingAction keeps appointment requests with the booking parser, which
// can distinguish the task date from the appointment in the notes.
func BookingAction(text string) bool { return bookingVerb.MatchString(text) }

// Only infer a second date when the card already has its own date and
// the appointment ends with a single weekday, optionally followed by a clock.
func splitBooking(main string) (string, string) {
	if !cardDate.MatchString(main) {
		return main, ""
	}
	before, after := main, ""
	if idx := reminderMarker.FindStringIndex(main); idx != nil {
		before, after = main[:idx[0]], main[idx[0]:]
	}
	day := bookingDay.FindStringSubmatchIndex(before)
	if day == nil {
		return main, ""
	}
	action := before[:day[0]]
	verb := bookingVerb.FindStringSubmatch(action)
	if verb == nil {
		return main, ""
	}
	label := []rune(strings.ToLower(verb[1]))
	label[0] = unicode.ToUpper(label[0])
	if after != "" {
		action += " " + strings.TrimLeft(after, " ,.;:!?—–-")
	}
	return action, string(label) + " на " + before[day[2]:day[3]]
}

type dictation struct {
	text, notes string
	eventDate   string
	invalidDate bool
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
	if action, note := splitBooking(main); note != "" {
		main = action
		notes = append([]string{note}, notes...)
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

func (d dictation) reminderTooEarly() bool {
	return d.minutes != nil && *d.minutes > calendar.MaxReminderMinutes
}

// ReminderTooEarly checks explicit offsets locally before reserving AI for text.
func ReminderTooEarly(text string, now time.Time) bool {
	if !reminderMarker.MatchString(text) {
		return false
	}
	d, err := splitDictation(text, now)
	return err == nil && d.reminderTooEarly()
}

// The model can infer an earlier year even if both day and month are
// correct. Only repair a single-day creation. Never shift ranges, series
// boundaries or an edit of an existing entry.
func (d dictation) checkEventDate(in *calendar.EntryInput) error {
	if d.invalidDate {
		return ErrUnclear
	}
	if d.eventDate == "" || d.eventDate == in.EntryDate {
		return nil
	}
	if in.EndDate != in.EntryDate || in.Until != "" || (in.Repeat != "" && in.Repeat != "none") || len(in.EntryDate) != len(time.DateOnly) || in.EntryDate[4:] != d.eventDate[4:] {
		return BadDate
	}
	in.EntryDate, in.EndDate = d.eventDate, d.eventDate
	return nil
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

// Handle only simple, all-day bookings. Leave times, ranges, recurrence,
// calendar selection and compound requests to the general parser.
var simpleBooking = regexp.MustCompile(`(?i)^(\d{4}-\d{2}-\d{2})\s+((?:записать(?:ся)?|забронировать)(?:\s+[\p{L}-]+){1,10})[.!?]*$`)
var schedulingWords = regexp.MustCompile(`(?i)\s(?:в|во|с|со|по|до|через|и|или|а|за|утром|вечером|днём|днем|сегодня|завтра|послезавтра|ежедневно|еженедельно|ежемесячно|кажд\p{L}*|напом\p{L}*|календар\p{L}*|` + weekdayName + `)(?:\s|$)`)

func (d dictation) bookingDraft() (calendar.EntryInput, bool) {
	text := d.text
	if idx := offset.FindStringIndex(text); idx != nil {
		text = strings.TrimRight(text[:idx[0]], " ,.;:!?—–-")
		text = strings.TrimSuffix(text, " и")
	}
	match := simpleBooking.FindStringSubmatch(text)
	if match == nil || schedulingWords.MatchString(match[2]) {
		return calendar.EntryInput{}, false
	}
	title := []rune(match[2])
	title[0] = unicode.ToUpper(title[0])
	in := calendar.EntryInput{Title: string(title), EntryDate: match[1]}
	err := d.apply(&in)
	return in, err == nil
}
