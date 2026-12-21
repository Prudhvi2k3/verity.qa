package users

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"verity-qa/internal/auth"
)

var (
	ErrUserNotFound   = errors.New("user not found")
	ErrDuplicateEmail = errors.New("a user with this email already exists")
	ErrInvalidRole    = errors.New("invalid user role")
)

var ValidRoles = []string{"admin", "qa_lead", "qa_engineer", "developer", "viewer"}

// User represents a safe user record without password hashes.
type User struct {
	ID         int64
	Email      string
	FullName   string
	Initials   string
	AvatarTone string
	Role       string
	IsActive   bool
	CreatedAt  time.Time
	UpdatedAt  time.Time
}

// CreateInput holds fields required to create a new user.
type CreateInput struct {
	Email      string
	FullName   string
	Role       string
	AvatarTone string
	Password   string
}

// UpdateInput holds fields editable by an administrator.
type UpdateInput struct {
	Email      string
	FullName   string
	Role       string
	AvatarTone string
	Password   string // Optional; only updated if non-empty
}

// Repository defines user persistence operations for handlers and tests.
type Repository interface {
	List(ctx context.Context, query, role, status string) ([]User, error)
	ListActive(ctx context.Context) ([]User, error)
	GetByID(ctx context.Context, id int64) (User, error)
	Create(ctx context.Context, input CreateInput, actorID int64) (User, error)
	Update(ctx context.Context, id int64, input UpdateInput, actorID int64) (User, error)
	SetActive(ctx context.Context, id int64, active bool, actorID int64) (User, error)
}

// Store implements Repository using PostgreSQL.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore creates a PostgreSQL-backed user store.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// IsValidRole checks whether role is one of the allowed database roles.
func IsValidRole(role string) bool {
	for _, r := range ValidRoles {
		if r == role {
			return true
		}
	}
	return false
}

// ComputeInitials derives up to 2 uppercase initials from a full name.
func ComputeInitials(fullName string) string {
	parts := strings.Fields(fullName)
	if len(parts) == 0 {
		return "U"
	}
	var b strings.Builder
	for _, p := range parts {
		for _, r := range p {
			if unicode.IsLetter(r) || unicode.IsDigit(r) {
				b.WriteRune(unicode.ToUpper(r))
				break
			}
		}
		if b.Len() >= 2 {
			break
		}
	}
	if b.Len() == 0 {
		return "U"
	}
	return b.String()
}

// List returns users filtered by optional search query, role, and active status.
func (s *Store) List(ctx context.Context, query, role, status string) ([]User, error) {
	sql := `
		SELECT id, email, full_name, initials, avatar_tone, role, is_active, created_at, updated_at
		FROM users
		WHERE ($1 = '' OR LOWER(full_name) LIKE '%' || LOWER($1) || '%' OR LOWER(email) LIKE '%' || LOWER($1) || '%')
		  AND ($2 = '' OR role = $2)
		  AND ($3 = '' OR ($3 = 'active' AND is_active = TRUE) OR ($3 = 'inactive' AND is_active = FALSE))
		ORDER BY is_active DESC, full_name ASC
	`
	rows, err := s.pool.Query(ctx, sql, strings.TrimSpace(query), strings.TrimSpace(role), strings.TrimSpace(status))
	if err != nil {
		return nil, fmt.Errorf("listing users: %w", err)
	}
	defer rows.Close()

	var result []User
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Email, &u.FullName, &u.Initials, &u.AvatarTone, &u.Role, &u.IsActive, &u.CreatedAt, &u.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scanning user row: %w", err)
		}
		result = append(result, u)
	}
	return result, rows.Err()
}

// ListActive returns all active users ordered by full name (used for member selectors).
func (s *Store) ListActive(ctx context.Context) ([]User, error) {
	return s.List(ctx, "", "", "active")
}

// GetByID fetches a single user by primary key.
func (s *Store) GetByID(ctx context.Context, id int64) (User, error) {
	const sql = `
		SELECT id, email, full_name, initials, avatar_tone, role, is_active, created_at, updated_at
		FROM users
		WHERE id = $1
	`
	var u User
	err := s.pool.QueryRow(ctx, sql, id).Scan(
		&u.ID, &u.Email, &u.FullName, &u.Initials, &u.AvatarTone, &u.Role, &u.IsActive, &u.CreatedAt, &u.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, ErrUserNotFound
		}
		return User{}, fmt.Errorf("fetching user %d: %w", id, err)
	}
	return u, nil
}

