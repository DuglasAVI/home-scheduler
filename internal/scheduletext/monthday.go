package scheduletext

import (
	"strconv"
	"strings"
	"time"
)

var months = map[string]time.Month{
	"января": time.January, "февраля": time.February, "марта": time.March,
	"апреля": time.April, "мая": time.May, "июня": time.June,
	"июля": time.July, "августа": time.August, "сентября": time.September,
	"октября": time.October, "ноября": time.November, "декабря": time.December,
}

// Resolve calendar days, not elapsed durations. Compare against the civil
// date at receipt in the family zone, including when a job is retried.
// A missing year means strictly after today. A stated year is authoritative.
func resolveMonthDay(day int, month time.Month, year int, now time.Time) string {
	if day < 1 || day > 31 || month < 1 || month > 12 {
		return ""
	}
	first, last := year, year
	if year == 0 {
		// At a non-leap century the gap between leap days can be eight years.
		first, last = now.Year(), now.Year()+8
	}
	for y := first; y <= last && y <= 9999; y++ {
		date := time.Date(y, month, day, 0, 0, 0, 0, time.UTC)
		if date.Month() != month || date.Day() != day {
			continue // time.Date normalizes e.g. April 31 to May 1.
		}
		if year == 0 && y == now.Year() && (month < now.Month() || month == now.Month() && day <= now.Day()) {
			continue
		}
		return date.Format(time.DateOnly)
	}
	return ""
}

// Both numeric and named months may be followed by a separate year.
// A four-digit amount such as "1500 рублей" belongs to the title.
func (w words) yearAt(i int) (int, int) {
	field := strings.TrimSuffix(strings.TrimSuffix(w.token(i), "г"), "-го")
	if len(field) != 4 || !digits(field) {
		return 0, 0
	}
	next := w.token(i + 1)
	if quantityUnit(next) && next != "г" {
		return 0, 0
	}
	year, _ := strconv.Atoi(field)
	switch next {
	case "г", "года", "году", "год":
		return year, 2
	}
	return year, 1
}

func (w words) dated(day int, month time.Month, start, width int, now time.Time) (string, int) {
	year, size := w.yearAt(start + width)
	if size != 0 && year == 0 {
		return "", width + size
	}
	return resolveMonthDay(day, month, year, now), width + size
}

// Width zero means no calendar date here. A positive width and an empty
// value identify an impossible date, which must not turn into another day.
func (w words) monthDayAt(i int, clockContext bool, now time.Time) (string, int) {
	tok := w.token(i)
	month := months[w.token(i+1)]
	if month != 0 && digits(tok) && len(tok) <= 2 {
		day, _ := strconv.Atoi(tok)
		return w.dated(day, month, i, 2, now)
	}
	// In "завтра в 15.03" the dotted token is a clock. Do not treat
	// amounts or isolated decimal prices as calendar instructions.
	if clockContext || w.token(i-1) == "в" || quantityUnit(w.token(i+1)) {
		return "", 0
	}
	d, m, ok := strings.Cut(tok, ".")
	if !ok {
		d, m, ok = strings.Cut(tok, "/")
	}
	if !ok || !digits(d) || len(d) > 2 || len(m) != 2 || !digits(m) {
		return "", 0
	}
	day, _ := strconv.Atoi(d)
	num, _ := strconv.Atoi(m)
	if num > 12 {
		return "", 0
	}
	return w.dated(day, time.Month(num), i, 1, now)
}

// CalendarDate is a single explicit day/month, suitable for anchoring new
// events. Alternative dates and relative year instructions need interpretation.
func (p Parts) CalendarDate() string {
	if !p.monthDay || p.MultipleDays || p.InvalidDate || p.dateContext {
		return ""
	}
	return p.Date
}
