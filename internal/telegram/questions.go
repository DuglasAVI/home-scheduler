package telegram

import (
	"fmt"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/ai"
)

// Questions never create a draft from partial or unvalidated model output.
// Give a complete example because each new Telegram message is independent.
func question(r request, reason ai.Problem) plan {
	p, reminder := scheduleParts(ai.QuestionBody(r.text), r.now)
	const example = " Пришлите одной фразой, например «Завтра в 13:30 забрать заказ»."
	switch {
	case reason == ai.ReminderLimit:
		return answer("За сколько времени напомнить? Можно выбрать до 7 дней до события. Пришлите команду целиком с новым интервалом.")
	case cancellation(p.Title):
		return answer("Удаление и отмена событий через бота пока недоступны. Откройте запись в календаре на сайте.")
	case p.InvalidDate:
		return answer("Такой даты в календаре нет. Уточните число, месяц и при необходимости год.")
	case p.MultipleDays || p.MultipleTimes:
		return answer("Какую дату и время выбрать? Для каждого события пришлите отдельное сообщение." + example)
	case p.InvalidTime || reason == ai.BadTime:
		return answer("Во сколько должно начаться событие? Повторите запрос со временем от 00:00 до 23:59." + example)
	case reason == ai.BadBasket:
		return answer("Какие товары добавить? Пришлите до 20 позиций через запятую или с новой строки.")
	case reason == ai.BadEdit || changeCommand.MatchString(r.text):
		return answer("Какую запись изменить и что в ней поменять? " + changeHelp)
	case buyCommand.MatchString(r.text):
		return answer("Добавить товар в покупки или напомнить о покупке? Пришлите одну команду, например «Купить хлеб» или «Создай карточку завтра в 13:30 купить хлеб».")
	case p.Qualified:
		return answer("Уточните дату и время события в 24-часовом формате." + example)
	case p.Date == "" && p.Time != "":
		return answer(fmt.Sprintf("На какой день запланировать событие в %s? Повторите сообщение с датой.", p.Time))
	case p.Date != "" && p.Title == "":
		return answer("Что нужно сделать? Добавьте название события к дате и времени." + example)
	case reminder && p.Time == "":
		return answer("На какое время поставить напоминание? Пришлите команду целиком, например «Напомни завтра в 13 позвонить».")
	case p.Date != "" && p.Time == "":
		return answer("На какое время запланировать событие или оставить его на весь день? Повторите сообщение с уточнением.")
	case p.Date != "" && p.Time != "":
		day, _ := time.Parse(time.DateOnly, p.Date)
		return answer(fmt.Sprintf("Правильно понял, что событие нужно запланировать на %s в %s? Пришлите дату, время и одно действие одной фразой.", day.Format("02.01.2006"), p.Time))
	case reason == ai.BadDate || ai.HasCalendarCommand(r.text):
		return answer("На какую дату создать карточку?" + example)
	default:
		return answer("Что сделать — создать карточку, изменить запись или добавить покупки? Пришлите одну команду с нужными деталями." + example)
	}
}
