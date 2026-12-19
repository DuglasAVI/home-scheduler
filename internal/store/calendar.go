package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base32"
	"encoding/json"
	"errors"
	"github.com/lib/pq"
	"sort"
	"strings"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/calendar"
)

func (p *Postgres) FamiliesByUser(ctx context.Context, userID int64) ([]calendar.Family, error) {
	rows, err := p.db.QueryContext(ctx,
		`SELECT f.id, f.name, f.timezone, f.background, f.calendar_color, m.role FROM families f
		 JOIN family_members m ON m.family_id = f.id AND NOT m.removed WHERE m.user_id = $1 ORDER BY f.id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	families := []calendar.Family{}
	for rows.Next() {
		var f calendar.Family
		if err := rows.Scan(&f.ID, &f.Name, &f.Timezone, &f.Background, &f.Color, &f.Role); err != nil {
			return nil, err
		}
		families = append(families, f)
	}
	return families, rows.Err()
}

func (p *Postgres) FamilyForUser(ctx context.Context, familyID, userID int64) (calendar.Family, error) {
	var f calendar.Family
	err := p.db.QueryRowContext(ctx,
		`SELECT f.id, f.name, f.timezone, f.background, f.calendar_color, m.role FROM families f
		 JOIN family_members m ON m.family_id = f.id AND NOT m.removed WHERE f.id = $1 AND m.user_id = $2`, familyID, userID).
		Scan(&f.ID, &f.Name, &f.Timezone, &f.Background, &f.Color, &f.Role)
	if errors.Is(err, sql.ErrNoRows) {
		return calendar.Family{}, calendar.ErrNotFound
	}
	return f, err
}

func (p *Postgres) CreateFamily(ctx context.Context, userID int64, name, timezone string) (calendar.Family, error) {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return calendar.Family{}, err
	}
	defer tx.Rollback()
	var f calendar.Family
	err = tx.QueryRowContext(ctx,
		`INSERT INTO families (name, timezone, created_by) VALUES ($1, $2, $3)
		 RETURNING id, name, timezone, background, calendar_color`, name, timezone, userID).
		Scan(&f.ID, &f.Name, &f.Timezone, &f.Background, &f.Color)
	if err != nil {
		return calendar.Family{}, err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO homes(family_id,name,main) VALUES($1,'Дом',true)", f.ID); err != nil {
		return calendar.Family{}, err
	}
	if _, err = tx.ExecContext(ctx,
		`INSERT INTO family_members (family_id, user_id, role) VALUES ($1, $2, 'owner')`, f.ID, userID); err != nil {
		return calendar.Family{}, err
	}
	if err = tx.Commit(); err != nil {
		return calendar.Family{}, err
	}
	f.Role = "owner"
	return f, nil
}

func (p *Postgres) UpdateFamily(ctx context.Context, familyID int64, name, timezone, background, color string) (calendar.Family, error) {
	var f calendar.Family
	err := p.db.QueryRowContext(ctx,
		`UPDATE families SET name = $2, timezone = $3, background = $4,
 calendar_color = COALESCE(NULLIF($5, ''), calendar_color) WHERE id = $1
		 RETURNING id, name, timezone, background, calendar_color`, familyID, strings.TrimSpace(name), timezone, background, color).
		Scan(&f.ID, &f.Name, &f.Timezone, &f.Background, &f.Color)
	return f, err
}

func randomCode() (string, error) {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b), nil
}

func codeHash(code string) []byte {
	sum := sha256.Sum256([]byte(strings.ToUpper(strings.TrimSpace(code))))
	return sum[:]
}

func (p *Postgres) CreateInvite(ctx context.Context, familyID, userID int64) (string, error) {
	code, err := randomCode()
	if err != nil {
		return "", err
	}
	_, err = p.db.ExecContext(ctx,
		`INSERT INTO family_invites (family_id, code_hash, created_by, expires_at)
		 VALUES ($1, $2, $3, now() + interval '7 days')`, familyID, codeHash(code), userID)
	return code, err
}

func (p *Postgres) JoinFamily(ctx context.Context, userID int64, code string) (calendar.Family, error) {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return calendar.Family{}, err
	}
	defer tx.Rollback()
	var familyID int64
	err = tx.QueryRowContext(ctx,
		`SELECT family_id FROM family_invites WHERE code_hash = $1 AND used_at IS NULL AND expires_at > now()
		 FOR UPDATE`, codeHash(code)).Scan(&familyID)
	if errors.Is(err, sql.ErrNoRows) {
		return calendar.Family{}, calendar.ErrNotFound
	}
	if err != nil {
		return calendar.Family{}, err
	}
	if _, err = tx.ExecContext(ctx,
		`INSERT INTO family_members (family_id, user_id) VALUES ($1, $2) ON CONFLICT (family_id,user_id) DO UPDATE SET removed=false, role='member' WHERE family_members.removed`, familyID, userID); err != nil {
		return calendar.Family{}, err
	}
	if _, err = tx.ExecContext(ctx,
		`UPDATE family_invites SET used_at = now() WHERE code_hash = $1 AND used_at IS NULL`, codeHash(code)); err != nil {
		return calendar.Family{}, err
	}
	var f calendar.Family
	err = tx.QueryRowContext(ctx,
		`SELECT id, name, timezone, background, calendar_color FROM families WHERE id = $1`, familyID).
		Scan(&f.ID, &f.Name, &f.Timezone, &f.Background, &f.Color)
	if err != nil {
		return calendar.Family{}, err
	}
	if err = tx.Commit(); err != nil {
		return calendar.Family{}, err
	}
	f.Role = "member"
	return f, nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanEntry(row scanner) (calendar.Entry, error) {
	var e calendar.Entry
	var date, end time.Time
	var start sql.NullTime
	var schedule []byte
	var updated time.Time
	err := row.Scan(&e.ID, &e.FamilyID, &e.Title, &e.Notes, &date, &start, &e.Kind, &schedule, pq.Array(&e.Excluded),
		&e.Color, &e.Version, &e.CreatedBy, &e.UpdatedBy, &updated, &end, &e.CalendarID)
	if err != nil {
		return e, err
	}
	if err := json.Unmarshal(schedule, &e.Schedule); err != nil {
		return e, err
	}
	e.EndDate = end.Format("2006-01-02")
	e.EntryDate = date.Format("2006-01-02")
	if start.Valid {
		e.StartTime = start.Time.Format("15:04")
	}
	e.UpdatedAt = updated.Format(time.RFC3339)
	return e, nil
}

const entrySelect = `SELECT e.id, e.family_id, e.title, e.notes, e.entry_date, e.start_time,
 e.kind, e.schedule,e.excluded, COALESCE(mc.color, f.calendar_color), e.version, creator.username, updater.username, e.updated_at, e.end_date, COALESCE(e.calendar_id,0)
 FROM entries e JOIN families f ON f.id = e.family_id
 LEFT JOIN member_calendars mc ON mc.id = e.calendar_id AND mc.family_id = e.family_id
 JOIN users creator ON creator.id = e.created_by JOIN users updater ON updater.id = e.updated_by`

func (p *Postgres) ListEntries(ctx context.Context, familyID int64, from, to string) ([]calendar.Entry, error) {
	rows, err := p.db.QueryContext(ctx, entrySelect+
		` WHERE e.family_id = $1 AND e.deleted_at IS NULL AND (e.end_date >= $2 OR COALESCE(e.schedule->>'repeat','') NOT IN ('','none')) AND e.entry_date <= $3 AND COALESCE(mc.state,'active')='active'
		 ORDER BY e.entry_date, e.start_time NULLS FIRST, e.id`, familyID, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	entries := []calendar.Entry{}
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		entries = append(entries, e.Occurrences(from, to)...)
	}
	sort.SliceStable(entries, func(i, j int) bool {
		a, b := entries[i], entries[j]
		if a.EntryDate != b.EntryDate {
			return a.EntryDate < b.EntryDate
		}
		return a.StartTime < b.StartTime
	})
	return entries, rows.Err()
}

func getEntry(ctx context.Context, tx *sql.Tx, id int64, forUpdate bool) (calendar.Entry, error) {
	query := entrySelect + ` WHERE e.id = $1 AND e.deleted_at IS NULL AND COALESCE(mc.state,'active')='active'`
	if forUpdate {
		query += ` FOR UPDATE OF e`
	}
	e, err := scanEntry(tx.QueryRowContext(ctx, query, id))
	if errors.Is(err, sql.ErrNoRows) {
		return e, calendar.ErrNotFound
	}
	return e, err
}

func entryJSON(e calendar.Entry) json.RawMessage {
	data, _ := json.Marshal(e)
	return data
}

func (p *Postgres) CreateEntry(ctx context.Context, familyID, userID int64, in calendar.EntryInput) (calendar.Entry, error) {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return calendar.Entry{}, err
	}
	defer tx.Rollback()
	if err := claimOperation(ctx, tx, userID); err != nil {
		return calendar.Entry{}, err
	}
	e, err := insertEntry(ctx, tx, familyID, userID, in)
	if err != nil {
		return calendar.Entry{}, err
	}
	return e, tx.Commit()
}

func insertEntry(ctx context.Context, tx *sql.Tx, familyID, userID int64, in calendar.EntryInput) (calendar.Entry, error) {
	// Bound the number of splits (including trash and history) in a single request.
	if len(in.DeletedOccurrences) > 64 || len(in.DeletedOccurrences) > 0 && in.Occurrence != "" {
		return calendar.Entry{}, calendar.ErrValidation
	}
	var err error
	if err = checkCalendar(ctx, tx, familyID, in.CalendarID); err != nil {
		return calendar.Entry{}, err
	}
	var id int64
	err = tx.QueryRowContext(ctx,
		`INSERT INTO entries (family_id, title, notes, entry_date, start_time, kind, schedule, created_by, updated_by, end_date, calendar_id)
		 VALUES ($1,$2,$3,$4,NULLIF($5,'')::time,$6,$7,$8,$8,$9,NULLIF($10::bigint,0)) RETURNING id`,
		familyID, in.Title, in.Notes, in.EntryDate, in.StartTime, in.Kind, in.Schedule.JSON(), userID, in.EndDate, in.CalendarID).Scan(&id)
	if err != nil {
		return calendar.Entry{}, err
	}
	e, err := getEntry(ctx, tx, id, false)
	if err != nil {
		return calendar.Entry{}, err
	}
	if _, err = tx.ExecContext(ctx,
		`INSERT INTO entry_revisions (entry_id, family_id, actor_id, action, new_data)
		 VALUES ($1,$2,$3,'create',$4)`, id, familyID, userID, entryJSON(e)); err != nil {
		return calendar.Entry{}, err
	}
	// Create and remove offline occurrences atomically, just like individual
	// deletions. A retry of the original POST cannot create duplicate trash.
	for _, day := range in.DeletedOccurrences {
		if day == "" {
			return calendar.Entry{}, calendar.ErrValidation
		}
		if err := trashEntry(ctx, tx, e, userID, day); err != nil {
			return calendar.Entry{}, err
		}
		e, err = getEntry(ctx, tx, id, false)
		if err != nil {
			return calendar.Entry{}, err
		}
	}
	return e, nil
}

func (p *Postgres) UpdateEntry(ctx context.Context, familyID, entryID, userID int64, in calendar.EntryInput) (calendar.Entry, error) {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return calendar.Entry{}, err
	}
	defer tx.Rollback()
	if err := claimOperation(ctx, tx, userID); err != nil {
		return calendar.Entry{}, err
	}
	updated, err := updateEntry(ctx, tx, familyID, entryID, userID, in)
	if err != nil {
		return calendar.Entry{}, err
	}
	return updated, tx.Commit()
}

// Telegram must consume the confirmation and apply the same versioned
// calendar operation as the web client in a single transaction.
func updateEntry(ctx context.Context, tx *sql.Tx, familyID, entryID, userID int64, in calendar.EntryInput) (calendar.Entry, error) {
	if len(in.DeletedOccurrences) != 0 {
		return calendar.Entry{}, calendar.ErrValidation
	}
	old, err := getEntry(ctx, tx, entryID, true)
	if err != nil {
		return calendar.Entry{}, err
	}
	if old.FamilyID != familyID {
		return calendar.Entry{}, calendar.ErrNotFound
	}
	if err = checkCalendar(ctx, tx, familyID, in.CalendarID); err != nil {
		return calendar.Entry{}, err
	}
	if old.Version != in.Version {
		return calendar.Entry{}, calendar.ErrConflict
	}
	if in.Occurrence != "" {
		if in.Repeat != "" && in.Repeat != "none" {
			return calendar.Entry{}, calendar.ErrValidation
		}
		split, err := detachOccurrence(ctx, tx, old, in.Occurrence, userID)
		if err != nil {
			return calendar.Entry{}, err
		}
		entryID = split.ID
		old = split
	}
	_, err = tx.ExecContext(ctx,
		`UPDATE entries SET title=$2, notes=$3, entry_date=$4, start_time=NULLIF($5,'')::time, kind=$6,
		 schedule=$7, version=version+1, updated_by=$8, end_date=$9, calendar_id=NULLIF($10::bigint,0), updated_at=now() WHERE id=$1`,
		entryID, in.Title, in.Notes, in.EntryDate, in.StartTime, in.Kind, in.Schedule.JSON(), userID, in.EndDate, in.CalendarID)
	if err != nil {
		return calendar.Entry{}, err
	}
	updated, err := getEntry(ctx, tx, entryID, false)
	if err != nil {
		return calendar.Entry{}, err
	}
	if _, err = tx.ExecContext(ctx,
		`INSERT INTO entry_revisions (entry_id, family_id, actor_id, action, old_data, new_data)
		 VALUES ($1,$2,$3,'update',$4,$5)`, entryID, familyID, userID, entryJSON(old), entryJSON(updated)); err != nil {
		return calendar.Entry{}, err
	}
	return updated, nil
}

func (p *Postgres) DeleteEntry(ctx context.Context, familyID, entryID, userID int64, version int, occurrence string) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := claimOperation(ctx, tx, userID); err != nil {
		return err
	}
	old, err := getEntry(ctx, tx, entryID, true)
	if err != nil {
		return err
	}
	if old.FamilyID != familyID {
		return calendar.ErrNotFound
	}
	if old.Version != version {
		return calendar.ErrConflict
	}
	if err := trashEntry(ctx, tx, old, userID, occurrence); err != nil {
		return err
	}
	return tx.Commit()
}

func trashEntry(ctx context.Context, tx *sql.Tx, old calendar.Entry, userID int64, occurrence string) error {
	if occurrence != "" {
		var err error
		old, err = detachOccurrence(ctx, tx, old, occurrence, userID)
		if err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE entries SET deleted_at=now(), updated_at=now(), updated_by=$2, version=version+1 WHERE id=$1`, old.ID, userID); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx,
		`INSERT INTO entry_revisions (entry_id, family_id, actor_id, action, old_data)
		 VALUES ($1,$2,$3,'delete',$4)`, old.ID, old.FamilyID, userID, entryJSON(old))
	return err
}

