package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"verity-qa/internal/auth"
)

var (
	ErrTestCaseNotFound = errors.New("test case not found")
	ErrVersionNotFound  = errors.New("test case version not found")
	ErrCategoryNotFound = errors.New("test category not found")
	ErrDuplicateCode    = errors.New("a test case with this code already exists")
	ErrDuplicateCat     = errors.New("a category with this name already exists")
	ErrForbidden        = errors.New("only administrators and QA leads can manage test cases")
	ErrInvalidPriority  = errors.New("invalid priority")
	ErrInvalidStatus    = errors.New("invalid status")
)

var (
	ValidPriorities = []string{"Critical", "High", "Medium", "Low"}
	ValidStatuses   = []string{"Draft", "In review", "Approved", "Archived"}
)

// Category represents a reusable test suite/category.
type Category struct {
	ID          int64
	Name        string
	Description string
}

// TestCase represents a reusable test case joined with its active version snapshot.
type TestCase struct {
	ID                   int64
	Code                 string
	CategoryID           int64
	CategoryName         string
	Module               string
	Priority             string
	Status               string
	CurrentVersionNumber int
	Title                string
	Description          string
	Preconditions        string
	TestInputs           string
	Steps                []string
	ExpectedResult       string
	CreatedBy            int64
	CreatedByName        string
	UpdatedBy            int64
	UpdatedByName        string
	CreatedAt            time.Time
	UpdatedAt            time.Time
}

// Version represents a single immutable snapshot in test_case_versions.
type Version struct {
	ID             int64
	TestCaseID     int64
	VersionNumber  int
	Title          string
	Description    string
	Preconditions  string
	TestInputs     string
	Steps          []string
	ExpectedResult string
	CreatedBy      int64
	CreatedByName  string
	CreatedAt      time.Time
}

// SummaryStats holds counts for the top library KPI cards.
type SummaryStats struct {
	Total    int
	Approved int
	InReview int
	Draft    int
}

// ListFilter holds search, filter, sort, and pagination parameters.
type ListFilter struct {
	Query      string
	CategoryID int64
	Priority   string
	Status     string
	SortBy     string
	Page       int
	PageSize   int
}

// ListResult holds a paginated page of test cases.
type ListResult struct {
	Items      []TestCase
	TotalCount int
	Page       int
	PageSize   int
	TotalPages int
}

// CreateInput holds fields for creating a new test case and its v1 snapshot.
type CreateInput struct {
	Code           string
	Title          string
	Description    string
	CategoryID     int64
	Module         string
	Priority       string
	Status         string
	Preconditions  string
	TestInputs     string
	Steps          []string
	ExpectedResult string
}

// UpdateInput holds fields for editing a test case (creates a new immutable version).
type UpdateInput struct {
	Code           string
	Title          string
	Description    string
	CategoryID     int64
	Module         string
	Priority       string
	Status         string
	Preconditions  string
	TestInputs     string
	Steps          []string
	ExpectedResult string
}

// Repository defines test case library persistence operations.
type Repository interface {
	ListCategories(ctx context.Context) ([]Category, error)
	CreateCategory(ctx context.Context, name, description string, actor *auth.SessionUser) (Category, error)
	Summary(ctx context.Context) (SummaryStats, error)
	List(ctx context.Context, filter ListFilter) (ListResult, error)
	GetByID(ctx context.Context, id int64, versionNum int) (TestCase, []Version, Version, error)
	Create(ctx context.Context, input CreateInput, actor *auth.SessionUser) (TestCase, error)
	Update(ctx context.Context, id int64, input UpdateInput, actor *auth.SessionUser) (TestCase, error)
	Archive(ctx context.Context, id int64, actor *auth.SessionUser) (TestCase, error)
}

// Store implements Repository backed by PostgreSQL.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore creates a PostgreSQL-backed test case library store.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// CanManageLibrary reports whether actor can create, edit, or archive test cases.
func CanManageLibrary(actor *auth.SessionUser) bool {
	if actor == nil {
		return false
	}
	return actor.Role == "admin" || actor.Role == "qa_lead"
}

// IsValidPriority checks allowed priority values.
func IsValidPriority(p string) bool {
	for _, v := range ValidPriorities {
		if v == p {
			return true
		}
	}
	return false
}

// IsValidStatus checks allowed status values.
func IsValidStatus(s string) bool {
	for _, v := range ValidStatuses {
		if v == s {
			return true
		}
	}
	return false
}

