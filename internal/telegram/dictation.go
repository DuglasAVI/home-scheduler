package telegram

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/ai"
	"github.com/DuglasAVI/home-scheduler/internal/calendar"
	"github.com/DuglasAVI/home-scheduler/internal/store"
)

type assistant struct {
	db    *store.Postgres
	ai    ai.Client
	slots chan struct{}
}

func (w *Worker) EnableDictation(db *store.Postgres, client ai.Client) {
	w.assistant = &assistant{db: db, ai: client, slots: make(chan struct{}, 2)}
}

const linkHelp = "Для диктовки откройте на сайте Настройки → Диктовка в Telegram → Подключить диктовку. Отправьте полученную команду мне в личном чате."
const dictateHelp = "Пришлите голосовое до 30 секунд или текст с датой. Например, «Завтра в 17:00 забрать заказ, напомни за час». По умолчанию запишу в семейный календарь. Для личного скажите, например, «в календарь Работа».\n\nЧтобы изменить запись, напишите «Измени запись к логопеду на завтра, новое время 15:00».\n\nПришлите две или больше покупок через запятую или с новой строки, например «морковь, картофель, фарш говяжий». Предложу добавить их в «Ближайшие» основного дома.\n\nМожно указать дом, например «Купить в Город воду и бананы» или «Запланировать купить в Прио диван». Для отдельного списка добавьте «в категорию Новый год».\n\nДля распознавания речи и создания заметок используется Яндекс. Сохраню только после подтверждения. Отключить — /unlink."
const disabled = "Распознавание пока выключено. Администратору нужно настроить ключ Яндекса."
const unclear = "Не удалось однозначно разобрать заметку. Пришлите её заново с датой и одним событием. Если нужно напоминание, укажите, за сколько минут."
const voiceLimit = "Пришлите голосовое сообщение Telegram до 30 секунд и до 1 МБ."

func privateSender(m *Message) bool {
	return m != nil && m.Chat.Type == "private" && m.From.ID > 0 && m.From.ID == m.Chat.ID && !m.From.IsBot && m.SenderChat == nil
}

func (w *Worker) personal(ctx context.Context, m *Message) bool {
	a := w.assistant
	if a == nil || !privateSender(m) {
		return false
	}
	text := strings.TrimSpace(m.Text)
	send := func(s string) { _, _ = w.client.SendMessage(ctx, m.Chat.ID, s) }
	if strings.HasPrefix(text, "/") {
		fields := strings.Fields(text)
		cmd, target, _ := strings.Cut(fields[0], "@")
		if target != "" && !strings.EqualFold(target, w.username) {
			return false
		}
		switch strings.ToLower(cmd) {
		case "/link":
			if len(fields) != 2 || len(fields[1]) != 32 {
				send(linkHelp)
				return true
			}
			name, err := a.db.LinkDictation(ctx, m.From.ID, fields[1])
			switch {
			case errors.Is(err, calendar.ErrConflict):
				send("Привязка уже существует. Отключите её в настройках или командой /unlink.")
			case errors.Is(err, sql.ErrNoRows):
				send("Код недействителен или устарел. " + linkHelp)
			case err != nil:
				send(unavailable)
			default:
				send("Подключена семья «" + name + "». " + dictateHelp)
			}
		case "/unlink":
			if _, err := a.db.DB().ExecContext(ctx, `WITH gone AS (DELETE FROM dictation_links WHERE telegram_id=$1 RETURNING user_id)
 DELETE FROM dictation_codes WHERE user_id IN (SELECT user_id FROM gone)`, m.From.ID); err != nil {
				send(unavailable)
			} else {
				send("Диктовка отключена. Черновики удалены.")
			}
		case "/note":
			if l, err := a.db.DictationUser(ctx, m.From.ID); err == nil {
				send("Семья «" + l.Family + "». " + dictateHelp)
			} else {
				send(linkHelp)
			}
		default:
			return false
		}
		return true
	}
	if text == "" && m.Voice == nil {
		return false
	}
	l, err := a.db.DictationUser(ctx, m.From.ID)
	if errors.Is(err, sql.ErrNoRows) {
		send(linkHelp)
		return true
	}
	if err != nil {
		send(unavailable)
		return true
	}
	localCommand := m.Voice == nil && (buyCommand.MatchString(text) || changeCommand.MatchString(text))
	var titles []string
	if m.Voice == nil && !localCommand {
		titles = plainShoppingList(text)
	}
	if m.Voice != nil && !a.ai.Ready() {
		send(disabled)
		return true
	}
	if m.Voice != nil && (m.Voice.Duration < 0 || m.Voice.Duration > 30 || m.Voice.Size > 1_000_000 || m.Voice.FileID == "") {
		send(voiceLimit)
		return true
	}
	if len([]rune(text)) > 1000 {
		send("Сократите текст до 1000 символов.")
		return true
	}
	select {
	case a.slots <- struct{}{}:
		go func() {
			defer func() { <-a.slots }()
			job, cancel := context.WithTimeout(ctx, 45*time.Second)
			defer cancel()
			if msg := w.draft(job, m, l, text, titles); msg != "" {
				send(msg)
			}
		}()
	default:
		send("Сейчас обрабатываю другие заметки. Повторите через минуту.")
	}
	return true
}

