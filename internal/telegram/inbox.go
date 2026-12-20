package telegram

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/ai"
	"github.com/DuglasAVI/home-scheduler/internal/store"
)

// Control commands and callbacks are completed inline before advancing the
// cursor. Only private, linked draft requests enter the durable async path.
// Do not persist group messages, link codes, audio, or Telegram profiles.
func (w *Worker) acceptUpdate(ctx context.Context, u Update) error {
	m := u.Message
	if w.assistant != nil && u.Callback == nil && privateSender(m) && !strings.HasPrefix(strings.TrimSpace(m.Text), "/") && (strings.TrimSpace(m.Text) != "" || m.Voice != nil) {
		if reason := invalidMessage(m); reason != "" {
			if _, err := w.client.SendMessage(ctx, m.Chat.ID, reason); err != nil {
				w.log.Warn("Telegram input warning unavailable")
			}
			return w.store.SetWorkerState(ctx, "telegram_update_offset", u.UpdateID+1)
		}
		data, err := json.Marshal(incoming{Text: strings.TrimSpace(m.Text), Voice: m.Voice})
		if err != nil {
			return err
		}
		linked, err := w.assistant.db.QueueMessage(ctx, w.botID, u.UpdateID, m.From.ID, m.ID, m.Voice != nil, data)
		if err != nil || linked {
			return err
		}
		if _, err = w.client.SendMessage(ctx, m.Chat.ID, linkHelp); err != nil {
			w.log.Warn("Telegram link help unavailable")
		}
	} else {
		w.handleUpdate(ctx, u)
	}
	return w.store.SetWorkerState(ctx, "telegram_update_offset", u.UpdateID+1)
}

type incoming struct {
	Text  string
	Voice *Voice
}

func (w *Worker) inboxLoop(ctx context.Context, paid bool) {
	for ctx.Err() == nil {
		j, err := w.assistant.db.ClaimMessage(ctx, w.botID, paid)
		if err != nil {
			if !errors.Is(err, sql.ErrNoRows) && ctx.Err() == nil {
				w.log.Error("claim Telegram inbox")
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(time.Second):
			}
			continue
		}
		start := time.Now()
		work, cancel := context.WithTimeout(ctx, 70*time.Second)
		err = w.processMessage(work, j)
		cancel()
		if ctx.Err() != nil {
			return
		}
		w.log.Info("Telegram inbox", "ai", paid, "attempt", j.Attempts, "elapsed_ms", time.Since(start).Milliseconds(), "ok", err == nil)
		if err == nil {
			continue
		}
		delay := time.Second << j.Attempts
		var apiErr *APIError
		if errors.As(err, &apiErr) {
			delay = max(delay, apiErr.RetryAfter)
		}
		if j.Attempts >= 5 {
			delay = 0
			w.log.Error("Telegram inbox attempts exhausted", "ai", paid)
		}
		if e := w.assistant.db.FinishMessage(ctx, j, delay); e != nil {
			w.log.Warn("reschedule Telegram inbox")
		}
	}
}

func (w *Worker) processMessage(ctx context.Context, j store.InboxJob) error {
	db := w.assistant.db
	link, err := db.DictationUser(ctx, j.Sender)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && link.ID != j.Link) {
		return db.FinishMessage(ctx, j, 0)
	}
	if err != nil {
		return err
	}
	var input incoming
	var reply store.Reply
	m := &Message{ID: j.Message, From: User{ID: j.Sender}, Chat: Chat{ID: j.Sender, Type: "private"}}
	if j.Reply != nil {
		if err = json.Unmarshal(j.Reply, &reply); err != nil {
			return err
		}
	} else {
		if err = json.Unmarshal(j.Request, &input); err != nil {
			return err
		}
		m.Text, m.Voice = input.Text, input.Voice
		p, escalate := w.prepare(ctx, m, link, &j)
		if escalate {
			return db.RouteToAI(ctx, j)
		}
		if p.reply.Text == unavailable {
			return errors.New("prepare Telegram request")
		}
		if p.reply.Text == "" {
			return db.FinishMessage(ctx, j, 0)
		}
		reply, err = db.StageReply(ctx, j.Link, &j, p.draft, p.reply)
		if err != nil {
			return err
		}
	}
	// Membership may change while SpeechKit or the model is running.
	current, err := db.DictationUser(ctx, j.Sender)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && current.ID != j.Link) {
		return db.FinishMessage(ctx, j, 0)
	}
	if err != nil {
		return err
	}
	if err = w.deliver(ctx, m, reply); err != nil {
		return err
	}
	return db.FinishMessage(ctx, j, 0)
}

func (w *Worker) deliver(ctx context.Context, m *Message, r store.Reply) error {
	if r.Token == "" {
		_, err := w.client.SendMessage(ctx, m.Chat.ID, r.Text)
		return err
	}
	return w.sendPreview(ctx, m, r)
}

