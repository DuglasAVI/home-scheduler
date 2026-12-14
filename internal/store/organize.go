package store

import (
	"context"
	"database/sql"
	"errors"
	"github.com/DuglasAVI/home-scheduler/internal/calendar"
	"strings"
)

// An exception and its standalone copy must be committed together.
func detachOccurrence(ctx context.Context, tx *sql.Tx, series calendar.Entry, day string, userID int64) (calendar.Entry, error) {
	if !series.Repeats() {
		return calendar.Entry{}, calendar.ErrValidation
	}
	for _, e := range series.Occurrences(day, day) {
		if e.EntryDate != day {
			continue
		}
		_, err := tx.ExecContext(ctx, "UPDATE entries SET excluded=array_append(excluded,$2),version=version+1,updated_by=$3,updated_at=now() WHERE id=$1", series.ID, day, userID)
		if err != nil {
			return calendar.Entry{}, err
		}
		var id int64
		err = tx.QueryRowContext(ctx, `INSERT INTO entries(family_id,title,notes,entry_date,end_date,start_time,kind,calendar_id,created_by,updated_by,schedule)
 SELECT family_id,title,notes,$2,$3,start_time,kind,calendar_id,created_by,$4,$5 FROM entries WHERE id=$1 RETURNING id`,
			series.ID, day, e.EndDate, userID, calendar.Schedule{RemindMinutes: e.RemindMinutes}.JSON()).Scan(&id)
		if err != nil {
			return calendar.Entry{}, err
		}
		copy, err := getEntry(ctx, tx, id, false)
		if err != nil {
			return copy, err
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO entry_revisions(entry_id,family_id,actor_id,action,old_data,new_data)
 VALUES($1,$2,$3,'update',$4,$5)`, series.ID, series.FamilyID, userID, entryJSON(e), entryJSON(copy))
		return copy, err
	}
	return calendar.Entry{}, calendar.ErrNotFound
}

func (p *Postgres) FindEntries(ctx context.Context, familyID int64, trash bool, query string) ([]calendar.Entry, error) {
	rows, err := p.db.QueryContext(ctx, entrySelect+` WHERE e.family_id=$1 AND (e.deleted_at IS NOT NULL)=$2
 AND COALESCE(mc.state,'active')='active' ORDER BY e.updated_at DESC`, familyID, trash)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []calendar.Entry{}
	query = strings.ToLower(strings.TrimSpace(query))
	for rows.Next() {
		e, err := scanEntry(rows)
		if err != nil {
			return nil, err
		}
		if strings.Contains(strings.ToLower(e.Title+" "+e.Notes+" "+e.CreatedBy), query) {
			list = append(list, e)
		}
	}
	return list, rows.Err()
}

func (p *Postgres) RestoreEntry(ctx context.Context, family, id, user int64) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var restored int64
	err = tx.QueryRowContext(ctx, `UPDATE entries SET deleted_at=NULL,updated_at=now(),updated_by=$3,version=version+1 WHERE id=$1 AND family_id=$2 AND deleted_at IS NOT NULL RETURNING id`, id, family, user).Scan(&restored)
	if errors.Is(err, sql.ErrNoRows) {
		return calendar.ErrNotFound
	}
	if err != nil {
		return err
	}
	e, err := getEntry(ctx, tx, id, false)
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `INSERT INTO entry_revisions(entry_id,family_id,actor_id,action,new_data) VALUES($1,$2,$3,'restore',$4)`, id, family, user, entryJSON(e)); err != nil {
		return err
	}
	return tx.Commit()
}

func (p *Postgres) Members(ctx context.Context, familyID int64) ([]calendar.Member, error) {
	rows, err := p.db.QueryContext(ctx, `SELECT m.user_id,u.username,m.role FROM family_members m JOIN users u ON u.id=m.user_id WHERE m.family_id=$1 AND NOT m.removed ORDER BY u.username`, familyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []calendar.Member{}
	for rows.Next() {
		var m calendar.Member
		if err := rows.Scan(&m.UserID, &m.Username, &m.Role); err != nil {
			return nil, err
		}
		list = append(list, m)
	}
	return list, rows.Err()
}

func (p *Postgres) ChangeMember(ctx context.Context, family, actor, target int64, role string) error {
	if target == actor || role != "owner" && role != "member" && role != "remove" {
		return calendar.ErrValidation
	}
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Serialize changes to prevent simultaneous demotions from removing every owner.
	if _, err = tx.ExecContext(ctx, "SELECT id FROM families WHERE id=$1 FOR UPDATE", family); err != nil {
		return err
	}
	var id int64
	removing := role == "remove"
	if removing {
		role = "member"
	}
	err = tx.QueryRowContext(ctx, `UPDATE family_members SET role=$4,removed=$5 WHERE family_id=$1 AND user_id=$3 AND NOT removed
 AND EXISTS(SELECT 1 FROM family_members WHERE family_id=$1 AND user_id=$2 AND role='owner' AND NOT removed) RETURNING user_id`, family, actor, target, role, removing).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return calendar.ErrNotFound
	}
	if err != nil {
		return err
	}
	if removing {
		if _, err := tx.ExecContext(ctx, `WITH canceled AS (DELETE FROM dictation_codes WHERE family_id=$1 AND user_id=$2)
  DELETE FROM dictation_links WHERE family_id=$1 AND user_id=$2`, family, target); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "UPDATE member_calendars SET state='archived' WHERE family_id=$1 AND owner_id=$2 AND state='active'", family, target); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM family_invites WHERE family_id=$1 AND used_at IS NULL", family); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM telegram_connect_codes WHERE family_id=$1 AND created_by=$2 AND used_at IS NULL", family, target); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// Family owners may manage names and state. Only the calendar creator may change its color.
func (p *Postgres) UpdateMemberCalendar(ctx context.Context, family, user, id int64, patch calendar.CalendarPatch) error {
	var found int64
	err := p.db.QueryRowContext(ctx, `UPDATE member_calendars c
 SET name=COALESCE($4,c.name), state=COALESCE($5,c.state), color=COALESCE($6,c.color)
 FROM family_members m
 WHERE c.family_id=$1 AND c.id=$2 AND m.family_id=c.family_id AND m.user_id=$3 AND NOT m.removed
 AND (c.owner_id=m.user_id OR (m.role='owner' AND $6::text IS NULL))
 RETURNING c.id`, family, id, user, patch.Name, patch.State, patch.Color).Scan(&found)
	if errors.Is(err, sql.ErrNoRows) {
		return calendar.ErrNotFound
	}
	if isUniqueViolation(err) {
		return calendar.ErrValidation
	}
	return err
}