func (c *Client) voiceBytes(ctx context.Context, v *Voice) ([]byte, error) {
	var f struct {
		Path string `json:"file_path"`
	}
	if err := c.call(ctx, "getFile", map[string]string{"file_id": v.FileID}, &f); err != nil || f.Path == "" || strings.Contains(f.Path, "..") {
		return nil, errors.New("getFile failed")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", c.baseURL+"/file/bot"+c.token+"/"+f.Path, nil)
	if err != nil {
		return nil, errors.New("file request failed")
	}
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, errors.New("file download failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return nil, errors.New("file unavailable")
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 1_000_001))
	if err != nil || len(b) > 1_000_000 || len(b) < 4 || string(b[:4]) != "OggS" {
		return nil, errors.New("invalid voice")
	}
	return b, nil
}

func (w *Worker) draft(ctx context.Context, m *Message, l store.DictationLink, text string, titles []string) string {
	a := w.assistant
	loc, err := time.LoadLocation(l.Zone)
	if err != nil {
		return unavailable
	}
	now := w.now().In(loc)
	calendars, err := a.db.MemberCalendars(ctx, l.FamilyID)
	if err != nil {
		return unavailable
	}
	own := []calendar.MemberCalendar{}
	for _, c := range calendars {
		if c.OwnerID == l.UserID && c.State == "active" {
			own = append(own, c)
		}
	}
	seconds := 0
	if m.Voice != nil {
		seconds = max(1, m.Voice.Duration)
	}
	local := m.Voice == nil && (titles != nil || buyCommand.MatchString(text) || changeCommand.MatchString(text))
	var in calendar.EntryInput
	if !local && m.Voice == nil {
		in, local = ai.LocalBooking(text, now, own)
	}
	if !local && !a.ai.Ready() {
		return disabled
	}
	if local {
		err = a.db.ReserveLocalCommand(ctx, m.From.ID, m.ID)
	} else {
		err = a.db.ReserveAI(ctx, m.From.ID, m.ID, seconds)
	}
	switch {
	case errors.Is(err, store.ErrLimit) && local:
		return "Слишком много текстовых команд. Повторите через минуту."
	case errors.Is(err, store.ErrLimit):
		return "Достигнут лимит диктовки. Попробуйте позже или создайте заметку на сайте."
	case errors.Is(err, store.ErrDuplicate):
		return ""
	case err != nil:
		return unavailable
	}
	if m.Voice != nil {
		b, e := w.client.voiceBytes(ctx, m.Voice)
		if e != nil {
			return voiceLimit
		}
		text, err = a.ai.Transcribe(ctx, b)
		if errors.Is(err, ai.ErrUnclear) {
			return unclear
		}
		if err != nil {
			w.log.Warn("SpeechKit", "error", err)
			return "Не удалось распознать речь. Попробуйте текстом."
		}
	}
	charge := func(cost int64) {
		if local {
			return
		}
		cost += int64((seconds+14)/15) * 162600
		if a.db.ChargeAI(ctx, m.From.ID, m.ID, cost) != nil {
			w.log.Warn("AI usage adjustment failed")
		}
	}
	text = strings.TrimSpace(text)
	if changeCommand.MatchString(text) {
		charge(0)
		return w.changePreview(ctx, m, l, text, now, own)
	}
	if titles != nil || buyCommand.MatchString(text) {
		charge(0)
		return w.shoppingPreview(ctx, m, l, text, titles)
	}
	if !local {
		var cost int64
		in, cost, err = a.ai.Parse(ctx, text, now, own)
		if cost > 0 || (cost == 0 && err == nil) {
			charge(cost)
		}
	}
	if errors.Is(err, ai.ErrFormat) {
		w.log.Warn("AI returned invalid draft format")
		return "Сервис вернул некорректный формат заметки. Запись не создана. Попробуйте ещё раз."
	}
	if errors.Is(err, ai.ErrCalendar) {
		return "Не нашёл этот календарь. Назовите свой личный календарь точнее или выберите семейный."
	}
	if errors.Is(err, ai.ErrUnclear) {
		w.log.Warn("Dictation rejected", "reason", err, "voice", m.Voice != nil)
		return unclear
	}
	if err != nil {
		w.log.Warn("AI parse", "error", err)
		return "Сервис разбора заметок недоступен. Попробуйте позже."
	}
	name := "Семейный"
	for _, c := range own {
		if c.ID == in.CalendarID {
			name = c.Name
		}
	}
	token, err := a.db.SaveDraft(ctx, l.ID, in)
	if err != nil {
		return unavailable
	}
	return w.sendPreview(ctx, m, token, preview(in, l, name), "✅ Создать", true)
}
func (w *Worker) sendPreview(ctx context.Context, m *Message, token, body, button string, allowEditor bool) string {
	buttons := [][]map[string]any{
		{{"text": button, "callback_data": "note:save:" + token}, {"text": "Отмена", "callback_data": "note:cancel:" + token}},
		{{"text": "Передиктовать", "callback_data": "note:edit:" + token}},
	}
	var handle string
	if u, err := url.Parse(strings.TrimSpace(w.publicURL)); allowEditor && err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && w.botID > 0 && w.assistant != nil {
		var random [16]byte
		if _, err = rand.Read(random[:]); err != nil {
			return unavailable
		}
		handle = hex.EncodeToString(random[:])
		link := u.ResolveReference(&url.URL{Path: "/miniapp/editor/", RawQuery: "draft=" + handle})
		buttons[1] = append([]map[string]any{{"text": "✏️ Редактировать", "web_app": map[string]string{"url": link.String()}}}, buttons[1]...)
	}
	var sent Message
	err := w.client.call(ctx, "sendMessage", map[string]any{"chat_id": m.Chat.ID, "text": body, "disable_web_page_preview": true, "reply_markup": map[string]any{"inline_keyboard": buttons}}, &sent)
	if err != nil {
		return unavailable
	}
	if handle != "" && (sent.ID <= 0 || w.assistant.db.BindEditor(ctx, token, handle, w.botID, sent.ID) != nil) {
		w.log.Warn("Could not bind Telegram editor")
		return "Редактор временно недоступен. Подтвердите или отмените черновик в чате."
	}
	return ""
}

