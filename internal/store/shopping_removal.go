package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/calendar"
)

// Use elapsed hours so the boundary is independent of the database time zone and DST.
const purchaseRetention = 90 * 24 * time.Hour

var historyCutoff = fmt.Sprintf("now() - interval '%d hours'", purchaseRetention/time.Hour)

var ErrPurchaseExpired = errors.New("С момента покупки прошло 90 дней или больше. Проверьте дату и время устройства")

func (p *Postgres) PurgePurchaseHistory(ctx context.Context) error {
	_, err := p.db.ExecContext(ctx, "DELETE FROM shopping_items WHERE bought_at <= "+historyCutoff)
	return err
}

func (p *Postgres) ClearPurchaseHistory(ctx context.Context, family int64, dest ShoppingDraft) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := lockDestination(ctx, tx, family, &dest); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, `DELETE FROM shopping_items
 WHERE home_id=$1 AND planned=$2 AND coalesce(category_id,0)=$3 AND bought_at IS NOT NULL`, dest.HomeID, dest.Planned, dest.CategoryID); err != nil {
		return err
	}
	return tx.Commit()
}

func (p *Postgres) DiscardPurchase(ctx context.Context, family, home, user, item, version int64) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := claimOperation(ctx, tx, user); err != nil {
		return err
	}
	if err := lockDestination(ctx, tx, family, &ShoppingDraft{HomeID: home}); err != nil {
		return err
	}
	result, err := tx.ExecContext(ctx, `DELETE FROM shopping_items
 WHERE home_id=$1 AND id=$2 AND version=$3 AND bought_at IS NULL`, home, item, version)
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