// ParseSteps splits a newline-delimited steps string into trimmed non-empty steps.
func ParseSteps(raw string) []string {
	lines := strings.Split(raw, "\n")
	steps := make([]string, 0, len(lines))
	for _, l := range lines {
		clean := strings.TrimSpace(l)
		if clean != "" {
			steps = append(steps, clean)
		}
	}
	return steps
}

// ListCategories returns all test categories ordered alphabetically.
func (s *Store) ListCategories(ctx context.Context) ([]Category, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, name, description FROM test_categories ORDER BY name ASC`)
	if err != nil {
		return nil, fmt.Errorf("listing test categories: %w", err)
	}
	defer rows.Close()

	var cats []Category
	for rows.Next() {
		var c Category
		if err := rows.Scan(&c.ID, &c.Name, &c.Description); err != nil {
			return nil, fmt.Errorf("scanning test category: %w", err)
		}
		cats = append(cats, c)
	}
	return cats, rows.Err()
}

// CreateCategory inserts a new test category.
func (s *Store) CreateCategory(ctx context.Context, name, description string, actor *auth.SessionUser) (Category, error) {
	if !CanManageLibrary(actor) {
		return Category{}, ErrForbidden
	}

	var c Category
	err := s.pool.QueryRow(ctx,
		`INSERT INTO test_categories (name, description) VALUES ($1, $2) RETURNING id, name, description`,
		strings.TrimSpace(name), strings.TrimSpace(description),
	).Scan(&c.ID, &c.Name, &c.Description)
	if err != nil {
		if isUniqueViolation(err) {
			return Category{}, ErrDuplicateCat
		}
		return Category{}, fmt.Errorf("creating category: %w", err)
	}
	return c, nil
}

// Summary returns counts across all non-archived test cases.
func (s *Store) Summary(ctx context.Context) (SummaryStats, error) {
	const sql = `
		SELECT
			COUNT(*) FILTER (WHERE status <> 'Archived'),
			COUNT(*) FILTER (WHERE status = 'Approved'),
			COUNT(*) FILTER (WHERE status = 'In review'),
			COUNT(*) FILTER (WHERE status = 'Draft')
		FROM test_cases
	`
	var stats SummaryStats
	if err := s.pool.QueryRow(ctx, sql).Scan(&stats.Total, &stats.Approved, &stats.InReview, &stats.Draft); err != nil {
		return SummaryStats{}, fmt.Errorf("loading library summary: %w", err)
	}
	return stats, nil
}

// List returns paginated, filtered, and sorted test cases joined with their current version.
func (s *Store) List(ctx context.Context, f ListFilter) (ListResult, error) {
	page := f.Page
	if page < 1 {
		page = 1
	}
	pageSize := f.PageSize
	if pageSize < 1 || pageSize > 100 {
		pageSize = 10
	}

	orderClause := "tc.updated_at DESC, tc.id DESC"
	switch f.SortBy {
	case "name":
		orderClause = "LOWER(v.title) ASC, tc.id ASC"
	case "priority":
		orderClause = "CASE tc.priority WHEN 'Critical' THEN 1 WHEN 'High' THEN 2 WHEN 'Medium' THEN 3 ELSE 4 END ASC, tc.updated_at DESC"
	}

	q := strings.TrimSpace(f.Query)
	pri := strings.TrimSpace(f.Priority)
	st := strings.TrimSpace(f.Status)

	const countSQL = `
		SELECT COUNT(*)
		FROM test_cases tc
		JOIN test_case_versions v ON v.test_case_id = tc.id AND v.version_number = tc.current_version_number
		WHERE ($1 = '' OR LOWER(tc.code) LIKE '%' || LOWER($1) || '%'
		             OR LOWER(v.title) LIKE '%' || LOWER($1) || '%'
		             OR LOWER(tc.module) LIKE '%' || LOWER($1) || '%')
		  AND ($2 = 0 OR tc.category_id = $2)
		  AND ($3 = '' OR tc.priority = $3)
		  AND ($4 = '' OR tc.status = $4)
	`
	var total int
	if err := s.pool.QueryRow(ctx, countSQL, q, f.CategoryID, pri, st).Scan(&total); err != nil {
		return ListResult{}, fmt.Errorf("counting test cases: %w", err)
	}

	totalPages := (total + pageSize - 1) / pageSize
	if totalPages < 1 {
		totalPages = 1
	}
	if page > totalPages {
		page = totalPages
	}
	offset := (page - 1) * pageSize

	listSQL := fmt.Sprintf(`
		SELECT tc.id, tc.code, tc.category_id, cat.name, tc.module, tc.priority, tc.status,
		       tc.current_version_number, v.title, v.description, v.preconditions, v.test_inputs,
		       v.steps, v.expected_result, tc.created_by, cu.full_name,
		       COALESCE(tc.updated_by, tc.created_by), COALESCE(uu.full_name, cu.full_name),
		       tc.created_at, tc.updated_at
		FROM test_cases tc
		JOIN test_categories cat ON cat.id = tc.category_id
		JOIN test_case_versions v ON v.test_case_id = tc.id AND v.version_number = tc.current_version_number
		JOIN users cu ON cu.id = tc.created_by
		LEFT JOIN users uu ON uu.id = tc.updated_by
		WHERE ($1 = '' OR LOWER(tc.code) LIKE '%%' || LOWER($1) || '%%'
		             OR LOWER(v.title) LIKE '%%' || LOWER($1) || '%%'
		             OR LOWER(tc.module) LIKE '%%' || LOWER($1) || '%%')
		  AND ($2 = 0 OR tc.category_id = $2)
		  AND ($3 = '' OR tc.priority = $3)
		  AND ($4 = '' OR tc.status = $4)
		ORDER BY %s
		LIMIT $5 OFFSET $6
	`, orderClause)

	rows, err := s.pool.Query(ctx, listSQL, q, f.CategoryID, pri, st, pageSize, offset)
	if err != nil {
		return ListResult{}, fmt.Errorf("listing test cases: %w", err)
	}
	defer rows.Close()

	var items []TestCase
	for rows.Next() {
		tc, err := scanTestCase(rows)
		if err != nil {
			return ListResult{}, err
		}
		items = append(items, tc)
	}
	if err := rows.Err(); err != nil {
		return ListResult{}, err
	}

	return ListResult{
		Items:      items,
		TotalCount: total,
		Page:       page,
		PageSize:   pageSize,
		TotalPages: totalPages,
	}, nil
}

// GetByID loads a test case, its full immutable version history, and the selected version.
func (s *Store) GetByID(ctx context.Context, id int64, versionNum int) (TestCase, []Version, Version, error) {
	const tcSQL = `
		SELECT tc.id, tc.code, tc.category_id, cat.name, tc.module, tc.priority, tc.status,
		       tc.current_version_number, v.title, v.description, v.preconditions, v.test_inputs,
		       v.steps, v.expected_result, tc.created_by, cu.full_name,
		       COALESCE(tc.updated_by, tc.created_by), COALESCE(uu.full_name, cu.full_name),
		       tc.created_at, tc.updated_at
		FROM test_cases tc
		JOIN test_categories cat ON cat.id = tc.category_id
		JOIN test_case_versions v ON v.test_case_id = tc.id AND v.version_number = tc.current_version_number
		JOIN users cu ON cu.id = tc.created_by
		LEFT JOIN users uu ON uu.id = tc.updated_by
		WHERE tc.id = $1
	`
	tc, err := scanTestCase(s.pool.QueryRow(ctx, tcSQL, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return TestCase{}, nil, Version{}, ErrTestCaseNotFound
		}
		return TestCase{}, nil, Version{}, fmt.Errorf("fetching test case %d: %w", id, err)
	}

	const verSQL = `
		SELECT v.id, v.test_case_id, v.version_number, v.title, v.description,
		       v.preconditions, v.test_inputs, v.steps, v.expected_result,
		       v.created_by, u.full_name, v.created_at
		FROM test_case_versions v
		JOIN users u ON u.id = v.created_by
		WHERE v.test_case_id = $1
		ORDER BY v.version_number DESC
	`
	vRows, err := s.pool.Query(ctx, verSQL, id)
	if err != nil {
		return TestCase{}, nil, Version{}, fmt.Errorf("fetching versions for test case %d: %w", id, err)
	}
	defer vRows.Close()

	var versions []Version
	var selected Version
	foundSelected := false
	targetVer := versionNum
	if targetVer <= 0 {
		targetVer = tc.CurrentVersionNumber
	}

	for vRows.Next() {
		var v Version
		var stepsRaw []byte
		if err := vRows.Scan(
			&v.ID, &v.TestCaseID, &v.VersionNumber, &v.Title, &v.Description,
			&v.Preconditions, &v.TestInputs, &stepsRaw, &v.ExpectedResult,
			&v.CreatedBy, &v.CreatedByName, &v.CreatedAt,
		); err != nil {
			return TestCase{}, nil, Version{}, fmt.Errorf("scanning test case version: %w", err)
		}
		_ = json.Unmarshal(stepsRaw, &v.Steps)
		versions = append(versions, v)
		if v.VersionNumber == targetVer {
			selected = v
			foundSelected = true
		}
	}
	if err := vRows.Err(); err != nil {
		return TestCase{}, nil, Version{}, err
	}
	if !foundSelected {
		return TestCase{}, nil, Version{}, ErrVersionNotFound
	}

	return tc, versions, selected, nil
}

// Create inserts a new reusable test case and its initial v1 snapshot in a single transaction.
func (s *Store) Create(ctx context.Context, input CreateInput, actor *auth.SessionUser) (TestCase, error) {
	if !CanManageLibrary(actor) {
		return TestCase{}, ErrForbidden
	}
	if !IsValidPriority(input.Priority) {
		return TestCase{}, ErrInvalidPriority
	}
	status := strings.TrimSpace(input.Status)
	if status == "" {
		status = "Draft"
	}
	if !IsValidStatus(status) {
		return TestCase{}, ErrInvalidStatus
	}

	stepsJSON, err := json.Marshal(input.Steps)
	if err != nil {
		return TestCase{}, fmt.Errorf("encoding steps: %w", err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return TestCase{}, fmt.Errorf("starting transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	code := strings.TrimSpace(strings.ToUpper(input.Code))
	if code == "" {
		var nextNum int64
		if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(id), 0) + 2048 FROM test_cases`).Scan(&nextNum); err != nil {
			return TestCase{}, fmt.Errorf("generating test case code: %w", err)
		}
		code = fmt.Sprintf("TC-%d", nextNum)
	}

	var tcID int64
	err = tx.QueryRow(ctx, `
		INSERT INTO test_cases (code, category_id, module, priority, status, current_version_number, created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, 1, $6, $6)
		RETURNING id
	`, code, input.CategoryID, strings.TrimSpace(input.Module), input.Priority, status, actor.ID).Scan(&tcID)
	if err != nil {
		if isUniqueViolation(err) {
			return TestCase{}, ErrDuplicateCode
		}
		return TestCase{}, fmt.Errorf("inserting test case: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		INSERT INTO test_case_versions (test_case_id, version_number, title, description, preconditions, test_inputs, steps, expected_result, created_by)
		VALUES ($1, 1, $2, $3, $4, $5, $6, $7, $8)
	`, tcID, strings.TrimSpace(input.Title), strings.TrimSpace(input.Description),
		strings.TrimSpace(input.Preconditions), strings.TrimSpace(input.TestInputs),
		stepsJSON, strings.TrimSpace(input.ExpectedResult), actor.ID,
	); err != nil {
		return TestCase{}, fmt.Errorf("inserting test case v1: %w", err)
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO audit_logs (actor_id, entity_type, entity_id, action, summary) VALUES ($1, 'test_case', $2, 'created', $3)`,
		actor.ID, tcID, fmt.Sprintf("Created test case %s · %s (v1)", code, strings.TrimSpace(input.Title)),
	); err != nil {
		return TestCase{}, fmt.Errorf("recording test case audit log: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return TestCase{}, fmt.Errorf("committing test case creation: %w", err)
	}

	created, _, _, err := s.GetByID(ctx, tcID, 0)
	return created, err
}

// Update creates a new immutable version in test_case_versions and advances test_cases.current_version_number.
// Existing version rows referenced by testing instances or executions are never modified.
func (s *Store) Update(ctx context.Context, id int64, input UpdateInput, actor *auth.SessionUser) (TestCase, error) {
	if !CanManageLibrary(actor) {
		return TestCase{}, ErrForbidden
	}
	if !IsValidPriority(input.Priority) {
		return TestCase{}, ErrInvalidPriority
	}
	if !IsValidStatus(input.Status) {
		return TestCase{}, ErrInvalidStatus
	}

	stepsJSON, err := json.Marshal(input.Steps)
	if err != nil {
		return TestCase{}, fmt.Errorf("encoding steps: %w", err)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return TestCase{}, fmt.Errorf("starting transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var code string
	var currentVer int
	err = tx.QueryRow(ctx, `SELECT code, current_version_number FROM test_cases WHERE id = $1 FOR UPDATE`, id).
		Scan(&code, &currentVer)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return TestCase{}, ErrTestCaseNotFound
		}
		return TestCase{}, fmt.Errorf("locking test case %d: %w", id, err)
	}

	previousCode := code
	if updatedCode := strings.TrimSpace(strings.ToUpper(input.Code)); updatedCode != "" {
		code = updatedCode
	}

	nextVer := currentVer + 1
	if _, err := tx.Exec(ctx, `
		INSERT INTO test_case_versions (test_case_id, version_number, title, description, preconditions, test_inputs, steps, expected_result, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
	`, id, nextVer, strings.TrimSpace(input.Title), strings.TrimSpace(input.Description),
		strings.TrimSpace(input.Preconditions), strings.TrimSpace(input.TestInputs),
		stepsJSON, strings.TrimSpace(input.ExpectedResult), actor.ID,
	); err != nil {
		return TestCase{}, fmt.Errorf("inserting test case v%d: %w", nextVer, err)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE test_cases
		SET code = $1, category_id = $2, module = $3, priority = $4, status = $5,
		    current_version_number = $6, updated_by = $7, updated_at = NOW()
		WHERE id = $8
	`, code, input.CategoryID, strings.TrimSpace(input.Module), input.Priority, input.Status, nextVer, actor.ID, id); err != nil {
		if isUniqueViolation(err) {
			return TestCase{}, ErrDuplicateCode
		}
		return TestCase{}, fmt.Errorf("updating test case %d: %w", id, err)
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO audit_logs (actor_id, entity_type, entity_id, action, summary) VALUES ($1, 'test_case', $2, 'revised', $3)`,
		actor.ID, id, fmt.Sprintf("Revised %s to %s v%d (%s)", previousCode, code, nextVer, input.Status),
	); err != nil {
		return TestCase{}, fmt.Errorf("recording test case revision audit log: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return TestCase{}, fmt.Errorf("committing test case update: %w", err)
	}

	updated, _, _, err := s.GetByID(ctx, id, 0)
	return updated, err
}

// Archive sets a test case's status to Archived while preserving all historical versions.
func (s *Store) Archive(ctx context.Context, id int64, actor *auth.SessionUser) (TestCase, error) {
	if !CanManageLibrary(actor) {
		return TestCase{}, ErrForbidden
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return TestCase{}, fmt.Errorf("starting transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var code string
	err = tx.QueryRow(ctx,
		`UPDATE test_cases SET status = 'Archived', updated_by = $1, updated_at = NOW() WHERE id = $2 RETURNING code`,
		actor.ID, id,
	).Scan(&code)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return TestCase{}, ErrTestCaseNotFound
		}
		return TestCase{}, fmt.Errorf("archiving test case %d: %w", id, err)
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO audit_logs (actor_id, entity_type, entity_id, action, summary) VALUES ($1, 'test_case', $2, 'archived', $3)`,
		actor.ID, id, fmt.Sprintf("Archived test case %s", code),
	); err != nil {
		return TestCase{}, fmt.Errorf("recording test case archive audit log: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return TestCase{}, fmt.Errorf("committing test case archive: %w", err)
	}

	archived, _, _, err := s.GetByID(ctx, id, 0)
	return archived, err
}

type rowScanner interface {
	Scan(dest ...any) error
}

func scanTestCase(r rowScanner) (TestCase, error) {
	var tc TestCase
	var stepsRaw []byte
	err := r.Scan(
		&tc.ID, &tc.Code, &tc.CategoryID, &tc.CategoryName, &tc.Module, &tc.Priority, &tc.Status,
		&tc.CurrentVersionNumber, &tc.Title, &tc.Description, &tc.Preconditions, &tc.TestInputs,
		&stepsRaw, &tc.ExpectedResult, &tc.CreatedBy, &tc.CreatedByName,
		&tc.UpdatedBy, &tc.UpdatedByName, &tc.CreatedAt, &tc.UpdatedAt,
	)
	if err != nil {
		return TestCase{}, err
	}
	_ = json.Unmarshal(stepsRaw, &tc.Steps)
	return tc, nil
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