func preview(in calendar.EntryInput, l store.DictationLink, name string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "📅 %s", in.Title)
	if in.Notes != "" {
		fmt.Fprintf(&b, "\n📝 Заметки: %s", in.Notes)
	}
	fmt.Fprintf(&b, "\n\nСемья: %s\nКалендарь: %s\n%s", l.Family, name, in.EntryDate)
	if in.EndDate != in.EntryDate {
		fmt.Fprintf(&b, " — %s", in.EndDate)
	}
	if in.StartTime != "" {
		fmt.Fprintf(&b, "\n🕒 Время: %s", in.StartTime)
	} else {
		b.WriteString(" · весь день")
	}
	fmt.Fprintf(&b, " (%s)", l.Zone)
	if in.Repeat != "" && in.Repeat != "none" {
		b.WriteString("\nПовтор: " + map[string]string{"daily": "ежедневно", "weekly": "еженедельно", "weekdays": "по будням", "monthly": "ежемесячно", "yearly": "ежегодно"}[in.Repeat])
		for _, d := range in.Weekdays {
			b.WriteString(" " + []string{"", "пн", "вт", "ср", "чт", "пт", "сб", "вс"}[d])
		}
		if in.Until != "" {
			b.WriteString(" до " + in.Until)
		}
	}
	if in.RemindMinutes == nil {
		b.WriteString("\nБез напоминания")
	} else {
		if *in.RemindMinutes == 0 {
			b.WriteString("\nНапомнить в момент события")
		} else {
			fmt.Fprintf(&b, "\nНапомнить за %d мин.", *in.RemindMinutes)
		}
		if in.StartTime == "" {
			b.WriteString(" (от 09:00)")
		}
		if loc, err := time.LoadLocation(l.Zone); err == nil {
			event := calendar.Entry{EntryDate: in.EntryDate, StartTime: in.StartTime, Schedule: in.Schedule}
			if _, due, err := reminderTime(event, loc); err == nil {
				fmt.Fprintf(&b, "\n🔔 %s", due.Format("02.01.2006 в 15:04"))
			}
		}
		b.WriteString("\nДоставка зависит от настроек семейного чата.")
	}
	b.WriteString("\n\nСоздать заметку? Подтвердите в течение 15 минут.")
	return b.String()
}

