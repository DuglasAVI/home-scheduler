package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/DuglasAVI/home-scheduler/internal/calendar"
)

// The URL contains an independent random handle, never the callback token.
func (p *Postgres) BindEditor(ctx context.Context, token, handle string, bot, message int64) error {
	_, err := p.db.ExecContext(ctx, "UPDATE ai_drafts SET editor_id=$2,bot_id=$3,preview_id=$4 WHERE token=$1 AND editor_id IS NULL", token, handle, bot, message)
	return err
}

type Editor struct {
	Handle                   string
	Owner, Bot, User, Family int64
	Issued                   time.Time
}

func (p *Postgres) Editor(ctx context.Context, owner int64, handle string) (Editor, error) {
	e := Editor{Owner: owner, Handle: handle}
	err := p.db.QueryRowContext(ctx, `SELECT d.bot_id,l.user_id,l.family_id,d.issued_at FROM ai_drafts d
 JOIN dictation_links l ON l.id=d.link_id JOIN family_members m USING(family_id,user_id)
 WHERE d.editor_id=$1 AND l.telegram_id=$2 AND NOT m.removed AND d.expires_at>now()`, handle, owner).Scan(&e.Bot, &e.User, &e.Family, &e.Issued)
	return e, err
}

type Option struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}
type Cart struct {
	HomeID     int64    `json:"homeId"`
	CategoryID int64    `json:"categoryId"`
	Planned    bool     `json:"planned"`
	Titles     []string `json:"titles"`
}
type Edit struct {
	Cart *Cart                `json:"cart,omitempty"`
	Note *calendar.EntryInput `json:"note,omitempty"`
}
type EditorView struct {
	Edit
	Homes      []Option  `json:"homes,omitempty"`
	Categories []Option  `json:"categories,omitempty"`
	Calendars  []Option  `json:"calendars,omitempty"`
	Family     string    `json:"family"`
	Zone       string    `json:"zone"`
	Expires    time.Time `json:"expires"`
}

const draftLookup = ` FROM ai_drafts d JOIN dictation_links l ON l.id=d.link_id JOIN family_members m USING(family_id,user_id) JOIN families f ON f.id=l.family_id
 WHERE d.editor_id=$1 AND l.telegram_id=$2 AND d.bot_id=$3 AND NOT m.removed AND d.expires_at>now()`

func (p *Postgres) EditorView(ctx context.Context, e Editor) (EditorView, error) {
	var view EditorView
	var raw []byte
	err := p.db.QueryRowContext(ctx, "SELECT d.payload,f.name,f.timezone,d.expires_at"+draftLookup, e.Handle, e.Owner, e.Bot).Scan(&raw, &view.Family, &view.Zone, &view.Expires)
	if err != nil {
		return view, err
	}
	var payload struct {
		calendar.EntryInput
		Shopping *ShoppingDraft
	}
	if err = json.Unmarshal(raw, &payload); err != nil {
		return view, err
	}
	if d := payload.Shopping; d != nil {
		view.Cart = &Cart{HomeID: d.HomeID, CategoryID: d.CategoryID, Planned: d.Planned, Titles: d.Titles}
		rows, err := p.db.QueryContext(ctx, "SELECT id,name FROM homes WHERE family_id=$1 AND NOT archived ORDER BY main DESC,id", e.Family)
		if err != nil {
			return view, err
		}
		defer rows.Close()
		for rows.Next() {
			var o Option
			if err = rows.Scan(&o.ID, &o.Name); err != nil {
				return view, err
			}
			view.Homes = append(view.Homes, o)
		}
		if err = rows.Err(); err != nil {
			return view, err
		}
		cats, err := p.ShoppingCategories(ctx, e.Family)
		if err != nil {
			return view, err
		}
		for _, c := range cats {
			view.Categories = append(view.Categories, Option{c.ID, c.Name})
		}
	} else {
		view.Note = &payload.EntryInput
		view.Calendars = []Option{{0, "Семейный"}}
		cals, err := p.MemberCalendars(ctx, e.Family)
		if err != nil {
			return view, err
		}
		for _, c := range cals {
			if c.OwnerID == e.User && c.State == "active" {
				view.Calendars = append(view.Calendars, Option{c.ID, c.Name})
			}
		}
	}
	return view, nil
}

