package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// Reminders are independent of daily/weekly summaries.
func (p *Postgres) ReminderChats(ctx context.Context) ([]TelegramBinding, error) {
	rows, err := p.db.QueryContext(ctx, `SELECT c.id,c.chat_id,c.family_id,f.timezone,c.include_personal
 FROM telegram_chats c JOIN families f ON f.id=c.family_id
 WHERE EXISTS(SELECT 1 FROM entries e WHERE e.family_id=f.id AND e.deleted_at IS NULL
 AND e.schedule->>'remindMinutes' IS NOT NULL) ORDER BY c.family_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var chats []TelegramBinding
	for rows.Next() {
		var c TelegramBinding
		if err := rows.Scan(&c.ID, &c.ChatID, &c.FamilyID, &c.Timezone, &c.IncludePersonal); err != nil {
			return nil, err
		}
		chats = append(chats, c)
	}
	return chats, rows.Err()
}

func (p *Postgres) ClaimReminder(ctx context.Context, chat, id int64, version int, due, now time.Time) (bool, error) {
	var attempts int
	err := p.db.QueryRowContext(ctx, `INSERT INTO reminder_deliveries(chat_row_id,entry_id,due_at,retry_at)
 SELECT c.id,e.id,$3,$4::timestamptz+interval '90 seconds'
 FROM telegram_chats c JOIN entries e ON e.family_id=c.family_id
 LEFT JOIN member_calendars mc ON mc.id=e.calendar_id
 WHERE c.id=$1 AND e.id=$2 AND e.version=$5 AND e.deleted_at IS NULL
 AND (e.calendar_id IS NULL OR (c.include_personal AND mc.state='active'))
 ON CONFLICT(chat_row_id,entry_id,due_at) DO UPDATE SET attempts=reminder_deliveries.attempts+1,retry_at=excluded.retry_at
 WHERE reminder_deliveries.retry_at<=$4 AND reminder_deliveries.attempts<5 RETURNING attempts`, chat, id, due, now, version).Scan(&attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (p *Postgres) FinishReminder(ctx context.Context, chat, id int64, due time.Time, retry *time.Time) error {
	_, err := p.db.ExecContext(ctx, "UPDATE reminder_deliveries SET retry_at=$4 WHERE chat_row_id=$1 AND entry_id=$2 AND due_at=$3", chat, id, due, retry)
	return err
}
