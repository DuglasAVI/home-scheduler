package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	MinPasswordLen = 8
	MaxPasswordLen = 128
	SessionTTL     = 30 * 24 * time.Hour
)

var (
	ErrInvite             = errors.New("нужен действующий код регистрации в сервисе")
	ErrUsernameTaken      = errors.New("это имя уже занято")
	ErrInvalidCredentials = errors.New("неверное имя или пароль")
	ErrInvalidUsername    = errors.New("имя должно содержать от 2 до 40 символов")
	ErrWeakPassword       = errors.New("пароль должен содержать от 8 до 128 символов")
)

type User struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
}

type Store interface {
	ChangePassword(context.Context, int64, string, string, []byte) error
	SaveServiceInvite(context.Context, int64, []byte) error
	CheckServiceInvite(context.Context, []byte) error
	CreateUser(ctx context.Context, username, normalized, hash string, invite []byte) (User, error)
	UserByUsername(ctx context.Context, normalized string) (User, string, error)
	CreateSession(ctx context.Context, userID int64, tokenHash []byte, expiresAt time.Time) error
	UserBySession(ctx context.Context, tokenHash []byte, now time.Time) (User, error)
	RevokeSession(ctx context.Context, tokenHash []byte) error
}

type Service struct {
	store Store
	now   func() time.Time
}

func NewService(store Store) *Service {
	return &Service{store: store, now: time.Now}
}

func NormalizeUsername(username string) (string, error) {
	username = strings.TrimSpace(username)
	if utf8.RuneCountInString(username) < 2 || utf8.RuneCountInString(username) > 40 {
		return "", ErrInvalidUsername
	}
	for _, r := range username {
		if r < 32 || r == 127 {
			return "", ErrInvalidUsername
		}
	}
	return username, nil
}

func ValidatePassword(password string) error {
	if len(password) < MinPasswordLen || len(password) > MaxPasswordLen {
		return ErrWeakPassword
	}
	return nil
}

func (s *Service) Invite(ctx context.Context, userID int64) (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	code := hex.EncodeToString(b[:])
	return code, s.store.SaveServiceInvite(ctx, userID, TokenHash(code))
}

func (s *Service) Register(ctx context.Context, username, password, code string) (User, string, error) {
	display, err := NormalizeUsername(username)
	if err != nil {
		return User{}, "", err
	}
	if err := ValidatePassword(password); err != nil {
		return User{}, "", err
	}
	code = strings.ToLower(strings.TrimSpace(code))
	if len(code) != 32 {
		return User{}, "", ErrInvite
	}
	invite := TokenHash(code)
	if err := s.store.CheckServiceInvite(ctx, invite); err != nil {
		return User{}, "", err
	}
	hash, err := HashPassword(password)
	if err != nil {
		return User{}, "", err
	}
	user, err := s.store.CreateUser(ctx, display, strings.ToLower(display), hash, invite)
	if err != nil {
		return User{}, "", err
	}
	token, err := s.CreateSession(ctx, user.ID)
	return user, token, err
}

func (s *Service) Login(ctx context.Context, username, password string) (User, string, error) {
	normalized := strings.ToLower(strings.TrimSpace(username))
	user, hash, err := s.store.UserByUsername(ctx, normalized)
	if err != nil {
		VerifyPassword(dummyHash, password)
		return User{}, "", ErrInvalidCredentials
	}
	if !VerifyPassword(hash, password) {
		return User{}, "", ErrInvalidCredentials
	}
	token, err := s.CreateSession(ctx, user.ID)
	return user, token, err
}

func (s *Service) CreateSession(ctx context.Context, userID int64) (string, error) {
	token, err := NewToken()
	if err != nil {
		return "", err
	}
	if err := s.store.CreateSession(ctx, userID, TokenHash(token), s.now().Add(SessionTTL)); err != nil {
		return "", err
	}
	return token, nil
}

func (s *Service) ResolveSession(ctx context.Context, token string) (User, error) {
	return s.store.UserBySession(ctx, TokenHash(token), s.now())
}

func (s *Service) Logout(ctx context.Context, token string) error {
	return s.store.RevokeSession(ctx, TokenHash(token))
}

func NewToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

func TokenHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

func (s *Service) ChangePassword(ctx context.Context, u User, current, next, token string) error {
	if err := ValidatePassword(next); err != nil {
		return err
	}
	_, oldHash, err := s.store.UserByUsername(ctx, strings.ToLower(u.Username))
	if err != nil {
		return err
	}
	if !VerifyPassword(oldHash, current) {
		return ErrInvalidCredentials
	}
	newHash, err := HashPassword(next)
	if err != nil {
		return err
	}
	return s.store.ChangePassword(ctx, u.ID, oldHash, newHash, TokenHash(token))
}