func invalidMessage(m *Message) string {
	if v := m.Voice; v != nil && (v.Duration < 0 || v.Duration > 30 || v.Size < 0 || v.Size > 1_000_000 || v.FileID == "" || strings.ContainsRune(v.FileID, 0)) {
		return voiceLimit
	}
	if strings.ContainsRune(m.Text, 0) {
		return "Удалите управляющие символы из текста."
	}
	if len([]rune(strings.TrimSpace(m.Text))) > 1000 {
		return "Сократите текст до 1000 символов."
	}
	return ""
}

// The local consumer never waits for a slot on a remote API. An unresolved
// request changes lanes without having spent either quota.
func (w *Worker) prepare(ctx context.Context, m *Message, l store.DictationLink, j *store.InboxJob) (plan, bool) {
	if reason := invalidMessage(m); reason != "" {
		return answer(reason), false
	}
	loc, err := time.LoadLocation(l.Zone)
	if err != nil {
		return answer(unavailable), false
	}
	r := request{text: strings.TrimSpace(m.Text), link: l, now: w.now().In(loc)}
	if j != nil {
		r.now = j.Received.In(loc)
	}
	a := w.assistant
	calendars, err := a.db.MemberCalendars(ctx, l.FamilyID)
	if err != nil {
		return answer(unavailable), false
	}
	for _, cal := range calendars {
		if cal.OwnerID == l.UserID && cal.State == "active" {
			r.calendars = append(r.calendars, cal)
		}
	}
	p := clarify(unclear)
	route := "voice"
	if m.Voice == nil {
		var intent ai.Intent
		intent, route = classify(r, rules)
		p = w.resolve(ctx, r, intent)
	}
	if p.reply.Text == unavailable {
		return p, false
	}
	paid := m.Voice != nil || p.ambiguous
	w.log.Info("Telegram route", "rule", route, "ai", paid)
	if paid && !a.ai.Ready() {
		if m.Voice != nil || p.reply.Text == unclear {
			return answer(disabled), false
		}
		return p, false
	}
	if paid && j != nil && !j.AI {
		return plan{}, true
	}
	if paid {
		return w.interpret(ctx, m, r, p, j), false
	}
	err = a.db.ReserveLocalCommand(ctx, m.From.ID, m.ID)
	switch {
	case errors.Is(err, store.ErrLimit):
		return answer("Слишком много текстовых команд. Повторите через минуту."), false
	case errors.Is(err, store.ErrDuplicate):
		if j == nil || j.Attempts == 1 {
			return plan{}, false
		}
	case err != nil:
		return answer(unavailable), false
	}
	return p, false
}

func (w *Worker) interpret(ctx context.Context, m *Message, r request, fallback plan, j *store.InboxJob) plan {
	a := w.assistant
	seconds := 0
	if m.Voice != nil {
		seconds = max(1, m.Voice.Duration)
	}
	tg, msg := m.From.ID, m.ID
	err := a.db.ReserveAI(ctx, tg, msg, seconds)
	if errors.Is(err, store.ErrDuplicate) && j != nil && j.Attempts > 1 {
		// A crash before staging may have incurred a provider charge. Keep the
		// previous reservation and budget this attempt independently. Real
		// Telegram message IDs are positive.
		msg = -(j.Update*8 + int64(j.Attempts))
		err = a.db.ReserveAI(ctx, tg, msg, seconds)
	}
	switch {
	case errors.Is(err, store.ErrLimit):
		return answer("Достигнут лимит ИИ. Попробуйте позже или создайте запись на сайте.")
	case errors.Is(err, store.ErrDuplicate):
		return plan{}
	case err != nil:
		return answer(unavailable)
	}
	if m.Voice != nil {
		b, e := w.client.voiceBytes(ctx, m.Voice)
		if e != nil {
			return answer(voiceLimit)
		}
		r.text, err = a.ai.Transcribe(ctx, b)
		if errors.Is(err, ai.ErrUnclear) {
			return answer(unclear)
		}
		if err != nil {
			return answer("Не удалось распознать речь. Попробуйте текстом.")
		}
	}
	intent, cost, err := a.ai.Interpret(ctx, r.text, r.now, r.calendars)
	if cost > 0 {
		cost += int64((seconds+14)/15) * 162600
		if a.db.ChargeAI(ctx, tg, msg, cost) != nil {
			w.log.Warn("AI usage adjustment failed")
		}
	}
	switch {
	case errors.Is(err, ai.ErrFormat):
		return answer("Сервис вернул некорректный формат ответа. Ничего не сохранено.")
	case errors.Is(err, ai.ErrCalendar):
		return answer("Уточните название календаря. Ничего не сохранено.")
	case errors.Is(err, ai.ErrUnclear):
		return fallback
	case err != nil:
		return answer("Сервис разбора недоступен. Попробуйте позже.")
	}
	return w.resolve(ctx, r, intent)
}
