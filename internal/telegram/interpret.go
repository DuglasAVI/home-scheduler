package telegram

import (
	"context"
	"errors"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/ai"
	"github.com/DuglasAVI/home-scheduler/internal/store"
)

// Keep the correction key stable across inbox redeliveries. Telegram IDs
// are positive, and crash recovery keys (-update*8-attempt) are near zero.
func correctionID(message int64) int64 { return -(1 << 62) - message }

func (w *Worker) modelPlan(ctx context.Context, r request, fallback plan, tg, billingID, originalID int64, seconds int) plan {
	a := w.assistant
	intent, cost, err := a.ai.Interpret(ctx, r.text, r.now, r.calendars)
	w.recordInterpretation(ctx, tg, billingID, seconds, cost, err, false)
	reason := ai.Diagnose(err)
	if reason.Repairable() && ctx.Err() == nil {
		// Reserve independently before spending anything. The first call is
		// accounted for even if the second call fails. Never repeat SpeechKit.
		id := correctionID(originalID)
		if e := a.db.ReserveAI(ctx, tg, id, 0); e == nil {
			intent, cost, err = a.ai.Correct(ctx, r.text, r.now, r.calendars, reason)
			w.recordInterpretation(ctx, tg, id, 0, cost, err, true)
		} else {
			skip := "storage"
			if errors.Is(e, store.ErrLimit) {
				skip = "quota"
			}
			if errors.Is(e, store.ErrDuplicate) {
				skip = "already_attempted"
			}
			w.log.Info("Telegram correction skipped", "reason", skip)
		}
	}
	if err == nil {
		// Voice still requires a validated model response. For an explicit
		// all-day reminder use the same defaults as its typed equivalent.
		if seconds > 0 && intent.Kind == "calendar" {
			if local, ok := datedRule(r); ok && local.Entry.RemindMinutes != nil && local.Entry.StartTime == "" {
				intent = local
			}
		}
		p := w.resolve(ctx, r, intent)
		outcome := "draft"
		if p.ambiguous {
			outcome = "needs_clarification"
		} else if p.reply.Button == "" {
			outcome = "no_draft"
		}
		w.log.Info("Telegram interpretation result", "action", intent.Kind, "outcome", outcome)
		if p.reply.Text == unclear {
			return question(r, ai.Diagnose(ai.ErrUnclear))
		}
		return p
	}
	switch {
	case errors.Is(err, ai.ReminderLimit):
		return question(r, ai.ReminderLimit)
	case errors.Is(err, ai.ErrCalendar):
		return answer("Какой календарь вы имели в виду? Повторите запрос с точным названием календаря.")
	case errors.Is(err, ai.ErrUnclear), ai.Diagnose(err).Repairable():
		if fallback.reply.Text != "" && fallback.reply.Text != unclear {
			return fallback
		}
		return question(r, ai.Diagnose(err))
	default:
		return answer("Сервис разбора недоступен. Попробуйте позже.")
	}
}

func (w *Worker) recordInterpretation(ctx context.Context, tg, id int64, seconds int, cost int64, err error, correction bool) {
	w.log.Info("Telegram interpretation", "reason", ai.Diagnose(err), "correction", correction)
	if cost <= 0 {
		return
	}
	cost += int64((seconds+14)/15) * 162600
	// A completed provider call is billable even if the job just timed out.
	billing, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Second)
	defer cancel()
	if w.assistant.db.ChargeAI(billing, tg, id, cost) != nil {
		w.log.Warn("AI usage adjustment failed")
	}
}