// Create inserts a new user with a hashed password and records an audit entry.
func (s *Store) Create(ctx context.Context, input CreateInput, actorID int64) (User, error) {
	if !IsValidRole(input.Role) {
		return User{}, ErrInvalidRole
	}
	hash, err := auth.HashPassword(input.Password)
	if err != nil {
		return User{}, err
	}

	tone := strings.TrimSpace(input.AvatarTone)
	if tone == "" {
		tone = "indigo"
	}
	initials := ComputeInitials(input.FullName)

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return User{}, fmt.Errorf("starting transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	const insertSQL = `
		INSERT INTO users (email, full_name, initials, avatar_tone, role, is_active, password_hash)
		VALUES ($1, $2, $3, $4, $5, TRUE, $6)
		RETURNING id, email, full_name, initials, avatar_tone, role, is_active, created_at, updated_at
	`
	var u User
	err = tx.QueryRow(ctx, insertSQL,
		strings.TrimSpace(input.Email),
		strings.TrimSpace(input.FullName),
		initials,
		tone,
		input.Role,
		hash,
	).Scan(&u.ID, &u.Email, &u.FullName, &u.Initials, &u.AvatarTone, &u.Role, &u.IsActive, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return User{}, ErrDuplicateEmail
		}
		return User{}, fmt.Errorf("inserting user: %w", err)
	}

	var actorPtr *int64
	if actorID > 0 {
		actorPtr = &actorID
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO audit_logs (actor_id, entity_type, entity_id, action, summary) VALUES ($1, 'user', $2, 'created', $3)`,
		actorPtr, u.ID, fmt.Sprintf("Created user %s (%s)", u.FullName, u.Role),
	); err != nil {
		return User{}, fmt.Errorf("recording user audit log: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return User{}, fmt.Errorf("committing user creation: %w", err)
	}
	return u, nil
}

// Update modifies user details and optionally updates the password hash.
func (s *Store) Update(ctx context.Context, id int64, input UpdateInput, actorID int64) (User, error) {
	if !IsValidRole(input.Role) {
		return User{}, ErrInvalidRole
	}

	tone := strings.TrimSpace(input.AvatarTone)
	if tone == "" {
		tone = "indigo"
	}
	initials := ComputeInitials(input.FullName)

	var newHash string
	if input.Password != "" {
		h, err := auth.HashPassword(input.Password)
		if err != nil {
			return User{}, err
		}
		newHash = h
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return User{}, fmt.Errorf("starting transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var u User
	if newHash != "" {
		const sql = `
			UPDATE users
			SET email = $1, full_name = $2, initials = $3, avatar_tone = $4, role = $5, password_hash = $6, updated_at = NOW()
			WHERE id = $7
			RETURNING id, email, full_name, initials, avatar_tone, role, is_active, created_at, updated_at
		`
		err = tx.QueryRow(ctx, sql, strings.TrimSpace(input.Email), strings.TrimSpace(input.FullName), initials, tone, input.Role, newHash, id).
			Scan(&u.ID, &u.Email, &u.FullName, &u.Initials, &u.AvatarTone, &u.Role, &u.IsActive, &u.CreatedAt, &u.UpdatedAt)
	} else {
		const sql = `
			UPDATE users
			SET email = $1, full_name = $2, initials = $3, avatar_tone = $4, role = $5, updated_at = NOW()
			WHERE id = $6
			RETURNING id, email, full_name, initials, avatar_tone, role, is_active, created_at, updated_at
		`
		err = tx.QueryRow(ctx, sql, strings.TrimSpace(input.Email), strings.TrimSpace(input.FullName), initials, tone, input.Role, id).
			Scan(&u.ID, &u.Email, &u.FullName, &u.Initials, &u.AvatarTone, &u.Role, &u.IsActive, &u.CreatedAt, &u.UpdatedAt)
	}

	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, ErrUserNotFound
		}
		if isUniqueViolation(err) {
			return User{}, ErrDuplicateEmail
		}
		return User{}, fmt.Errorf("updating user %d: %w", id, err)
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO audit_logs (actor_id, entity_type, entity_id, action, summary) VALUES ($1, 'user', $2, 'updated', $3)`,
		actorID, u.ID, fmt.Sprintf("Updated user %s (%s)", u.FullName, u.Role),
	); err != nil {
		return User{}, fmt.Errorf("recording user update audit log: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return User{}, fmt.Errorf("committing user update: %w", err)
	}
	return u, nil
}

// SetActive activates or deactivates a user, revoking active sessions when deactivated.
func (s *Store) SetActive(ctx context.Context, id int64, active bool, actorID int64) (User, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return User{}, fmt.Errorf("starting transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	const sql = `
		UPDATE users
		SET is_active = $1, updated_at = NOW()
		WHERE id = $2
		RETURNING id, email, full_name, initials, avatar_tone, role, is_active, created_at, updated_at
	`
	var u User
	err = tx.QueryRow(ctx, sql, active, id).
		Scan(&u.ID, &u.Email, &u.FullName, &u.Initials, &u.AvatarTone, &u.Role, &u.IsActive, &u.CreatedAt, &u.UpdatedAt)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return User{}, ErrUserNotFound
		}
		return User{}, fmt.Errorf("updating user status: %w", err)
	}

	if !active {
		if _, err := tx.Exec(ctx, `DELETE FROM user_sessions WHERE user_id = $1`, id); err != nil {
			return User{}, fmt.Errorf("revoking deactivated user sessions: %w", err)
		}
	}

	action := "activated"
	summary := "Activated user " + u.FullName
	if !active {
		action = "deactivated"
		summary = "Deactivated user " + u.FullName
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO audit_logs (actor_id, entity_type, entity_id, action, summary) VALUES ($1, 'user', $2, $3, $4)`,
		actorID, u.ID, action, summary,
	); err != nil {
		return User{}, fmt.Errorf("recording user status audit log: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return User{}, fmt.Errorf("committing user status change: %w", err)
	}
	return u, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
