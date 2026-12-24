package telegram

import (
	"context"
	"strings"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/ai"
	"github.com/DuglasAVI/home-scheduler/internal/calendar"
	"github.com/DuglasAVI/home-scheduler/internal/scheduletext"
	"github.com/DuglasAVI/home-scheduler/internal/store"
)

type request struct {
	text      string
	now       time.Time
	link      store.DictationLink
	calendars []calendar.MemberCalendar
}

type plan struct {
	draft store.Draft
	reply store.Reply
	// Only semantic ambiguity can escalate to the model. A database error,
	// permission check or input limit must never cause a paid call.
	ambiguous bool
}

func answer(text string) plan  { return plan{reply: store.Reply{Text: text}} }
func clarify(text string) plan { p := answer(text); p.ambiguous = true; return p }

// Rules propose actions without making writes or calling a provider. No
// priority by registration order: multiple proposals require interpretation.
type rule struct {
	name  string
	match func(request) (ai.Intent, bool)
}

var rules = []rule{
	{"purchase", purchaseRule},
	{"list", listRule},
	{"edit", editRule},
	{"booking", bookingRule},
	{"dated_note", datedRule},
}

func classify(r request, modules []rule) (ai.Intent, string) {
	var selected ai.Intent
	var route string
	for _, m := range modules {
		if candidate, ok := m.match(r); ok {
			if route != "" {
				return ai.Intent{}, "conflict"
			}
			selected, route = candidate, m.name
		}
	}
	if route == "" {
		route = "unrecognized"
	}
	return selected, route
}

// Use the same boundaries as the item parser. A second command inside
// a proposed title, query or product is a separate action.
func containsCommand(text string) bool {
	for _, part := range products.Split(text, -1) {
		part = strings.TrimSpace(part)
		if changeCommand.MatchString(part) || buyCommand.MatchString(part) || ai.HasCalendarCommand(part) {
			return true
		}
	}
	return false
}

func purchaseRule(r request) (ai.Intent, bool) {
	prefix := buyCommand.FindString(r.text)
	if prefix == "" {
		return ai.Intent{}, false
	}
	body := r.text[len(prefix):]
	if containsCommand(body) || calendarHint.MatchString(body) || hourHint.MatchString(body) {
		return ai.Intent{}, true
	}
	return ai.Intent{Kind: "purchase"}, true
}
func listRule(r request) (ai.Intent, bool) {
	if buyCommand.MatchString(r.text) || changeCommand.MatchString(r.text) {
		return ai.Intent{}, false
	}
	items := plainShoppingList(r.text)
	if items == nil {
		return ai.Intent{}, false
	}
	for _, line := range items {
		if containsCommand(line) {
			return ai.Intent{}, true
		}
	}
	return ai.Intent{Kind: "list", Shopping: ai.Basket{Titles: items}}, true
}
func editRule(r request) (ai.Intent, bool) {
	if !changeCommand.MatchString(r.text) {
		return ai.Intent{}, false
	}
	c, ok := parseChange(r.text, r.now)
	if !ok || containsCommand(c.query) {
		return ai.Intent{}, true
	}
	return ai.Intent{Kind: "change", Change: ai.Edit{Query: c.query, From: c.from, To: c.to, Clock: c.clock, Title: c.title, Notes: c.notes}}, true
}
func bookingRule(r request) (ai.Intent, bool) {
	in, ok := ai.LocalBooking(r.text, r.now, r.calendars)
	return ai.Intent{Kind: "calendar", Entry: in}, ok
}

// Use the same command boundaries for local drafts and clarification.
func scheduleParts(text string, now time.Time) (scheduletext.Parts, bool) {
	if prefix := reminderCommand.FindString(text); prefix != "" {
		return scheduletext.Extract(text[len(prefix):], now), true
	}
	body, reminder := ai.Creation(text)
	return scheduletext.Extract(body, now), reminder
}

// Local scheduling only handles a single task. Named calendars, notes,
// recurrence and compound commands require the full interpreter.
func datedRule(r request) (ai.Intent, bool) {
	if strings.ContainsAny(r.text, "\r\n;?") || changeCommand.MatchString(r.text) || buyCommand.MatchString(r.text) {
		return ai.Intent{}, false
	}
	parts, reminder := scheduleParts(r.text, r.now)
	// A concrete date alone is enough for "напомни 15 марта".
	// Keep the generated label out of command detection.
	datedReminder := reminder && parts.CalendarDate() != ""
	if datedReminder && parts.Title == "" {
		parts.Title = "Напоминание"
	} else if complexTitle(parts.Title) {
		return ai.Intent{}, false
	}
	if !parts.Complete() || (parts.Time == "" && ai.BookingAction(parts.Title)) {
		return ai.Intent{}, false
	}
	in := calendar.EntryInput{Title: parts.Title, EntryDate: parts.Date, StartTime: parts.Time}
	if reminder {
		// All-day reminders on a concrete date use the existing 09:00
		// family-local default. Other untimed commands still need interpretation.
		if parts.Time == "" && !datedReminder {
			return ai.Intent{}, false
		}
		in.RemindMinutes = new(int)
	}
	if calendar.ValidateEntry(&in) != nil {
		return ai.Intent{}, false
	}
	return ai.Intent{Kind: "calendar", Entry: in}, true
}

func cancellation(title string) bool {
	for _, w := range strings.Fields(strings.ToLower(title)) {
		switch strings.Trim(w, ".,!?") {
		case "пожалуйста":
			continue
		case "отмени", "отмените", "отменить", "удали", "удалите", "удалить", "убери", "уберите", "убрать":
			return true
		default:
			return false
		}
	}
	return false
}

func complexTitle(title string) bool {
	if scheduleQuery.MatchString(title) || cancellation(title) || strings.ContainsAny(title, ",;:") || containsCommand(title) || hourHint.MatchString(title) {
		return true
	}
	for _, word := range strings.Fields(strings.ToLower(title)) {
		switch strings.Trim(word, ".,!?") {
		case "calendar", "затем", "потом", "и":
			return true
		}
	}
	check := strings.TrimPrefix(strings.ToLower(title), "встреча ")
	return (check != "встреча" && calendarHint.MatchString(check)) || strings.HasSuffix(check, " в")
}

func (w *Worker) resolve(ctx context.Context, r request, i ai.Intent) plan {
	switch i.Kind {
	case "purchase", "list", "shopping":
		return w.resolveBasket(ctx, r, i)
	case "change":
		return w.resolveEdit(ctx, r, i.Change)
	case "calendar":
		in := i.Entry
		name := "Семейный"
		for _, c := range r.calendars {
			if c.ID == in.CalendarID {
				name = c.Name
			}
		}
		return plan{draft: store.Draft{Entry: in}, reply: store.Reply{Text: preview(in, r.link, name), Button: "✅ Создать", Editor: true}}
	default:
		return clarify(unclear)
	}
}
