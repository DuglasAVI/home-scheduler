package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/DuglasAVI/home-scheduler/internal/auth"
)

func (p *Postgres) CreateUser(ctx context.Context, username, normalized, hash string) (auth.User, error) {
	var user auth.User
	err := p.db.QueryRowContext(ctx,
		`INSERT INTO users (username, username_normalized, pass_hash)
		 VALUES ($1, $2, $3) RETURNING id, username`, username, normalized, hash).
		Scan(&user.ID, &user.Username)
	if isUniqueViolation(err) {
		return auth.User{}, auth.ErrUsernameTaken
	}
	return user, err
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
