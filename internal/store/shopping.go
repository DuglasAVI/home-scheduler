package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"

	"github.com/DuglasAVI/home-scheduler/internal/calendar"
	"github.com/lib/pq"
)

type Home struct {
	ID       int64      `json:"id"`
	Name     string     `json:"name"`
	Main     bool       `json:"main"`
	Archived bool       `json:"archived"`
	Items    []Purchase `json:"items"`
}
type Purchase struct {
	CategoryID int64  `json:"categoryId"`
	ID         int64  `json:"id"`
	Title      string `json:"title"`
	Planned    bool   `json:"planned"`
	Author     string `json:"author"`
	Version    int64  `json:"version"`
}

func (p *Postgres) Shopping(ctx context.Context, family int64) ([]Home, error) {
	rows, err := p.db.QueryContext(ctx, `
 SELECT h.id,h.name,h.main,h.archived,coalesce(i.id,0),coalesce(i.title,''),coalesce(i.planned,false),coalesce(u.username,''),coalesce(i.version,0),coalesce(i.category_id,0)
 FROM homes h LEFT JOIN shopping_items i ON i.home_id=h.id AND NOT h.archived
 LEFT JOIN users u ON u.id=i.created_by
 WHERE h.family_id=$1 ORDER BY h.main DESC,h.id,i.id`, family)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	homes := []Home{}
	for rows.Next() {
		var h Home
		var i Purchase
		if err := rows.Scan(&h.ID, &h.Name, &h.Main, &h.Archived, &i.ID, &i.Title, &i.Planned, &i.Author, &i.Version, &i.CategoryID); err != nil {
			return nil, err
		}
		if len(homes) == 0 || homes[len(homes)-1].ID != h.ID {
			h.Items = []Purchase{}
			homes = append(homes, h)
		}
		if i.ID != 0 {
			home := &homes[len(homes)-1]
			home.Items = append(home.Items, i)
		}
	}
	return homes, rows.Err()
}

var ErrHomeName = errors.New("Дом с таким названием уже есть")

func (p *Postgres) SaveHome(ctx context.Context, family, home int64, name string, archived bool) error {
	var err error
	if home == 0 {
		_, err = p.db.ExecContext(ctx, "INSERT INTO homes(family_id,name) VALUES($1,$2)", family, name)
	} else {
		err = p.db.QueryRowContext(ctx, `UPDATE homes SET name=$3,archived=$4
 WHERE family_id=$1 AND id=$2 AND NOT (main AND $4) RETURNING id`, family, home, name, archived).Scan(&home)
	}
	if isUniqueViolation(err) {
		return ErrHomeName
	}
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// Lock the active home while writing so archiving cannot race a purchase.
func (p *Postgres) ChangePurchase(ctx context.Context, family, home, user int64, item Purchase, remove bool) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := claimOperation(ctx, tx, user); err != nil {
		return err
	}
	err = tx.QueryRowContext(ctx, `SELECT id FROM homes WHERE family_id=$1 AND id=$2 AND NOT archived FOR SHARE`, family, home).Scan(&home)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if item.CategoryID != 0 {
		err = tx.QueryRowContext(ctx, "SELECT id FROM shopping_categories WHERE family_id=$1 AND id=$2 FOR SHARE", family, item.CategoryID).Scan(&item.CategoryID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
	}
	var result sql.Result
	switch {
	case remove:
		result, err = tx.ExecContext(ctx, "DELETE FROM shopping_items WHERE home_id=$1 AND id=$2 AND version=$3", home, item.ID, item.Version)
	case item.ID != 0:
		result, err = tx.ExecContext(ctx, `UPDATE shopping_items SET title=$4,planned=$5,category_id=NULLIF($6::bigint,0),version=version+1
 WHERE home_id=$1 AND id=$2 AND version=$3`, home, item.ID, item.Version, item.Title, item.Planned, item.CategoryID)
	default:
		result, err = tx.ExecContext(ctx, "INSERT INTO shopping_items(home_id,created_by,title,planned,category_id) VALUES($1,$2,$3,$4,NULLIF($5::bigint,0))", home, user, item.Title, item.Planned, item.CategoryID)
	}
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return calendar.ErrConflict
	}
	return tx.Commit()
}