func editedCart(ctx context.Context, tx *sql.Tx, family int64, c *Cart) (ShoppingDraft, error) {
	d := ShoppingDraft{HomeID: c.HomeID, CategoryID: c.CategoryID, Planned: c.Planned}
	if len(c.Titles) < 1 || len(c.Titles) > 20 || c.HomeID < 1 || c.CategoryID < 0 || (c.CategoryID > 0 && c.Planned) {
		return d, calendar.ErrValidation
	}
	for _, title := range c.Titles {
		title = strings.TrimSpace(title)
		if title == "" || utf8.RuneCountInString(title) > 160 || strings.ContainsFunc(title, unicode.IsControl) {
			return d, calendar.ErrValidation
		}
		d.Titles = append(d.Titles, title)
	}
	err := tx.QueryRowContext(ctx, "SELECT name FROM homes WHERE family_id=$1 AND id=$2 AND NOT archived FOR SHARE", family, c.HomeID).Scan(&d.HomeName)
	if err == nil && c.CategoryID != 0 {
		err = tx.QueryRowContext(ctx, "SELECT name FROM shopping_categories WHERE family_id=$1 AND id=$2 FOR SHARE", family, c.CategoryID).Scan(&d.CategoryName)
	}
	if errors.Is(err, sql.ErrNoRows) {
		return d, calendar.ErrValidation
	}
	return d, err
}

// One transaction competes with the normal Telegram confirmation for the
// same row. Invalid edits roll back, leaving the original draft available.
func (p *Postgres) SubmitEditor(ctx context.Context, e Editor, edit *Edit) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var cart bool
	var message int64
	var token string
	err = tx.QueryRowContext(ctx, "SELECT d.payload ? 'Shopping',d.preview_id,d.token"+draftLookup+" FOR UPDATE OF d FOR SHARE OF l,m", e.Handle, e.Owner, e.Bot).Scan(&cart, &message, &token)
	if err != nil {
		return err
	}
	status := "Черновик отменён"
	if edit != nil {
		if (edit.Cart == nil) == (edit.Note == nil) || cart != (edit.Cart != nil) {
			return calendar.ErrValidation
		}
		if cart {
			d, err := editedCart(ctx, tx, e.Family, edit.Cart)
			if err != nil {
				return err
			}
			if err = insertShopping(ctx, tx, e.Family, e.User, d); err != nil {
				return err
			}
			list := d.CategoryName
			if list == "" {
				list = "Ближайшие"
				if d.Planned {
					list = "Запланированные"
				}
			}
			status = "✅ Покупки добавлены · " + d.HomeName + " · " + list
		} else {
			in := *edit.Note
			in.Kind = "event"
			in.Color = ""
			in.Version = 0
			in.Occurrence = ""
			if calendar.ValidateEntry(&in) != nil || strings.ContainsFunc(in.Title, unicode.IsControl) || strings.ContainsRune(in.Notes, 0) || (in.Repeat != "weekly" && len(in.Weekdays) > 0) || ((in.Repeat == "none" || in.Repeat == "") && in.Until != "") {
				return calendar.ErrValidation
			}
			if in.CalendarID != 0 {
				var ok bool
				if err = tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM member_calendars WHERE family_id=$1 AND owner_id=$2 AND id=$3 AND state='active' FOR SHARE)", e.Family, e.User, in.CalendarID).Scan(&ok); err != nil {
					return err
				}
				if !ok {
					return calendar.ErrValidation
				}
			}
			if _, err = insertEntry(ctx, tx, e.Family, e.User, in); err != nil {
				return err
			}
			status = "✅ Заметка создана\n" + in.Title + " · " + in.EntryDate + " " + in.StartTime
		}
	}
	if _, err = tx.ExecContext(ctx, "DELETE FROM ai_drafts WHERE token=$1", token); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT INTO draft_receipts(telegram_id,message_id,bot_id,status) VALUES($1,$2,$3,$4)", e.Owner, message, e.Bot, status); err != nil {
		return err
	}
	return tx.Commit()
}

type Receipt struct {
	Chat, Message int64
	Status        string
}

func (p *Postgres) NextReceipt(ctx context.Context, bot int64) (Receipt, error) {
	var r Receipt
	err := p.db.QueryRowContext(ctx, `UPDATE draft_receipts SET attempts=attempts+1,next_try=now()+interval '30 seconds'
 WHERE (telegram_id,message_id,bot_id)=(SELECT telegram_id,message_id,bot_id FROM draft_receipts
 WHERE bot_id=$1 AND next_try<=now() AND attempts<6 ORDER BY next_try LIMIT 1 FOR UPDATE SKIP LOCKED)
 RETURNING telegram_id,message_id,status`, bot).Scan(&r.Chat, &r.Message, &r.Status)
	return r, err
}
func (p *Postgres) ClearReceipt(ctx context.Context, bot int64, r Receipt) error {
	_, err := p.db.ExecContext(ctx, "DELETE FROM draft_receipts WHERE bot_id=$1 AND telegram_id=$2 AND message_id=$3", bot, r.Chat, r.Message)
	return err
}
