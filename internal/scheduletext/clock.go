// Package scheduletext reads Russian scheduling expressions without
// rewriting unrelated text such as shopping lists or notes.
package scheduletext

import (
	"strings"
	"time"
)

// Clock parses a value already identified as a time field.
func Clock(value string) (string, bool) {
	value = strings.TrimSpace(value)
	n := len(value) - 3
	if n < 1 || n > 2 || !strings.ContainsRune(":.- ", rune(value[n])) {
		return "", false
	}
	t, err := time.Parse("15:04", value[:n]+":"+value[n+1:])
	if err != nil {
		return "", false
	}
	return t.Format("15:04"), true
}

var weekdays = map[string]time.Weekday{
	"воскресенье": time.Sunday, "понедельник": time.Monday, "вторник": time.Tuesday,
	"среда": time.Wednesday, "среду": time.Wednesday, "четверг": time.Thursday,
	"пятница": time.Friday, "пятницу": time.Friday, "суббота": time.Saturday, "субботу": time.Saturday,
}
var relative = map[string]int{"сегодня": 0, "завтра": 1, "послезавтра": 2}

func Day(value string, now time.Time) string {
	word := strings.ToLower(value)
	if delta, ok := relative[word]; ok {
		return now.AddDate(0, 0, delta).Format(time.DateOnly)
	}
	if day, ok := weekdays[word]; ok {
		return now.AddDate(0, 0, (7+int(day-now.Weekday()))%7).Format(time.DateOnly)
	}
	for _, format := range []string{"02.01.2006", time.DateOnly} {
		if d, err := time.Parse(format, value); err == nil && d.Year() > 0 {
			return d.Format(time.DateOnly)
		}
	}
	return ""
}