func (w *Worker) finishNote(ctx context.Context, cb *Callback) {
	result := "Черновик недоступен или устарел."
	defer func() {
		_ = w.client.call(ctx, "answerCallbackQuery", map[string]any{"callback_query_id": cb.ID, "text": result}, nil)
	}()
	if cb.Message == nil || cb.Message.Chat.Type != "private" || cb.From.IsBot || cb.From.ID <= 0 || cb.From.ID != cb.Message.Chat.ID {
		return
	}
	_, data, _ := strings.Cut(cb.Data, ":")
	op, token, _ := strings.Cut(data, ":")
	if len(token) != 32 || (op != "save" && op != "cancel" && op != "edit") {
		return
	}
	entry, err := w.assistant.db.FinishDraft(ctx, cb.From.ID, token, op == "save")
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			result = "Дом или категория больше недоступны. Повторите команду."
		} else if errors.Is(err, calendar.ErrConflict) {
			result = "Запись уже изменилась. Отправьте команду заново."
		} else if errors.Is(err, calendar.ErrNotFound) {
			result = "Запись или календарь недоступны."
		} else if !errors.Is(err, sql.ErrNoRows) {
			result = unavailable
		}
		return
	}
	result = "Черновик отменён"
	if op == "edit" {
		result = "Пришлите новую команду целиком голосом или текстом."
	}
	if op == "save" {
		result = "✅ Заметка создана"
		if entry.Changed {
			result = "✅ Заметка изменена"
		}
	}
	if entry.Shopping != nil {
		result = "✅ Покупки добавлены"
	}
	msg := result
	if entry.Shopping != nil {
		msg += " · " + entry.Shopping.HomeName
	} else if op == "save" {
		msg += "\n" + entry.Title + " · " + entry.EntryDate + " " + entry.StartTime
	}
	if err := w.client.call(ctx, "editMessageText", map[string]any{"chat_id": cb.From.ID, "message_id": cb.Message.ID, "text": msg}, nil); err != nil {
		_, _ = w.client.SendMessage(ctx, cb.From.ID, msg)
	}
}

func (w *Worker) aiStatus(ctx context.Context, m *Message) string {
	dir := os.Getenv("SCHEDULER_MONITOR_DIR")
	s := privateCommand(m, "/service", dir, w.now())
	if s == "" || w.assistant == nil {
		return s
	}
	count, voice, total, err := w.assistant.db.AIStats(ctx)
	if err != nil {
		return s + "\nИИ: статистика недоступна"
	}
	state := "ключ не установлен"
	if w.assistant.ai.Ready() {
		state = "ключ установлен"
	}
	return s + fmt.Sprintf("\n\nДиктовка: %s\nЗа месяц: %d запросов, голосовых %d\nОценка с резервом: %.2f / %d ₽", state, count, voice, float64(total)/1e6, store.MonthBudget/1e6)
}

func (w *Worker) maintainAI(ctx context.Context) {
	if err := w.assistant.db.CleanDictation(ctx); err != nil {
		w.log.Warn("draft cleanup failed")
	}
	dir := os.Getenv("SCHEDULER_MONITOR_DIR")
	if dir == "" {
		return
	}
	_, _, cost, err := w.assistant.db.AIStats(ctx)
	if err != nil || cost < store.MonthBudget*8/10 {
		return
	}
	zone, err := time.LoadLocation("Europe/Moscow")
	if err != nil {
		return
	}
	now := w.now().In(zone)
	month := int64(now.Year()*100 + int(now.Month()))
	const key = "ai_budget_notice"
	if prev, err := w.store.WorkerState(ctx, key); err != nil || prev == month {
		return
	}
	raw, err := os.ReadFile(filepath.Join(dir, "owner"))
	if err != nil {
		return
	}
	owner, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil || owner <= 0 {
		return
	}
	if _, err = w.client.SendMessage(ctx, owner, "Диктовка: израсходовано 80% месячного лимита или больше с учётом резерва. Подробнее /service"); err == nil {
		_ = w.store.SetWorkerState(ctx, key, month)
	}
}
