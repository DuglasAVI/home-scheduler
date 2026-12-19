package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/calendar"
)

type Publication struct {
	ID              int64
	ChatRowID       int64
	FamilyID        int64
	ChatID          int64
	Kind            string
	LocalDate       string
	Timezone        string
	IncludePersonal bool
	SkipEmpty       bool
	Attempts        int
	Payload         string
	SentParts       int
}

func (p *Postgres) TelegramSettings(ctx context.Context, familyID int64) ([]calendar.TelegramSettings, error) {
	rows, err := p.db.QueryContext(ctx,
		`SELECT id, chat_id, title, daily_enabled, daily_time, weekly_enabled, weekly_time, timezone, skip_empty, include_personal
		 FROM telegram_chats WHERE family_id=$1 ORDER BY id`, familyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	settings := []calendar.TelegramSettings{}
	for rows.Next() {
		var s calendar.TelegramSettings
		if err := rows.Scan(&s.ID, &s.ChatID, &s.Title, &s.DailyEnabled, &s.DailyTime,
			&s.WeeklyEnabled, &s.WeeklyTime, &s.Timezone, &s.SkipEmpty, &s.IncludePersonal); err != nil {
			return nil, err
		}
		settings = append(settings, s)
	}
	return settings, rows.Err()
}

func (p *Postgres) UpdateTelegramSettings(ctx context.Context, familyID int64, in calendar.TelegramSettings) error {
	result, err := p.db.ExecContext(ctx,
		`UPDATE telegram_chats SET daily_enabled=$3, daily_time=$4, weekly_enabled=$5, weekly_time=$6,
		 timezone=$7, skip_empty=$8, include_personal=$9, updated_at=now() WHERE id=$1 AND family_id=$2`,
		in.ID, familyID, in.DailyEnabled, in.DailyTime, in.WeeklyEnabled, in.WeeklyTime, in.Timezone, in.SkipEmpty, in.IncludePersonal)
	if err != nil {
		return err
	}
	count, _ := result.RowsAffected()
	if count == 0 {
		return calendar.ErrNotFound
	}
	return nil
}

func (p *Postgres) CreateTelegramConnectCode(ctx context.Context, familyID, userID int64) (string, error) {
	code, err := randomCode()
	if err != nil {
		return "", err
	}
	_, err = p.db.ExecContext(ctx,
		`INSERT INTO telegram_connect_codes (family_id, code_hash, created_by, expires_at)
		 VALUES ($1,$2,$3,now()+interval '15 minutes')`, familyID, codeHash(code), userID)
	return code, err
}

func (p *Postgres) ConnectTelegramChat(ctx context.Context, code string, chatID int64, title string) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var familyID int64
	err = tx.QueryRowContext(ctx,
		`SELECT family_id FROM telegram_connect_codes WHERE code_hash=$1 AND used_at IS NULL AND expires_at>now()
		 FOR UPDATE`, codeHash(code)).Scan(&familyID)
	if errors.Is(err, sql.ErrNoRows) {
		return calendar.ErrNotFound
	}
	if err != nil {
		return err
	}
	// Never transfer a chat or its queued publications to another family.
	result, err := tx.ExecContext(ctx,
		`INSERT INTO telegram_chats (family_id, chat_id, title, timezone)
   SELECT id, $2, $3, timezone FROM families WHERE id=$1
   ON CONFLICT (chat_id) DO UPDATE SET title=EXCLUDED.title, updated_at=now()
   WHERE telegram_chats.family_id=EXCLUDED.family_id`, familyID, chatID, title)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return calendar.ErrConflict
	}
	if _, err = tx.ExecContext(ctx,
		`UPDATE telegram_connect_codes SET used_at=now() WHERE code_hash=$1`, codeHash(code)); err != nil {
		return err
	}
	return tx.Commit()
}

