package telegram

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/calendar"
	"github.com/DuglasAVI/home-scheduler/internal/store"
)

var commands = []struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}{
	{"start", "Как подключить семейный календарь"},
	{"connect", "Подключить чат по коду с сайта"},
	{"status", "Семья и настройки публикаций"},
	{"today", "Расписание на сегодня"},
	{"tomorrow", "Расписание на завтра"},
	{"week", "Текущая неделя с понедельника по воскресенье"},
	{"disconnect", "Отвязать чат с подтверждением"},
	{"help", "Список команд"},
}

const notLinked = "Чат не подключён. Откройте настройки семьи на сайте, создайте код в разделе Telegram и отправьте /connect КОД."
const adminOnly = "Управлять привязкой может администратор группы от своего имени."
const unavailable = "Не удалось выполнить команду. Попробуйте позже."

func (w *Worker) setupCommands(ctx context.Context) error {
	var me User
	if err := w.client.call(ctx, "getMe", struct{}{}, &me); err != nil {
		return err
	}
	if me.Username == "" {
		return errors.New("missing Telegram bot username")
	}
	w.username = me.Username
	w.botID = me.ID
	if err := w.client.call(ctx, "setMyCommands", map[string]any{"commands": commands}, nil); err != nil {
		w.log.Warn("set Telegram command menu", "error", err)
	}
	return nil
}

func (w *Worker) handleUpdate(ctx context.Context, u Update) {
	if u.Callback != nil {
		if w.assistant != nil && strings.HasPrefix(u.Callback.Data, "note:") {
			w.finishNote(ctx, u.Callback)
			return
		}
		w.confirmDisconnect(ctx, u.Callback)
		return
	}
	m := u.Message
	if m == nil || m.From.IsBot {
		return
	}
	if w.personal(ctx, m) {
		return
	}
	fields := strings.Fields(m.Text)
	if len(fields) == 0 || !strings.HasPrefix(fields[0], "/") {
		return
	}
	command, target, addressed := strings.Cut(fields[0], "@")
	if addressed && (target == "" || !strings.EqualFold(target, w.username)) {
		return
	}
	text, err := w.command(ctx, m, strings.ToLower(command), fields[1:])
	if err != nil {
		w.log.Error("Telegram command failed", "error", err)
		text = unavailable
	}
	for _, part := range SplitMessage(text, 3500) {
		if part == "" {
			continue
		}
		if _, err := w.client.SendMessage(ctx, m.Chat.ID, part); err != nil {
			w.log.Error("reply to Telegram command", "error", err)
			break
		}
	}
}

func (w *Worker) command(ctx context.Context, m *Message, cmd string, args []string) (string, error) {
	switch cmd {
	case "/miniapp":
		return w.miniApp(ctx, m)
	case "/service":
		return w.aiStatus(ctx, m), nil
	case "/id":
		return privateCommand(m, cmd, os.Getenv("SCHEDULER_MONITOR_DIR"), w.now()), nil
	case "/start":
		if w.assistant != nil && privateSender(m) {
			return linkHelp + "\n/note — как создать заметку.\n/help — все команды.", nil
		}
		text := "Семейный календарь 📅\nДобавьте меня в семейную группу. На сайте откройте Настройки → Telegram → Создать код подключения. Администратор группы отправляет /connect@" + w.username + " КОД в этот чат.\n\n/status — проверить подключение\n/help — все команды"
		if w.publicURL != "" {
			text += "\n" + w.publicURL
		}
		return text, nil
	case "/help":
		var lines []string
		if w.assistant != nil && privateSender(m) {
			lines = append(lines, "/note — голосовые и текстовые заметки", "/link — подключить диктовку по коду", "/unlink — отключить диктовку")
		}
		for _, c := range commands {
			lines = append(lines, "/"+c.Command+" — "+c.Description)
		}
		return strings.Join(lines, "\n") + "\n\nВ группе можно использовать /today@" + w.username + ".", nil
	case "/connect", "/disconnect":
		if m.SenderChat != nil {
			return adminOnly, nil
		}
		ok, err := w.client.canManage(ctx, m.Chat, m.From)
		if err != nil {
			return "", err
		}
		if !ok {
			return adminOnly, nil
		}
		if cmd == "/connect" {
			if len(args) != 1 {
				return "Отправьте /connect КОД. Одноразовый код действует 15 минут.", nil
			}
			err := w.store.ConnectTelegramChat(ctx, args[0], m.Chat.ID, m.Chat.Title)
			switch {
			case errors.Is(err, calendar.ErrConflict):
				return "Чат уже связан с другой семьёй. Проверьте /status и подтвердите /disconnect перед сменой семьи.", nil
			case errors.Is(err, calendar.ErrNotFound):
				return "Код не найден, уже использован или истёк. Создайте новый код на сайте.", nil
			case err != nil:
				return "", err
			}
			delete(w.pending, m.Chat.ID)
			return "Чат подключён. Настройте публикации на сайте. /status — проверить семью, /today — дела на сегодня.", nil
		}
	case "/status", "/today", "/tomorrow", "/week":
	default:
		return "", nil
	}
	b, err := w.store.TelegramBinding(ctx, m.Chat.ID)
	if errors.Is(err, calendar.ErrNotFound) {
		return notLinked, nil
	}
	if err != nil {
		return "", err
	}
	switch cmd {
	case "/status":
		return bindingStatus(b), nil
	case "/disconnect":
		return "", w.requestDisconnect(ctx, m, b)
	}
	loc, err := time.LoadLocation(b.Timezone)
	if err != nil {
		return "", err
	}
	day := w.now().In(loc)
	kind := "daily"
	if cmd == "/tomorrow" {
		day = day.AddDate(0, 0, 1)
		kind = "tomorrow"
	}
	if cmd == "/week" {
		day = day.AddDate(0, 0, -((int(day.Weekday()) + 6) % 7))
		kind = "weekly"
	}
	from := day.Format(time.DateOnly)
	to := from
	if kind == "weekly" {
		to = day.AddDate(0, 0, 6).Format(time.DateOnly)
	}
	entries, err := w.scheduleEntries(ctx, b.FamilyID, from, to, b.IncludePersonal)
	if err != nil {
		return "", err
	}
	return FormatPublication(entries, kind, from, w.publicURL)
}