func (p *Postgres) EntryHistory(ctx context.Context, familyID, entryID int64) ([]calendar.Revision, error) {
	rows, err := p.db.QueryContext(ctx,
		`SELECT r.id, r.action, u.username, r.created_at, r.old_data, r.new_data FROM entry_revisions r
		 JOIN users u ON u.id = r.actor_id WHERE r.family_id=$1 AND r.entry_id=$2 ORDER BY r.id DESC`, familyID, entryID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	revisions := []calendar.Revision{}
	for rows.Next() {
		var r calendar.Revision
		var created time.Time
		var oldData, newData []byte
		if err := rows.Scan(&r.ID, &r.Action, &r.Actor, &created, &oldData, &newData); err != nil {
			return nil, err
		}
		r.CreatedAt = created.Format(time.RFC3339)
		r.OldData = oldData
		r.NewData = newData
		revisions = append(revisions, r)
	}
	return revisions, rows.Err()
}

func checkCalendar(ctx context.Context, tx *sql.Tx, familyID, id int64) error {
	if id == 0 {
		return nil
	}
	var exists bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM member_calendars WHERE family_id=$1 AND id=$2 AND state='active' FOR SHARE)", familyID, id).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return calendar.ErrNotFound
	}
	return nil
}

func (p *Postgres) MemberCalendars(ctx context.Context, familyID int64) ([]calendar.MemberCalendar, error) {
	rows, err := p.db.QueryContext(ctx, `SELECT c.id, c.name, c.owner_id, u.username, c.color,c.state
 FROM member_calendars c JOIN users u ON u.id=c.owner_id
 WHERE c.family_id=$1 ORDER BY u.username, c.name, c.id`, familyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []calendar.MemberCalendar{}
	for rows.Next() {
		var c calendar.MemberCalendar
		if err := rows.Scan(&c.ID, &c.Name, &c.OwnerID, &c.Owner, &c.Color, &c.State); err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

func (p *Postgres) CreateMemberCalendar(ctx context.Context, familyID, userID int64, name, color string) (calendar.MemberCalendar, error) {
	var c calendar.MemberCalendar
	c.State = "active"
	err := p.db.QueryRowContext(ctx, `INSERT INTO member_calendars(family_id,owner_id,name,color) VALUES($1,$2,$3,$4)
 RETURNING id,name,owner_id,(SELECT username FROM users WHERE id=$2),color`, familyID, userID, name, color).Scan(&c.ID, &c.Name, &c.OwnerID, &c.Owner, &c.Color)
	if isUniqueViolation(err) {
		return c, calendar.ErrValidation
	}
	return c, err
}