func (p *Postgres) SetMainHome(ctx context.Context, family, home int64) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	// Serialize changes to the single default, including concurrent requests.
	if _, err = tx.ExecContext(ctx, "SELECT id FROM families WHERE id=$1 FOR UPDATE", family); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE homes SET main=false WHERE family_id=$1 AND main", family); err != nil {
		return err
	}
	err = tx.QueryRowContext(ctx, "UPDATE homes SET main=true WHERE family_id=$1 AND id=$2 AND NOT archived RETURNING id", family, home).Scan(&home)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return tx.Commit()
}

type ShoppingDraft struct {
	CategoryID   int64
	CategoryName string
	HomeID       int64
	HomeName     string
	Titles       []string
	Planned      bool
}

func insertShopping(ctx context.Context, tx *sql.Tx, family, user int64, d ShoppingDraft) error {
	var id int64
	err := tx.QueryRowContext(ctx, "SELECT id FROM homes WHERE family_id=$1 AND id=$2 AND name=$3 AND NOT archived FOR SHARE", family, d.HomeID, d.HomeName).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if d.CategoryID != 0 {
		err = tx.QueryRowContext(ctx, "SELECT id FROM shopping_categories WHERE family_id=$1 AND id=$2 AND name=$3 FOR SHARE", family, d.CategoryID, d.CategoryName).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
	}
	for _, title := range d.Titles {
		if _, err = tx.ExecContext(ctx, "INSERT INTO shopping_items(home_id,created_by,title,planned,category_id) VALUES($1,$2,$3,$4,NULLIF($5::bigint,0))", d.HomeID, user, title, d.Planned, d.CategoryID); err != nil {
			return err
		}
	}
	return nil
}

type ShoppingCategory struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

func (p *Postgres) ShoppingCategories(ctx context.Context, family int64) ([]ShoppingCategory, error) {
	rows, err := p.db.QueryContext(ctx, "SELECT id,name FROM shopping_categories WHERE family_id=$1 ORDER BY id", family)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []ShoppingCategory{}
	for rows.Next() {
		var c ShoppingCategory
		if err = rows.Scan(&c.ID, &c.Name); err != nil {
			return nil, err
		}
		list = append(list, c)
	}
	return list, rows.Err()
}

var ErrCategoryName = errors.New("Категория с таким названием уже есть")
var ErrCategoryUsed = errors.New("Сначала перенесите или удалите покупки из этой категории во всех домах, включая архивные")

func (p *Postgres) SaveShoppingCategory(ctx context.Context, family, id int64, name string) (ShoppingCategory, error) {
	c := ShoppingCategory{Name: name}
	key := strings.ToLower(name)
	if key == "ближайшие" || key == "запланированные" {
		return c, ErrCategoryName
	}
	var err error
	if id == 0 {
		err = p.db.QueryRowContext(ctx, "INSERT INTO shopping_categories(family_id,name,normalized) VALUES($1,$2,$3) RETURNING id", family, name, key).Scan(&c.ID)
	} else {
		err = p.db.QueryRowContext(ctx, "UPDATE shopping_categories SET name=$2,normalized=$3 WHERE family_id=$1 AND id=$4 RETURNING id", family, name, key, id).Scan(&c.ID)
	}
	if isUniqueViolation(err) {
		return c, ErrCategoryName
	}
	if errors.Is(err, sql.ErrNoRows) {
		return c, ErrNotFound
	}
	return c, err
}

func (p *Postgres) DeleteShoppingCategory(ctx context.Context, family, id int64) error {
	err := p.db.QueryRowContext(ctx, "DELETE FROM shopping_categories WHERE family_id=$1 AND id=$2 RETURNING id", family, id).Scan(&id)
	var pg *pq.Error
	if errors.As(err, &pg) && pg.Code == "23503" {
		return ErrCategoryUsed
	}
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotFound
	}
	return err
}