func bindingStatus(b store.TelegramBinding) string {
	setting := func(enabled bool, value string) string {
		if enabled {
			return value
		}
		return "выкл."
	}
	return fmt.Sprintf("Семья: %s\nЧасовой пояс: %s\nЕжедневно: %s\nПо понедельникам: %s\nЛичные календари: %s\nПропуск пустых сводок: %s",
		b.FamilyName, b.Timezone, setting(b.DailyEnabled, b.DailyTime), setting(b.WeeklyEnabled, b.WeeklyTime), setting(b.IncludePersonal, "вкл."), setting(b.SkipEmpty, "вкл."))
}

func (w *Worker) scheduleEntries(ctx context.Context, familyID int64, from, to string, includePersonal bool) ([]calendar.Entry, error) {
	entries, err := w.store.ListEntries(ctx, familyID, from, to)
	if err != nil || includePersonal {
		return entries, err
	}
	shared := make([]calendar.Entry, 0, len(entries))
	for _, entry := range entries {
		if entry.CalendarID == 0 {
			shared = append(shared, entry)
		}
	}
	return shared, nil
}

type disconnectRequest struct {
	bindingID, userID int64
	nonce             string
	expires           time.Time
}

func (w *Worker) requestDisconnect(ctx context.Context, m *Message, b store.TelegramBinding) error {
	now := w.now()
	for id, p := range w.pending {
		if !now.Before(p.expires) {
			delete(w.pending, id)
		}
	}
	var token [16]byte
	if _, err := rand.Read(token[:]); err != nil {
		return err
	}
	nonce := hex.EncodeToString(token[:])
	buttons := [][]map[string]string{{
		{"text": "Отвязать", "callback_data": "unlink:" + nonce},
		{"text": "Отмена", "callback_data": "cancel:" + nonce},
	}}
	err := w.client.call(ctx, "sendMessage", map[string]any{
		"chat_id":      m.Chat.ID,
		"text":         fmt.Sprintf("Отвязать семью «%s»? Настройки и очередь этого чата будут удалены. Записи в календаре сохранятся. Подтвердите в течение 2 минут.", b.FamilyName),
		"reply_markup": map[string]any{"inline_keyboard": buttons},
	}, nil)
	if err == nil {
		w.pending[m.Chat.ID] = disconnectRequest{b.ID, m.From.ID, nonce, now.Add(2 * time.Minute)}
	}
	return err
}

func (w *Worker) confirmDisconnect(ctx context.Context, cb *Callback) {
	result := "Подтверждение устарело. Отправьте /disconnect заново."
	defer func() {
		if err := w.client.call(ctx, "answerCallbackQuery", map[string]any{"callback_query_id": cb.ID, "text": result}, nil); err != nil {
			w.log.Warn("answer Telegram callback", "error", err)
		}
	}()
	if cb.Message == nil {
		return
	}
	chat := cb.Message.Chat
	p, ok := w.pending[chat.ID]
	action, nonce, _ := strings.Cut(cb.Data, ":")
	if !ok || nonce != p.nonce || !w.now().Before(p.expires) || (action != "unlink" && action != "cancel") {
		return
	}
	if p.userID != cb.From.ID {
		result = "Подтвердить может только автор команды."
		return
	}
	if action == "unlink" {
		allowed, err := w.client.canManage(ctx, chat, cb.From)
		if err != nil {
			result = unavailable
			return
		}
		if !allowed {
			result = adminOnly
			return
		}
		if err := w.store.DisconnectTelegramChat(ctx, chat.ID, p.bindingID); err != nil {
			if !errors.Is(err, calendar.ErrNotFound) {
				result = unavailable
			}
			return
		}
		result = "Чат отвязан. Для нового подключения отправьте /connect КОД."
	} else {
		result = "Отвязка отменена."
	}
	delete(w.pending, chat.ID)
	if err := w.client.call(ctx, "editMessageText", map[string]any{"chat_id": chat.ID, "message_id": cb.Message.ID, "text": result}, nil); err != nil {
		w.log.Warn("edit Telegram confirmation", "error", err)
	}
}
