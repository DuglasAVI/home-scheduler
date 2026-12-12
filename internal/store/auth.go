package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/auth"
)

func (p *Postgres) SaveServiceInvite(ctx context.Context, userID int64, hash []byte) error {
	_, err := p.db.ExecContext(ctx, `WITH expired AS (DELETE FROM service_invites WHERE expires_at<=now())
 INSERT INTO service_invites(created_by,token_hash) VALUES ($1,$2)`, userID, hash)
	return err
}

// Reject unknown codes before spending memory on Argon2.
func (p *Postgres) CheckServiceInvite(ctx context.Context, hash []byte) error {
	var ok bool
	err := p.db.QueryRowContext(ctx, `SELECT EXISTS(SELECT FROM service_invites WHERE token_hash=$1 AND expires_at>now())`, hash).Scan(&ok)
	if err == nil && !ok {
		return auth.ErrInvite
	}
	return err
}

func (p *Postgres) CreateUser(ctx context.Context, username, normalized, hash string, invite []byte) (auth.User, error) {
	var user auth.User
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return user, err
	}
	defer tx.Rollback()
	// Consume only on successful insert, even if two registrations race.
	var consumed int
	err = tx.QueryRowContext(ctx, `DELETE FROM service_invites WHERE token_hash=$1 AND expires_at>now() RETURNING 1`, invite).Scan(&consumed)
	if errors.Is(err, sql.ErrNoRows) {
		return user, auth.ErrInvite
	}
	if err != nil {
		return user, err
	}
	err = tx.QueryRowContext(ctx,
		`INSERT INTO users (username, username_normalized, pass_hash)
		 VALUES ($1, $2, $3) RETURNING id, username`, username, normalized, hash).
		Scan(&user.ID, &user.Username)
	if isUniqueViolation(err) {
		return auth.User{}, auth.ErrUsernameTaken
	}
	if err != nil {
		return user, err
	}
	return user, tx.Commit()
}

func (p *Postgres) UserByUsername(ctx context.Context, normalized string) (auth.User, string, error) {
	var user auth.User
	var hash string
	err := p.db.QueryRowContext(ctx,
		`SELECT id, username, pass_hash FROM users WHERE username_normalized = $1`, normalized).
		Scan(&user.ID, &user.Username, &hash)
	return user, hash, err
}

func (p *Postgres) CreateSession(ctx context.Context, userID int64, tokenHash []byte, expiresAt time.Time) error {
	_, err := p.db.ExecContext(ctx,
		`INSERT INTO sessions (user_id, token_hash, expires_at) VALUES ($1, $2, $3)`,
		userID, tokenHash, expiresAt)
	return err
}

func (p *Postgres) UserBySession(ctx context.Context, tokenHash []byte, now time.Time) (auth.User, error) {
	var user auth.User
	err := p.db.QueryRowContext(ctx,
		`SELECT u.id, u.username FROM sessions s
		 JOIN users u ON u.id = s.user_id
		 WHERE s.token_hash = $1 AND s.revoked_at IS NULL AND s.expires_at > $2`, tokenHash, now).
		Scan(&user.ID, &user.Username)
	if errors.Is(err, sql.ErrNoRows) {
		return auth.User{}, ErrNotFound
	}
	return user, err
}

func (p *Postgres) RevokeSession(ctx context.Context, tokenHash []byte) error {
	_, err := p.db.ExecContext(ctx,
		`UPDATE sessions SET revoked_at = now() WHERE token_hash = $1 AND revoked_at IS NULL`, tokenHash)
	return err
}

func (p *Postgres) ChangePassword(ctx context.Context, userID int64, oldHash, newHash string, keep []byte) error {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var id int64
	if err = tx.QueryRowContext(ctx, "UPDATE users SET pass_hash=$3 WHERE id=$1 AND pass_hash=$2 RETURNING id", userID, oldHash, newHash).Scan(&id); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "UPDATE sessions SET revoked_at=now() WHERE user_id=$1 AND token_hash<>$2 AND revoked_at IS NULL", userID, keep); err != nil {
		return err
	}
	return tx.Commit()
}