func (p *Postgres) EnabledTelegramChats(ctx context.Context) ([]calendar.TelegramSettings, error) {
	rows, err := p.db.QueryContext(ctx,
		`SELECT id, chat_id, title, daily_enabled, daily_time, weekly_enabled, weekly_time, timezone, skip_empty, include_personal
		 FROM telegram_chats WHERE daily_enabled OR weekly_enabled`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var settings []calendar.TelegramSettings
	for rows.Next() {
		var s calendar.TelegramSettings
		if err := rows.Scan(&s.ID, &s.ChatID, &s.Title, &s.DailyEnabled, &s.DailyTime,
			&s.WeeklyEnabled, &s.WeeklyTime, &s.Timezone, &s.SkipEmpty, &s.IncludePersonal); err != nil {
			return nil, err
		}
		settings = append(settings, s)
	}
	return settings, rows.Err()
}

func (p *Postgres) CreatePublication(ctx context.Context, chatRowID int64, kind, localDate string) (bool, error) {
	result, err := p.db.ExecContext(ctx,
		`INSERT INTO publications (telegram_chat_id, kind, local_date) VALUES ($1,$2,$3)
		 ON CONFLICT (telegram_chat_id, kind, local_date) DO NOTHING`, chatRowID, kind, localDate)
	if err != nil {
		return false, err
	}
	count, _ := result.RowsAffected()
	return count == 1, nil
}

func (p *Postgres) ResetStaleSending(ctx context.Context) error {
	_, err := p.db.ExecContext(ctx,
		`UPDATE publications SET status=CASE WHEN attempts>=5 THEN 'failed' ELSE 'pending' END,
		 next_attempt_at=now(), updated_at=now()
		 WHERE status='sending' AND updated_at < now()-interval '2 minutes'`)
	return err
}

func (p *Postgres) DuePublications(ctx context.Context, now time.Time) ([]Publication, error) {
	rows, err := p.db.QueryContext(ctx,
		`SELECT p.id, p.telegram_chat_id, c.family_id, c.chat_id, p.kind, p.local_date, c.timezone, c.skip_empty, c.include_personal, p.attempts,
		 p.payload, jsonb_array_length(p.message_ids)
		 FROM publications p JOIN telegram_chats c ON c.id=p.telegram_chat_id
		 WHERE ((p.kind='daily' AND c.daily_enabled) OR (p.kind='weekly' AND c.weekly_enabled))
		 AND p.status='pending' AND p.next_attempt_at<=$1 AND p.attempts<5 ORDER BY p.id LIMIT 20`, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var jobs []Publication
	for rows.Next() {
		var job Publication
		var date time.Time
		if err := rows.Scan(&job.ID, &job.ChatRowID, &job.FamilyID, &job.ChatID, &job.Kind, &date,
			&job.Timezone, &job.SkipEmpty, &job.IncludePersonal, &job.Attempts, &job.Payload, &job.SentParts); err != nil {
			return nil, err
		}
		job.LocalDate = date.Format("2006-01-02")
		jobs = append(jobs, job)
	}
	return jobs, rows.Err()
}

func (p *Postgres) ClaimPublication(ctx context.Context, job Publication) (bool, error) {
	// Another chat may have taken a while to send. Leave this job pending if
	// the settings used to build its schedule changed since DuePublications.
	result, err := p.db.ExecContext(ctx,
		`UPDATE publications p SET status='sending', attempts=attempts+1, updated_at=now()
		 FROM telegram_chats c WHERE p.id=$1 AND status='pending' AND attempts=$2 AND attempts<5 AND next_attempt_at<=now()
		 AND c.id=p.telegram_chat_id AND c.include_personal=$3 AND c.skip_empty=$4
		 AND ((p.kind='daily' AND c.daily_enabled) OR (p.kind='weekly' AND c.weekly_enabled))`,
		job.ID, job.Attempts, job.IncludePersonal, job.SkipEmpty)
	if err != nil {
		return false, err
	}
	count, err := result.RowsAffected()
	return count == 1, err
}

// Record each confirmed part before sending the next one. Finishing the last
// part and switching to sent must be a single write, including after a retry.
func (p *Postgres) RecordPublicationPart(ctx context.Context, job Publication, payload string, messageID int64, last bool) error {
	return p.db.QueryRowContext(ctx,
		`UPDATE publications SET payload=$2, message_ids=message_ids || jsonb_build_array($3::bigint),
		 status=CASE WHEN $4 THEN 'sent' ELSE 'sending' END,
		 sent_at=CASE WHEN $4 THEN now() END, last_error='', updated_at=now()
		 WHERE id=$1 AND status='sending' AND attempts=$5 AND jsonb_array_length(message_ids)=$6 RETURNING id`,
		job.ID, payload, messageID, last, job.Attempts+1, job.SentParts).Scan(&job.ID)
}

func (p *Postgres) MarkPublicationSkipped(ctx context.Context, job Publication, payload string) error {
	return p.db.QueryRowContext(ctx,
		`UPDATE publications SET status='skipped', payload=$2, updated_at=now()
		 WHERE id=$1 AND status='sending' AND attempts=$3 RETURNING id`, job.ID, payload, job.Attempts+1).Scan(&job.ID)
}

func (p *Postgres) MarkPublicationFailed(ctx context.Context, job Publication, message string, retryAfter time.Duration, final bool) error {
	status := "pending"
	if final {
		status = "failed"
	}
	return p.db.QueryRowContext(ctx,
		`UPDATE publications SET status=$2, last_error=$3,
		 next_attempt_at=now()+make_interval(secs => $4), updated_at=now()
		 WHERE id=$1 AND status='sending' AND attempts=$5 RETURNING id`,
		job.ID, status, message, retryAfter.Seconds(), job.Attempts+1).Scan(&job.ID)
}

func (p *Postgres) WorkerState(ctx context.Context, key string) (int64, error) {
	var value string
	err := p.db.QueryRowContext(ctx, `SELECT value FROM worker_state WHERE key=$1`, key).Scan(&value)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(value, 10, 64)
}

func (p *Postgres) SetWorkerState(ctx context.Context, key string, value int64) error {
	_, err := p.db.ExecContext(ctx,
		`INSERT INTO worker_state (key,value,updated_at) VALUES ($1,$2,now())
		 ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value, updated_at=now()`, key, strconv.FormatInt(value, 10))
	return err
}

type TelegramBinding struct {
	calendar.TelegramSettings
	FamilyID   int64
	FamilyName string
}

func (p *Postgres) TelegramBinding(ctx context.Context, chatID int64) (TelegramBinding, error) {
	var b TelegramBinding
	err := p.db.QueryRowContext(ctx, `SELECT c.id,c.chat_id,c.family_id,f.name,c.daily_enabled,c.daily_time,
 c.weekly_enabled,c.weekly_time,c.timezone,c.skip_empty,c.include_personal
 FROM telegram_chats c JOIN families f ON f.id=c.family_id WHERE c.chat_id=$1`, chatID).
		Scan(&b.ID, &b.ChatID, &b.FamilyID, &b.FamilyName, &b.DailyEnabled, &b.DailyTime, &b.WeeklyEnabled, &b.WeeklyTime, &b.Timezone, &b.SkipEmpty, &b.IncludePersonal)
	if errors.Is(err, sql.ErrNoRows) {
		return b, calendar.ErrNotFound
	}
	return b, err
}

func (p *Postgres) DisconnectTelegramChat(ctx context.Context, chatID, bindingID int64) error {
	var id int64
	err := p.db.QueryRowContext(ctx, "DELETE FROM telegram_chats WHERE chat_id=$1 AND id=$2 RETURNING id", chatID, bindingID).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return calendar.ErrNotFound
	}
	return err
}
