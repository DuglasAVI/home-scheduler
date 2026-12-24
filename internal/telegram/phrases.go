package telegram

import (
	"strings"
	"unicode"
)

// Alternatives are literal token sequences. Punctuation and case are handled
// once, independently of the vocabulary of each module.
type phrases map[string][][]string

func vocabulary(forms []string) phrases {
	p := make(phrases)
	for _, form := range forms {
		words := strings.Fields(form)
		p[words[0]] = append(p[words[0]], words[1:])
	}
	return p
}

func nextWord(text string) (string, string) {
	skip := func(r rune) bool { return unicode.IsSpace(r) || strings.ContainsRune(",.:;!?—-", r) }
	n := strings.IndexFunc(text, skip)
	if n < 0 {
		return strings.ToLower(text), ""
	}
	return strings.ToLower(text[:n]), strings.TrimLeftFunc(text[n:], skip)
}

func (p phrases) FindString(text string) string {
	word, rest := nextWord(text)
	for _, prefix := range []string{"пожалуйста", "мне", "нам"} {
		if word == prefix {
			word, rest = nextWord(rest)
		}
	}
	best := 0
forms:
	for _, form := range p[word] {
		tail := rest
		for _, part := range form {
			var token string
			token, tail = nextWord(tail)
			if token != part {
				continue forms
			}
		}
		if token, after := nextWord(tail); token == "пожалуйста" {
			tail = after
		}
		best = max(best, len(text)-len(tail))
	}
	return text[:best]
}

func (p phrases) MatchString(text string) bool { return p.FindString(text) != "" }

// A question about the schedule or a recurrence request is not a new
// single event. Check after removing dates so both word orders work.
var scheduleQuery = vocabulary([]string{
	"что", "когда", "где", "какие", "покажи", "покажите", "список", "планы",
	"повтор", "повторять", "повтори", "повторяй",
})

var reminderCommand = vocabulary([]string{
	"напоминание", "напомни", "напомни мне", "напомните", "напомните мне",
})

var buyCommand = shoppingPhrases()

func shoppingPhrases() phrases {
	p := []string{"купи", "купите", "давай купим", "давайте купим", "добавь в покупки", "добавь в список покупок", "добавь в покупок"}
	for _, want := range []string{"", "надо", "нужно", "необходимо", "хочу", "хотим"} {
		p = append(p, want+" купить")
		if want != "" {
			p = append(p, want+" будет купить")
		}
	}
	for _, verb := range []string{"запланируй", "запланируйте", "запланировать"} {
		for _, noun := range []string{"покупку", "покупки", "купить", "пукупку", "пукупки"} {
			for _, want := range []string{"", "надо", "нужно", "необходимо"} {
				p = append(p, want+" "+verb+" "+noun)
			}
		}
	}
	return vocabulary(p)
}

var changeCommand = editPhrases()

func editPhrases() phrases {
	var p []string
	for _, verb := range strings.Fields("измени измените изменить поменяй поменяйте поменять перенеси перенесите перенести отредактируй отредактируйте исправь исправьте обнови обновите") {
		for _, field := range []string{"", "запись", "заметку", "стикер", "событие", "карточку", "напоминание", "время записи", "время заметки", "время события"} {
			p = append(p, verb+" "+field)
		}
	}
	return vocabulary(p)
}
