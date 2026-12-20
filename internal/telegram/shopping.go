package telegram

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/DuglasAVI/home-scheduler/internal/ai"
	"github.com/DuglasAVI/home-scheduler/internal/store"
)

var (
	products = regexp.MustCompile(`(?i)(?:[,;\n]+\s*(?:и\s+)?|\s+и\s+)`)
	decimal  = regexp.MustCompile(`([0-9]),([0-9])`)
	homeHint = regexp.MustCompile(`(?:^| )(?:для дома |в дом |дом |на дачу|для дачи|в квартиру|для квартиры|на участок|на даче|в квартире|на дом)`)
)

const unknownHome = "Не смог определить дом. Используйте точное название, например «Надо купить хлеб для дома Дача»."
const missingProduct = "Назовите от 1 до 20 покупок, до 160 символов каждая."

// Dates and scheduling instructions take precedence over punctuation in a note.
var calendarHint = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])(?:` + changeDay +
	`|среда|пятница|суббота|выходные|через|утром|дн[её]м|вечером|вчера|\d{1,2}:\d{2}|(?:0?[1-9]|[12]\d|3[01])[./](?:0[1-9]|1[0-2])` +
	`|кажд\p{L}*|ежедневно|еженедельно|ежемесячно|ежегодно|по\s+(?:будням|выходным|понедельникам|вторникам|средам|четвергам|пятницам|субботам|воскресеньям)` +
	`|\d{1,2}\s+(?:января|февраля|марта|апреля|мая|июня|июля|августа|сентября|октября|ноября|декабря)` +
	`|(?:напомн|напомин|предупред|уведом|заметк|запис|календар|событи|встреч|запланир)\p{L}*)(?:$|[^\p{L}\p{N}])`)

// "в 5" can be a time, but the same construction after a number describes
// a product such as "кофе 3 в 1".
var hourHint = regexp.MustCompile(`(?i)(?:^|[^\d\s]\s+|[,;\n]\s*)в\s+(?:[01]?\d|2[0-3])(?:$|[^\p{L}\p{N}])`)

// A pasted list has explicit separators. Keep multi-word names, conjunctions
// and punctuation intact instead of applying speech recognition heuristics.
func plainShoppingList(text string) []string {
	if !strings.ContainsAny(text, ",\r\n") || ai.HasCalendarCommand(text) || calendarHint.MatchString(text) || hourHint.MatchString(text) {
		return nil
	}
	if strings.HasPrefix(text, "\"") && strings.HasSuffix(text, "\"") && strings.Count(text, "\"") == 2 {
		text = text[1 : len(text)-1]
	}
	var titles []string
	for _, line := range strings.FieldsFunc(text, func(r rune) bool { return r == '\r' || r == '\n' }) {
		line = strings.TrimSuffix(strings.TrimSpace(line), "\\")
		start := 0
		for i := 0; i <= len(line); i++ {
			if i < len(line) && line[i] != ',' {
				continue
			}
			// A decimal comma in "молоко 1,5 л" is part of the quantity.
			if i > 0 && i+1 < len(line) && decimal.MatchString(line[i-1:i+2]) {
				continue
			}
			if title := strings.TrimSpace(line[start:i]); title != "" {
				titles = append(titles, title)
			}
			start = i + 1
		}
	}
	if len(titles) < 2 {
		return nil
	}
	return titles
}

func plainShoppingDraft(titles []string, homes []store.Home) (store.ShoppingDraft, string) {
	var d store.ShoppingDraft
	if len(titles) < 2 || len(titles) > 20 {
		return d, missingProduct
	}
	for _, title := range titles {
		if utf8.RuneCountInString(title) > 160 || strings.ContainsFunc(title, unicode.IsControl) {
			return d, missingProduct
		}
	}
	for _, h := range homes {
		if h.Main && !h.Archived && h.ID != 0 {
			return store.ShoppingDraft{HomeID: h.ID, HomeName: h.Name, Titles: titles}, ""
		}
	}
	return d, unknownHome
}

func homeForms(name string) []string {
	forms := []string{"для дома " + name, "в дом " + name, "дом " + name, "для " + name, "в " + name, "на " + name}
	if strings.HasSuffix(name, "а") {
		stem := strings.TrimSuffix(name, "а")
		forms = append(forms, "в "+stem+"у", "на "+stem+"у", "для "+stem+"и", "для "+stem+"ы")
	}
	if name == "дом" {
		forms = append(forms, "для дома", "домой")
	}
	if name == "дача" {
		forms = append(forms, "на даче")
	}
	if name == "квартира" {
		forms = append(forms, "в квартире")
	}
	return forms
}

// Speech recognition can omit commas. Only split a run of individually
// recognizable groceries, keeping quantities and multi-word names intact.
var groceryWord = regexp.MustCompile(`(?i)^(?:яйца|огурцы|хлеб|батон|молоко|сыр|масло|сметана|сметану|кефир|творог|йогурт|сливки|` +
	`помидоры|томаты|морковь|картофель|картошку|лук|чеснок|капусту|перец|зелень|яблоки|бананы|апельсины|лимоны|груши|` +
	`рис|гречку|макароны|муку|соль|сахар|кофе|чай|сок|воду|мясо|рыбу|курицу|колбасу|сосиски|печенье|шоколад)$`)

// A quantity starts a new item only when a product follows the unit.
// "яйца 2 пачки колбасы" splits, while "яйца 2 пачки" stays intact.
var quantityStart = regexp.MustCompile(`(?i)(?:^|\s)(?:\d+(?:[,.]\d+)?|один|одну|одна|два|две|три|четыре|пять|шесть|семь|восемь|девять|десять|полтора|полторы)\s+` +
	`(?:пач(?:ку|ка|ки|ек)|упаков(?:ку|ка|ки|ок)|бутыл(?:ку|ка|ки|ок)|банк(?:у|а|и)|банок|пакет(?:а|ов)?|короб(?:ку|ка|ки|ок)|штук(?:у|а|и)?|шт|кг|кило(?:грамм(?:а|ов)?)?|г|грамм(?:а|ов)?|л|мл|литр(?:а|ов)?)\.?\s+\p{L}`)

func splitGroceries(title string) []string {
	matches := quantityStart.FindAllStringIndex(title, -1)
	if len(matches) == 0 {
		return splitSingleWords(title)
	}
	var items []string
	if first := matches[0][0]; first > 0 {
		items = splitSingleWords(strings.TrimSpace(title[:first]))
	}
	for i, match := range matches {
		end := len(title)
		if i+1 < len(matches) {
			end = matches[i+1][0]
		}
		items = append(items, strings.TrimSpace(title[match[0]:end]))
	}
	return items
}

func splitSingleWords(title string) []string {
	words := strings.Fields(title)
	if len(words) > 1 {
		for _, word := range words {
			if !groceryWord.MatchString(word) {
				return []string{title}
			}
		}
		return words
	}
	return []string{title}
}

func purchaseDraft(text string, homes []store.Home) (store.ShoppingDraft, string) {
	var d store.ShoppingDraft
	command := buyCommand.FindString(text)
	d.Planned = strings.Contains(strings.ToLower(command), "запланир")
	body := strings.TrimSpace(strings.Trim(text[len(command):], " ,.:;!?—-"))
	// Match a complete destination at either end. Prefer the longest name.
	key := func(s string) string { return strings.ReplaceAll(strings.ToLower(s), "ё", "е") }
	words := strings.Fields(body)
	normalized := key(strings.Join(words, " "))
	var dest store.Home
	best, ambiguous := 0, false
	content := body
	for _, h := range homes {
		if h.Main && best == 0 {
			dest = h
		}
		for _, form := range homeForms(key(strings.Join(strings.Fields(h.Name), " "))) {
			n := len(strings.Fields(form))
			if n < best || n > len(words) {
				continue
			}
			var rest string
			switch {
			case normalized == form:
				rest = ""
			case strings.HasSuffix(normalized, " "+form):
				rest = strings.Join(words[:len(words)-n], " ")
			case strings.HasPrefix(normalized, form+" "), strings.HasPrefix(normalized, form+", "), strings.HasPrefix(normalized, form+": "):
				rest = strings.Join(words[n:], " ")
			default:
				continue
			}
			if n == best && dest.ID != h.ID {
				ambiguous = true
				continue
			}
			if n > best {
				ambiguous = false
			}
			best, dest, content = n, h, strings.Trim(rest, " ,.:;!?—-")
		}
	}
	if best > 0 && homeHint.MatchString(normalized) && (strings.HasPrefix(normalized, "для дома ") || strings.HasPrefix(normalized, "в дом ")) && best == 2 {
		return d, unknownHome
	}
	if ambiguous || dest.ID == 0 || dest.Archived || homeHint.MatchString(key(content)) || strings.HasPrefix(key(content), "в ") {
		return d, unknownHome
	}
	d.HomeID, d.HomeName = dest.ID, dest.Name
	// Preserve decimal quantities such as "1,5 литра".
	if strings.ContainsRune(content, '\x00') {
		return d, missingProduct
	}
	content = decimal.ReplaceAllString(content, "$1\x00$2")
	for _, title := range products.Split(content, -1) {
		title = strings.ReplaceAll(title, "\x00", ",")
		title = strings.TrimSpace(title)
		if title == "" || strings.ContainsFunc(title, unicode.IsControl) {
			return d, missingProduct
		}
		for _, item := range splitGroceries(title) {
			if len(d.Titles) >= 20 || utf8.RuneCountInString(item) > 160 {
				return d, missingProduct
			}
			d.Titles = append(d.Titles, item)
		}
	}
	return d, ""
}

var categoryMarker = regexp.MustCompile(`(?i)[\s,;.!?]+(?:(?:в|во)\s+(?:категорию|список)|категория)[\s:]+`)

func categoryKey(s string) string {
	return strings.ReplaceAll(strings.ToLower(strings.Join(strings.Fields(strings.Trim(s, " «»\".,:;!?")), " ")), "ё", "е")
}

// Match an occasion only at the edges of the product list. An arbitrary
// "на ..." can be part of a product, so don't guess its word boundaries.
func occasion(body string, homes []store.Home, categories []store.ShoppingCategory) (string, string) {
	words := strings.Fields(body)
	best := 0
	label, rest := "", body
	match := func(name, spoken string) {
		phrase := "на " + categoryKey(spoken)
		n := len(strings.Fields(phrase))
		if n <= best || n > len(words) {
			return
		}
		var items []string
		switch {
		case categoryKey(strings.Join(words[:n], " ")) == phrase:
			items = words[n:]
		case categoryKey(strings.Join(words[len(words)-n:], " ")) == phrase:
			items = words[:len(words)-n]
		default:
			return
		}
		for _, h := range homes {
			for _, form := range homeForms(categoryKey(h.Name)) {
				if phrase == form {
					return
				}
			}
		}
		best, label, rest = n, name, strings.Trim(strings.Join(items, " "), " ,.:;!?—-")
	}
	for _, c := range categories {
		match(c.Name, c.Name)
	}
	// This common occasion has a known boundary even when the list is missing.
	match("Новый год", "новый год")
	match("Новый год", "новй год")
	return rest, label
}

func shoppingDraft(text string, homes []store.Home, categories []store.ShoppingCategory) (store.ShoppingDraft, string, bool, string) {
	// Separate a trailing category before parsing the house and the products.
	// Both "на дачу в категорию X" and "в категорию X на дачу" work.
	label := ""
	start := len(buyCommand.FindString(text))
	idx := categoryMarker.FindStringIndex(text[start:])
	if idx != nil {
		label = strings.Trim(text[start+idx[1]:], " .,!?:;")
		text = strings.TrimSpace(text[:start+idx[0]])
		exact := false
		for _, c := range categories {
			if categoryKey(c.Name) == categoryKey(label) {
				exact = true
				break
			}
		}
		if !exact {
			words := strings.Fields(label)
			longest := 0
			for _, home := range homes {
				for _, form := range homeForms(categoryKey(home.Name)) {
					n := len(strings.Fields(form))
					if n > longest && n < len(words) && strings.HasSuffix(categoryKey(label), " "+form) {
						longest = n
					}
				}
			}
			if longest > 0 {
				cut := len(words) - longest
				text += " " + strings.Join(words[cut:], " ")
				label = strings.Join(words[:cut], " ")
			}
		}
	}
	if idx == nil {
		body, occasionName := occasion(text[start:], homes, categories)
		if occasionName != "" {
			label = occasionName
			text = text[:start] + body
		}
	}
	d, msg := purchaseDraft(text, homes)
	list := "Ближайшие"
	if idx == nil && label == "" {
		if d.Planned {
			list = "Запланированные"
		}
		return d, list, false, msg
	}
	d.Planned = false
	key := categoryKey(label)
	for _, c := range categories {
		if categoryKey(c.Name) == key {
			if d.CategoryID != 0 {
				return d, list, true, msg
			}
			d.CategoryID = c.ID
			d.CategoryName = c.Name
		}
	}
	if d.CategoryID != 0 {
		return d, d.CategoryName, false, msg
	}
	switch key {
	case "ближайшие", "ближайших", "обычные", "основные", "покупок":
	case "запланированные", "запланированных", "планируемые":
		d.Planned = true
		list = "Запланированные"
	default:
		return d, list, true, msg
	}
	return d, list, false, msg
}

func (w *Worker) resolveBasket(ctx context.Context, r request, i ai.Intent) plan {
	homes, err := w.assistant.db.Shopping(ctx, r.link.FamilyID)
	if err != nil {
		return answer(unavailable)
	}
	var d store.ShoppingDraft
	list, msg := "Ближайшие", ""
	if i.Kind == "list" {
		d, msg = plainShoppingDraft(i.Shopping.Titles, homes)
	} else {
		cats, err := w.assistant.db.ShoppingCategories(ctx, r.link.FamilyID)
		if err != nil {
			return answer(unavailable)
		}
		if i.Kind == "purchase" {
			var fallback bool
			d, list, fallback, msg = shoppingDraft(r.text, homes, cats)
			if msg == missingProduct && len(buyCommand.FindString(r.text)) < len(r.text) {
				return answer(msg)
			}
			if fallback {
				return clarify("Уточните название категории. Покупки не добавлены.")
			}
			if d.CategoryID == 0 && !d.Planned && strings.Contains(strings.ToLower(buyCommand.FindString(r.text)), "запланир") {
				return clarify(unclear)
			}
		} else {
			if i.Shopping.Home == "" && homeHint.MatchString(categoryKey(r.text)) {
				return clarify(unknownHome)
			}
			if i.Shopping.Category == "" && !i.Shopping.Planned && categoryMarker.MatchString(r.text) {
				return clarify("Уточните название категории. Покупки не добавлены.")
			}
			d, list, msg = modelBasket(i.Shopping, homes, cats)
		}
	}
	if msg == missingProduct && i.Kind == "list" {
		return answer(msg)
	}
	if msg != "" {
		return clarify(msg)
	}
	text := fmt.Sprintf("🛒 %s · %s\nСемья: %s\n\n• %s\n\nДобавить в покупки? Подтвердите в течение 15 минут.", d.HomeName, list, r.link.Family, strings.Join(d.Titles, "\n• "))
	return plan{draft: store.Draft{Shopping: &d}, reply: store.Reply{Text: text, Button: "✅ Добавить", Editor: true}}
}

// Resolve names against this family only. A model cannot supply database IDs.
func modelBasket(b ai.Basket, homes []store.Home, categories []store.ShoppingCategory) (store.ShoppingDraft, string, string) {
	var d store.ShoppingDraft
	if len(b.Titles) == 0 || len(b.Titles) > 20 {
		return d, "", missingProduct
	}
	for _, title := range b.Titles {
		if !store.ValidPurchaseTitle(title) {
			return d, "", missingProduct
		}
		d.Titles = append(d.Titles, strings.TrimSpace(title))
	}
	for _, h := range homes {
		if h.Archived {
			continue
		}
		if (b.Home == "" && h.Main) || (b.Home != "" && categoryKey(h.Name) == categoryKey(b.Home)) {
			if d.HomeID != 0 {
				return d, "", unknownHome
			}
			d.HomeID, d.HomeName = h.ID, h.Name
		}
	}
	if d.HomeID == 0 {
		return d, "", unknownHome
	}
	if b.Category != "" {
		for _, c := range categories {
			if categoryKey(c.Name) == categoryKey(b.Category) {
				if d.CategoryID != 0 || b.Planned {
					return d, "", unclear
				}
				d.CategoryID, d.CategoryName = c.ID, c.Name
			}
		}
		if d.CategoryID != 0 {
			return d, d.CategoryName, ""
		}
		switch categoryKey(b.Category) {
		case "ближайшие":
			if b.Planned {
				return d, "", unclear
			}
		case "запланированные":
			b.Planned = true
		default:
			return d, "", "Уточните название категории. Покупки не добавлены."
		}
	}
	d.Planned = b.Planned
	if b.Planned {
		return d, "Запланированные", ""
	}
	return d, "Ближайшие", ""
}
