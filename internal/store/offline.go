package store

import (
	"context"
	"database/sql"
	"errors"

	"github.com/DuglasAVI/home-scheduler/internal/calendar"
)

type operationKey struct{}
type operation struct {
	id          string
	fingerprint [32]byte
}

var ErrAlreadyApplied = errors.New("operation already applied")

func WithOperation(ctx context.Context, id string, fingerprint [32]byte) context.Context {
	return context.WithValue(ctx, operationKey{}, operation{id, fingerprint})
}

// The receipt commits with the mutation. Concurrent retries wait for this
// transaction and a failed validation or write never consumes a key.
func claimOperation(ctx context.Context, tx *sql.Tx, user int64) error {
	op, ok := ctx.Value(operationKey{}).(operation)
	if !ok {
		return nil
	}
	result, err := tx.ExecContext(ctx, `INSERT INTO offline_operations (user_id, operation_id, fingerprint)
 VALUES ($1,$2,$3) ON CONFLICT DO NOTHING`, user, op.id, op.fingerprint[:])
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil || n > 0 {
		return err
	}
	var same bool
	if err := tx.QueryRowContext(ctx, `SELECT fingerprint=$3 FROM offline_operations
 WHERE user_id=$1 AND operation_id=$2`, user, op.id, op.fingerprint[:]).Scan(&same); err != nil {
		return err
	}
	if !same {
		return calendar.ErrConflict
	}
	return ErrAlreadyApplied
}
