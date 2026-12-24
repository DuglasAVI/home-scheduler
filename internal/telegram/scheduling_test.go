package telegram

import (
	"strings"
	"testing"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/ai"
)

func TestLocalCalendar(t *testing.T) {
	now := time.Date(2026, 12, 24, 14, 56, 9, 0, time.FixedZone("MSK", 10800))
	for _, clock := range []string{"13:30", "13-30", "13.30", "13 30"} {
		for _, s := range []string{"забрать стуль из озона в городе в субботу в " + clock, "Создай карточку в субботу в " + clock + " забрать стуль из озона в городе", "В " + clock + " в субботу забрать стуль из озона в городе"} {
			i, rule := classify(request{text: s, now: now}, rules)
			if rule != "dated_note" || i.Entry.Title != "забрать стуль из озона в городе" || i.Entry.EntryDate != "2026-12-26" || i.Entry.StartTime != "13:30" {
				t.Error(s, rule, i)
			}
		}
		c, ok := parseChange("Измени запись #15, новое время "+clock, now)
		if !ok || c.clock != "13:30" || c.query != "#15" {
			t.Error(clock, c)
		}
	}
	for _, s := range []string{"В следующую субботу в 12:00 забрать заказ", "в субботу следующей недели в 12:00 забрать", "в 13:30 забрать в субботу в календарь Работа", "Каждую субботу в 13:30 забрать заказ", "напомни завтра в 14-30 забрать заказ", "Завтра в 13:30 купить сыр", "Создай карточку в 13:00 завтра в заметку добавь номер", "завтра в 14:00 встреча и купи молоко", "позвонить маме завтра в 13:00 и папе в 14:00", "перенеси стул на завтра в 13-30", "сегодня в 18:00 завтра в 19:00 забрать", "В субботу с 10:00 до 13:30 забрать"} {
		if _, ok := datedRule(request{text: s, now: now}); ok {
			t.Error("wrong local action", s)
		}
	}
	for _, s := range []string{"огурцы, молоко 1,5 л", "стул 13-30 см, стол", "Купи молоко 1.50 л, сыр"} {
		i, _ := classify(request{text: s, now: now}, rules)
		if i.Kind != "list" && i.Kind != "purchase" {
			t.Error("unexpected calendar", s, i)
		}
	}
}
func TestQuestions(t *testing.T) {
	for s, want := range map[string]string{"Забрать в 13-30": "На какой день", "Завтра в 25:00 забрать": "Во сколько", "Забрать завтра в 11:30 или 14:00": "Какую дату и время", "Завтра в 13:30": "Что нужно сделать", "забрать заказ в субботу": "На какое время", "Купить хлеб в субботу": "покупки"} {
		p := question(request{text: s, now: time.Now()}, ai.Diagnose(ai.ErrUnclear))
		if p.reply.Button != "" || !strings.Contains(p.reply.Text, want) {
			t.Error(s, p.reply)
		}
	}
}

func TestAmbiguousSchedule(t *testing.T) {
	for s, want := range map[string]string{
		"Забрать заказ в субботу в 8-30 вечера":                "24-часовом",
		"В 8.30 вечера в субботу забрать заказ":                "24-часовом",
		"В субботу в 2:30 ночи забрать заказ":                  "24-часовом",
		"В следующую субботу в 8:30 забрать заказ":             "24-часовом",
		"Забрать заказ в субботу в 13-30 или 14-30":            "Какую дату и время",
		"Создай карточку врач, в заметку добавь завтра в 9-30": "На какую дату",
		"Отмени тренировку завтра в 13:30":                     "отмена",
		"Удали ужин в субботу в 13-30":                         "отмена",
		"Завтра в 15:00 пожалуйста, отмените обед":             "отмена",
	} {
		r := request{text: s, now: time.Now()}
		if i, route := classify(r, rules); i.Kind != "" {
			t.Error(s, route, i)
		}
		p := question(r, ai.Diagnose(ai.ErrUnclear))
		if p.reply.Button != "" || !strings.Contains(p.reply.Text, want) || strings.Contains(p.reply.Text, "Правильно понял") {
			t.Error(s, p.reply)
		}
	}
}
