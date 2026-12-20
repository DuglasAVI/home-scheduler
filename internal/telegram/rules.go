package telegram

import (
	"context"
	"strings"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/ai"
	"github.com/DuglasAVI/home-scheduler/internal/calendar"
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

// The short form is intentionally narrow. Never drop qualifiers, a second
// date, a reminder or a calendar name into a literal title.
func datedRule(r request) (ai.Intent, bool) {
	words := strings.Fields(r.text)
	if len(words) < 3 {
		return ai.Intent{}, false
	}
	date := parseDay(strings.TrimRight(words[0], ","), r.now)
	if date == "" {
		return ai.Intent{}, false
	}
	words = words[1:]
	if strings.EqualFold(words[0], "в") {
		words = words[1:]
	}
	if len(words) < 2 {
		return ai.Intent{}, false
	}
	clock, err := time.Parse("15:04", strings.TrimRight(words[0], ","))
	if err != nil {
		return ai.Intent{}, false
	}
	title := strings.Join(words[1:], " ")
	check := title
	if first, rest, ok := strings.Cut(title, " "); ok && strings.EqualFold(first, "встреча") {
		check = rest
	}
	if strings.EqualFold(title, "встреча") {
		check = ""
	}
	if strings.ContainsAny(title, ",;:") || strings.ContainsAny(r.text, "\r\n") || calendarHint.MatchString(check) || hourHint.MatchString(title) || containsCommand(title) {
		return ai.Intent{}, false
	}
	in := calendar.EntryInput{Title: title, EntryDate: date, StartTime: clock.Format("15:04")}
	return ai.Intent{Kind: "calendar", Entry: in}, calendar.ValidateEntry(&in) == nil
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
