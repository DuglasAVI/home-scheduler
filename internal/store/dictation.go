package store

import (
	"context"

	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/DuglasAVI/home-scheduler/internal/calendar"
)

type DictationLink struct {
	ID, UserID, FamilyID int64
	Family, Zone         string
}

func nonce() (string, error) {
	var b [16]byte
	_, err := rand.Read(b[:])
	return hex.EncodeToString(b[:]), err
}

func (p *Postgres) DictationCode(ctx context.Context, user, family int64) (string, error) {
	code, err := nonce()
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(code))
	_, err = p.db.ExecContext(ctx, `INSERT INTO dictation_codes(user_id,family_id,digest) VALUES($1,$2,$3)
 ON CONFLICT(user_id) DO UPDATE SET family_id=excluded.family_id,digest=excluded.digest,expires_at=excluded.expires_at`, user, family, sum[:])
	return code, err
}

func (p *Postgres) LinkDictation(ctx context.Context, tg int64, code string) (string, error) {
	sum := sha256.Sum256([]byte(code))
	var family string
	err := p.db.QueryRowContext(ctx, `WITH used AS (
 DELETE FROM dictation_codes WHERE digest=$1 AND expires_at>now() RETURNING family_id,user_id
 ), linked AS (
 INSERT INTO dictation_links(family_id,user_id,telegram_id)
 SELECT family_id,user_id,$2 FROM used JOIN family_members USING(family_id,user_id) WHERE NOT removed RETURNING family_id
 ) SELECT name FROM families JOIN linked ON families.id=linked.family_id`, sum[:], tg).Scan(&family)
	if isUniqueViolation(err) {
		return "", calendar.ErrConflict
	}
	return family, err
}

func (p *Postgres) UnlinkDictation(ctx context.Context, user int64) error {
	_, err := p.db.ExecContext(ctx, `WITH canceled AS (DELETE FROM dictation_codes WHERE user_id=$1)
 DELETE FROM dictation_links WHERE user_id=$1`, user)
	return err
}
func (p *Postgres) DictationUser(ctx context.Context, tg int64) (DictationLink, error) {
	var l DictationLink
	err := p.db.QueryRowContext(ctx, `SELECT l.id,l.user_id,l.family_id,f.name,f.timezone FROM dictation_links l
 JOIN family_members m USING (family_id,user_id) JOIN families f ON f.id=l.family_id
 WHERE l.telegram_id=$1 AND NOT m.removed`, tg).Scan(&l.ID, &l.UserID, &l.FamilyID, &l.Family, &l.Zone)
	return l, err
}

func (p *Postgres) SaveDraft(ctx context.Context, link int64, in calendar.EntryInput) (string, error) {
	return p.savePayload(ctx, link, in)
}
func (p *Postgres) SaveShoppingDraft(ctx context.Context, link int64, d ShoppingDraft) (string, error) {
	return p.savePayload(ctx, link, struct{ Shopping ShoppingDraft }{d})
}

type entryChange struct {
	ID    int64
	Input calendar.EntryInput
}

func (p *Postgres) SaveChangeDraft(ctx context.Context, link, entry int64, in calendar.EntryInput) (string, error) {
	return p.savePayload(ctx, link, struct{ Change entryChange }{entryChange{entry, in}})
}

func (p *Postgres) savePayload(ctx context.Context, link int64, in any) (string, error) {
	token, err := nonce()
	if err != nil {
		return "", err
	}
	b, err := json.Marshal(in)
	if err != nil {
		return "", err
	}
	_, err = p.db.ExecContext(ctx, "INSERT INTO ai_drafts(token,link_id,payload) VALUES ($1,$2,$3)", token, link, b)
	return token, err
}

type ConfirmedDraft struct {
	calendar.Entry
	Shopping *ShoppingDraft
	Changed  bool
}

