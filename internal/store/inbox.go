package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/calendar"
)

// Inbox jobs are bound to a specific personal link, never just a chat.
// Removing a link invalidates pending requests and any undelivered previews.
type InboxJob struct {
	Update, Bot, Link, Message, Sender int64
	Received                           time.Time
	AI                                 bool
	Attempts                           int
	Request, Reply                     []byte
}

// QueueMessage commits the update cursor and the input in the same transaction.
// Unlinked senders are handled synchronously by the poller.
func (p *Postgres) QueueMessage(ctx context.Context, bot, update, sender, msg int64, voice bool, request []byte) (bool, error) {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	var link int64
	err = tx.QueryRowContext(ctx, `SELECT l.id FROM dictation_links l JOIN family_members m USING (family_id,user_id)
 WHERE telegram_id=$1 AND NOT m.removed FOR SHARE OF l,m`, sender).Scan(&link)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO telegram_inbox(bot_id,update_id,link_id,message_id,use_ai,request)
 SELECT $1,$2,$3,$4,$5,$6 WHERE NOT EXISTS (SELECT FROM ai_usage WHERE telegram_id=$7 AND message_id=$4)
 ON CONFLICT DO NOTHING`, bot, update, link, msg, voice, request, sender)
	if err != nil {
		return false, err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO worker_state(key,value,updated_at) VALUES('telegram_update_offset',$1,now())
 ON CONFLICT(key) DO UPDATE SET value=excluded.value,updated_at=now()`, strconv.FormatInt(update+1, 10))
	if err != nil {
		return false, err
	}
	return true, tx.Commit()
}

// A lease exceeds the complete job timeout. A crashed worker leaves a
// reclaimable job. Attempts fence stale workers from replacing newer results.
func (p *Postgres) ClaimMessage(ctx context.Context, bot int64, paid bool) (InboxJob, error) {
	var j InboxJob
	err := p.db.QueryRowContext(ctx, `WITH next AS (
 SELECT i.update_id,l.telegram_id FROM telegram_inbox i JOIN dictation_links l ON l.id=i.link_id
 JOIN family_members m ON m.family_id=l.family_id AND m.user_id=l.user_id
 WHERE i.bot_id=$1 AND i.use_ai=$2 AND NOT m.removed AND i.available_at<=now()
 AND i.received_at>now()-interval '15 minutes' AND i.attempts<5
 ORDER BY i.available_at,i.update_id LIMIT 1 FOR UPDATE OF i SKIP LOCKED)
 UPDATE telegram_inbox i SET attempts=i.attempts+1,available_at=now()+interval '90 seconds'
 FROM next WHERE i.update_id=next.update_id
 RETURNING i.update_id,i.bot_id,i.link_id,i.message_id,next.telegram_id,i.received_at,i.use_ai,i.attempts,i.request,i.reply`, bot, paid).
		Scan(&j.Update, &j.Bot, &j.Link, &j.Message, &j.Sender, &j.Received, &j.AI, &j.Attempts, &j.Request, &j.Reply)
	return j, err
}

func (p *Postgres) RouteToAI(ctx context.Context, j InboxJob) error {
	_, err := p.db.ExecContext(ctx, "UPDATE telegram_inbox SET use_ai=true,attempts=0,available_at=now() WHERE update_id=$1 AND attempts=$2 AND NOT use_ai", j.Update, j.Attempts)
	return err
}

func (p *Postgres) FinishMessage(ctx context.Context, j InboxJob, retry time.Duration) error {
	if retry <= 0 {
		_, err := p.db.ExecContext(ctx, "DELETE FROM telegram_inbox WHERE update_id=$1 AND attempts=$2", j.Update, j.Attempts)
		return err
	}
	_, err := p.db.ExecContext(ctx, "UPDATE telegram_inbox SET available_at=now()+$3 * interval '1 second' WHERE update_id=$1 AND attempts=$2", j.Update, j.Attempts, int(retry.Seconds()))
	return err
}

// The text and the callback token survive a lost Telegram response together.
// Repeated delivery references exactly one single-use draft.
type Reply struct {
	Text, Button, Token, Handle string
	Editor                      bool
}

type Draft struct {
	Entry    calendar.EntryInput
	Shopping *ShoppingDraft
	ChangeID int64
}

func (p *Postgres) StageReply(ctx context.Context, link int64, job *InboxJob, d Draft, r Reply) (Reply, error) {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return r, err
	}
	defer tx.Rollback()
	if r.Button != "" {
		var payload any = d.Entry
		if d.Shopping != nil {
			payload = struct{ Shopping *ShoppingDraft }{d.Shopping}
		}
		if d.ChangeID != 0 {
			payload = struct{ Change entryChange }{entryChange{d.ChangeID, d.Entry}}
		}
		data, err := json.Marshal(payload)
		if err != nil {
			return r, err
		}
		r.Token, err = nonce()
		if err != nil {
			return r, err
		}
		if r.Editor {
			r.Handle, err = nonce()
			if err != nil {
				return r, err
			}
		}
		if _, err = tx.ExecContext(ctx, `INSERT INTO ai_drafts(token,link_id,payload) VALUES ($1,$2,$3)`, r.Token, link, data); err != nil {
			return r, err
		}
	}
	if job != nil {
		data, err := json.Marshal(r)
		if err != nil {
			return r, err
		}
		result, err := tx.ExecContext(ctx, `UPDATE telegram_inbox SET request=NULL,reply=$1,draft_token=NULLIF($2,'')
 WHERE link_id=$3 AND update_id=$4 AND attempts=$5 AND reply IS NULL`, data, r.Token, link, job.Update, job.Attempts)
		if err != nil {
			return r, err
		}
		if n, _ := result.RowsAffected(); n != 1 {
			return r, ErrNotFound
		}
	}
	return r, tx.Commit()
}
