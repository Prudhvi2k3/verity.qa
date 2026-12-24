package auth

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrInvalidCredentials = errors.New("invalid email or password")
	ErrUserInactive       = errors.New("user account is deactivated")
	ErrSessionNotFound    = errors.New("session not found or expired")
)

// ProjectNavOption represents an accessible project in the sidebar project selector.
type ProjectNavOption struct {
	ID     int64
	Code   string
	Name   string
	Status string
}

// SessionUser represents the authenticated user attached to a request context.
// It intentionally excludes password hashes.
type SessionUser struct {
	ID                int64
	Email             string
	FullName          string
	Initials          string
	AvatarTone        string
	Role              string
	IsActive          bool
	CSRFToken         string
	ActiveProjectID   int64
	ActiveProjectCode string
	ActiveProjectName string
	Projects          []ProjectNavOption
}

type loginRecord struct {
	ID           int64
	Email        string
	FullName     string
	Initials     string
	AvatarTone   string
	Role         string
	IsActive     bool
	PasswordHash string
}

// SessionStore defines the persistence operations needed by auth middleware and handlers.
type SessionStore interface {
	Authenticate(ctx context.Context, email, password string) (*SessionUser, error)
	CreateSession(ctx context.Context, userID int64, ttl time.Duration) (rawToken string, csrfToken string, err error)
	GetSessionUser(ctx context.Context, rawToken string) (*SessionUser, error)
	DeleteSession(ctx context.Context, rawToken string) error
}

// Store implements SessionStore backed by PostgreSQL.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore creates a PostgreSQL-backed auth store.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Authenticate verifies email, password, and active status against PostgreSQL.
func (s *Store) Authenticate(ctx context.Context, email, password string) (*SessionUser, error) {
	const query = `
		SELECT id, email, full_name, initials, avatar_tone, role, is_active, password_hash
		FROM users
		WHERE LOWER(email) = LOWER($1)
	`

	var rec loginRecord
	err := s.pool.QueryRow(ctx, query, email).Scan(
		&rec.ID,
		&rec.Email,
		&rec.FullName,
		&rec.Initials,
		&rec.AvatarTone,
		&rec.Role,
		&rec.IsActive,
		&rec.PasswordHash,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrInvalidCredentials
		}
		return nil, fmt.Errorf("querying user for login: %w", err)
	}

	if !VerifyPassword(rec.PasswordHash, password) {
		return nil, ErrInvalidCredentials
	}
	if !rec.IsActive {
		return nil, ErrUserInactive
	}

	return &SessionUser{
		ID:         rec.ID,
		Email:      rec.Email,
		FullName:   rec.FullName,
		Initials:   rec.Initials,
		AvatarTone: rec.AvatarTone,
		Role:       rec.Role,
		IsActive:   rec.IsActive,
	}, nil
}

// CreateSession inserts a new server-side session and returns the raw cookie token and CSRF token.
func (s *Store) CreateSession(ctx context.Context, userID int64, ttl time.Duration) (string, string, error) {
	rawToken, err := GenerateRandomToken()
	if err != nil {
		return "", "", err
	}
	csrfToken, err := GenerateRandomToken()
	if err != nil {
		return "", "", err
	}

	const query = `
		INSERT INTO user_sessions (token_hash, user_id, csrf_token, expires_at)
		VALUES ($1, $2, $3, $4)
	`
	expiresAt := time.Now().UTC().Add(ttl)
	if _, err := s.pool.Exec(ctx, query, HashToken(rawToken), userID, csrfToken, expiresAt); err != nil {
		return "", "", fmt.Errorf("creating user session: %w", err)
	}

	return rawToken, csrfToken, nil
}

// GetSessionUser resolves an active, non-expired session token to its user.
func (s *Store) GetSessionUser(ctx context.Context, rawToken string) (*SessionUser, error) {
	if rawToken == "" {
		return nil, ErrSessionNotFound
	}

	const query = `
		SELECT u.id, u.email, u.full_name, u.initials, u.avatar_tone, u.role, u.is_active, s.csrf_token
		FROM user_sessions s
		JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1
		  AND s.expires_at > NOW()
		  AND u.is_active = TRUE
	`

	var user SessionUser
	err := s.pool.QueryRow(ctx, query, HashToken(rawToken)).Scan(
		&user.ID,
		&user.Email,
		&user.FullName,
		&user.Initials,
		&user.AvatarTone,
		&user.Role,
		&user.IsActive,
		&user.CSRFToken,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrSessionNotFound
		}
		return nil, fmt.Errorf("loading session user: %w", err)
	}

	return &user, nil
}

// DeleteSession removes a session from PostgreSQL during logout.
func (s *Store) DeleteSession(ctx context.Context, rawToken string) error {
	if rawToken == "" {
		return nil
	}
	if _, err := s.pool.Exec(ctx, `DELETE FROM user_sessions WHERE token_hash = $1`, HashToken(rawToken)); err != nil {
		return fmt.Errorf("deleting session: %w", err)
	}
	return nil
}