// Consume and save once, atomically, even for a list of purchases.
func (p *Postgres) FinishDraft(ctx context.Context, tg int64, token string, save bool) (ConfirmedDraft, error) {
	var e ConfirmedDraft
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return e, err
	}
	defer tx.Rollback()
	var user, family int64
	var data []byte
	err = tx.QueryRowContext(ctx, `SELECT l.user_id,l.family_id,d.payload FROM ai_drafts d
 JOIN dictation_links l ON l.id=d.link_id JOIN family_members m USING(family_id,user_id)
 WHERE d.token=$1 AND l.telegram_id=$2 AND NOT m.removed AND d.expires_at>now()
 FOR UPDATE OF d FOR SHARE OF l,m`, token, tg).Scan(&user, &family, &data)
	if err != nil {
		return e, err
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM ai_drafts WHERE token=$1", token); err != nil {
		return e, err
	}
	if save {
		var payload struct {
			calendar.EntryInput
			Shopping *ShoppingDraft
			Change   *entryChange
		}
		if err = json.Unmarshal(data, &payload); err != nil {
			return e, err
		}
		if payload.Shopping != nil {
			e.Shopping = payload.Shopping
			if err = insertShopping(ctx, tx, family, user, *e.Shopping); err != nil {
				return e, err
			}
			return e, tx.Commit()
		}
		in := payload.EntryInput
		if payload.Change != nil {
			in = payload.Change.Input
		}
		if err = calendar.ValidateEntry(&in); err != nil {
			return e, err
		}
		if change := payload.Change; change != nil {
			if in.CalendarID != 0 {
				var allowed bool
				err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM member_calendars
 WHERE id=$1 AND family_id=$2 AND owner_id=$3 AND state='active' FOR SHARE)`, in.CalendarID, family, user).Scan(&allowed)
				if err != nil {
					return e, err
				}
				if !allowed {
					return e, calendar.ErrNotFound
				}
			}
			e.Entry, err = updateEntry(ctx, tx, family, change.ID, user, in)
			e.Changed = true
		} else {
			e.Entry, err = insertEntry(ctx, tx, family, user, in)
		}
		if err != nil {
			return e, err
		}
	}
	return e, tx.Commit()
}

func (p *Postgres) CleanDictation(ctx context.Context) error {
	_, err := p.db.ExecContext(ctx, `DELETE FROM telegram_inbox WHERE received_at<=now()-interval '15 minutes';
 DELETE FROM draft_receipts WHERE attempts>=6 AND next_try<now();
 DELETE FROM ai_drafts WHERE expires_at<=now();
 DELETE FROM dictation_codes WHERE expires_at<=now();
 DELETE FROM ai_usage WHERE created_at<now()-interval '62 days'`)
	return err
}

const MonthBudget int64 = 300_000_000 // micro-roubles
const monthStart = "date_trunc('month',now(),'Europe/Moscow')"

var ErrLimit = errors.New("dictation limit")
var ErrDuplicate = errors.New("already received")

// Keep one deduplication key per message, but rate-limit local commands
// independently per sender, without reserving any provider budget.
func (p *Postgres) ReserveLocalCommand(ctx context.Context, tg, msg int64) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(-$1::bigint)", tg); err != nil {
		return err
	}
	var count int
	if err = tx.QueryRowContext(ctx, `SELECT count(*) FROM ai_usage
 WHERE local_command AND telegram_id=$1 AND created_at>=now()-interval '1 minute'`, tg).Scan(&count); err != nil {
		return err
	}
	if count >= 20 {
		return ErrLimit
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO ai_usage(telegram_id,message_id,voice_seconds,cost_micro,completed,local_command)
 VALUES ($1,$2,0,0,true,true)`, tg, msg)
	if isUniqueViolation(err) {
		return ErrDuplicate
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

// Serialize reservations even when requests overlap. A failed or interrupted call
// keeps its conservative reservation because the provider may have billed it.
func (p *Postgres) ReserveAI(ctx context.Context, tg, msg int64, seconds int) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(1904106)"); err != nil {
		return err
	}
	var month, minute, day int64
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(sum(cost_micro) FILTER(WHERE created_at>=`+monthStart+`),0),
 count(*) FILTER(WHERE telegram_id=$1 AND created_at>=now()-interval '1 minute'),
 count(*) FILTER(WHERE telegram_id=$1 AND created_at>=now()-interval '24 hours')
 FROM ai_usage WHERE NOT local_command AND created_at>=LEAST(`+monthStart+`,now()-interval '24 hours')`, tg).Scan(&month, &minute, &day)
	if err != nil {
		return err
	}
	if month+1_000_000 > MonthBudget || minute >= 5 || day >= 30 {
		return ErrLimit
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO ai_usage(telegram_id,message_id,voice_seconds,cost_micro) VALUES ($1,$2,$3,1000000)", tg, msg, seconds)
	if isUniqueViolation(err) {
		return ErrDuplicate
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}
func (p *Postgres) ChargeAI(ctx context.Context, tg, msg, cost int64) error {
	_, err := p.db.ExecContext(ctx, "UPDATE ai_usage SET cost_micro=$3,completed=true WHERE telegram_id=$1 AND message_id=$2", tg, msg, cost)
	return err
}
func (p *Postgres) AIStats(ctx context.Context) (count, voice, total int64, err error) {
	err = p.db.QueryRowContext(ctx, `SELECT count(*),count(*) FILTER(WHERE voice_seconds>0),COALESCE(sum(cost_micro),0)
 FROM ai_usage WHERE NOT local_command AND created_at>=`+monthStart).Scan(&count, &voice, &total)
	return
}
