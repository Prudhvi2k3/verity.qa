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
	ProjectID            *int64
	ProjectCode          string
	ProjectName          string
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
	Query           string
	CategoryID      int64
	Priority        string
	Status          string
	SortBy          string
	Page            int
	PageSize        int
	ProjectID       int64
	VisibleToUserID int64
	VisibleIsAdmin  bool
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
	Code            string
	ProjectID       *int64
	OriginProjectID *int64
	Title           string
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
	ProjectID      *int64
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

// ProjectOption represents a project available for private test case scoping.
type ProjectOption struct {
	ID   int64
	Code string
	Name string
}

// Repository defines test case library persistence operations.
type Repository interface {
	ListCategories(ctx context.Context) ([]Category, error)
	CreateCategory(ctx context.Context, name, description string, actor *auth.SessionUser) (Category, error)
	DeleteCategory(ctx context.Context, categoryID, migrateToCategoryID int64, actor *auth.SessionUser) error
	ListVisibleProjects(ctx context.Context, actor *auth.SessionUser) ([]ProjectOption, error)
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

// ListVisibleProjects returns active projects visible to actor for scoping private test cases.
func (s *Store) ListVisibleProjects(ctx context.Context, actor *auth.SessionUser) ([]ProjectOption, error) {
	isAdmin := actor != nil && actor.Role == "admin"
	var actorID int64
	if actor != nil {
		actorID = actor.ID
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, code, name
		FROM projects p
		WHERE status <> 'Archived'
		  AND ($1::boolean = TRUE OR p.owner_id = $2 OR EXISTS (
		      SELECT 1 FROM project_members pm WHERE pm.project_id = p.id AND pm.user_id = $2
		  ))
		ORDER BY code ASC
	`, isAdmin, actorID)
	if err != nil {
		return nil, fmt.Errorf("listing visible projects: %w", err)
	}
	defer rows.Close()

	var out []ProjectOption
	for rows.Next() {
		var p ProjectOption
		if err := rows.Scan(&p.ID, &p.Code, &p.Name); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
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

// DeleteCategory deletes a category, optionally migrating its test cases to another category first.
func (s *Store) DeleteCategory(ctx context.Context, categoryID, migrateToCategoryID int64, actor *auth.SessionUser) error {
	if !CanManageLibrary(actor) {
		return ErrForbidden
	}
	if migrateToCategoryID == categoryID {
		return errors.New("target migration category must be different from the deleted category")
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("starting transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if migrateToCategoryID > 0 {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM test_categories WHERE id = $1)`, migrateToCategoryID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return errors.New("target migration category not found")
		}
		if _, err := tx.Exec(ctx,
			`UPDATE test_cases SET category_id = $1, updated_at = NOW() WHERE category_id = $2`,
			migrateToCategoryID, categoryID,
		); err != nil {
			return fmt.Errorf("migrating test cases: %w", err)
		}
	} else {
		var count int
		if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM test_cases WHERE category_id = $1`, categoryID).Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			return fmt.Errorf("category has %d test case(s); select a target category to migrate them before deleting", count)
		}
	}

	var name string
	if err := tx.QueryRow(ctx, `DELETE FROM test_categories WHERE id = $1 RETURNING name`, categoryID).Scan(&name); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return errors.New("category not found")
		}
		return fmt.Errorf("deleting category: %w", err)
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO audit_logs (actor_id, entity_type, entity_id, action, summary) VALUES ($1, 'category', $2, 'deleted', $3)`,
		actor.ID, categoryID, fmt.Sprintf("Deleted category %s (migrated_to=%d)", name, migrateToCategoryID),
	); err != nil {
		return fmt.Errorf("recording category deletion audit log: %w", err)
	}

	return tx.Commit(ctx)
}

// Summary returns counts across all non-archived public library test cases.
func (s *Store) Summary(ctx context.Context) (SummaryStats, error) {
	const sql = `
		SELECT
			COUNT(*) FILTER (WHERE status <> 'Archived'),
			COUNT(*) FILTER (WHERE status = 'Approved'),
			COUNT(*) FILTER (WHERE status = 'In review'),
			COUNT(*) FILTER (WHERE status = 'Draft')
		FROM test_cases
		WHERE project_id IS NULL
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
		  AND (
		      ($5::bigint = 0 AND tc.project_id IS NULL)
		      OR ($5::bigint > 0 AND (tc.project_id IS NULL OR tc.project_id = $5::bigint))
		  )
	`
	var total int
	if err := s.pool.QueryRow(ctx, countSQL, q, f.CategoryID, pri, st, f.ProjectID).Scan(&total); err != nil {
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
		SELECT tc.id, tc.code, tc.project_id, COALESCE(p.code, ''), COALESCE(p.name, ''),
		       tc.category_id, cat.name, tc.module, tc.priority, tc.status,
		       tc.current_version_number, v.title, v.description, v.preconditions, v.test_inputs,
		       v.steps, v.expected_result, tc.created_by, cu.full_name,
		       COALESCE(tc.updated_by, tc.created_by), COALESCE(uu.full_name, cu.full_name),
		       tc.created_at, tc.updated_at
		FROM test_cases tc
		LEFT JOIN projects p ON p.id = tc.project_id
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
		  AND (
		      ($5::bigint = 0 AND tc.project_id IS NULL)
		      OR ($5::bigint > 0 AND (tc.project_id IS NULL OR tc.project_id = $5::bigint))
		  )
		ORDER BY %s
		LIMIT $6 OFFSET $7
	`, orderClause)

	rows, err := s.pool.Query(ctx, listSQL, q, f.CategoryID, pri, st, f.ProjectID, pageSize, offset)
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
		SELECT tc.id, tc.code, tc.project_id, COALESCE(p.code, ''), COALESCE(p.name, ''),
		       tc.category_id, cat.name, tc.module, tc.priority, tc.status,
		       tc.current_version_number, v.title, v.description, v.preconditions, v.test_inputs,
		       v.steps, v.expected_result, tc.created_by, cu.full_name,
		       COALESCE(tc.updated_by, tc.created_by), COALESCE(uu.full_name, cu.full_name),
		       tc.created_at, tc.updated_at
		FROM test_cases tc
		LEFT JOIN projects p ON p.id = tc.project_id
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
		INSERT INTO test_cases (code, project_id, origin_project_id, category_id, module, priority, status, current_version_number, created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 1, $8, $8)
		RETURNING id
	`, code, input.ProjectID, input.OriginProjectID, input.CategoryID, strings.TrimSpace(input.Module), input.Priority, status, actor.ID).Scan(&tcID)
	if err != nil {
		if isUniqueViolation(err) {
			return TestCase{}, ErrDuplicateCode
		}
		return TestCase{}, fmt.Errorf("inserting test case: %w", err)
	}

	if input.ProjectID != nil && *input.ProjectID > 0 {
		if _, err := tx.Exec(ctx,
			`INSERT INTO project_test_cases (project_id, test_case_id, added_by) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`,
			*input.ProjectID, tcID, actor.ID,
		); err != nil {
			return TestCase{}, fmt.Errorf("assigning private test case to project: %w", err)
		}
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

	if err := autoLinkTestCaseTx(ctx, tx, tcID, input.ProjectID, input.Module, input.Title, input.Description, input.TestInputs); err != nil {
		return TestCase{}, fmt.Errorf("auto-linking traceability: %w", err)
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
	var existingProjectID *int64
	err = tx.QueryRow(ctx, `SELECT code, current_version_number, project_id FROM test_cases WHERE id = $1 FOR UPDATE`, id).
		Scan(&code, &currentVer, &existingProjectID)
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
	targetProjectID := existingProjectID
	if input.ProjectID != nil {
		if *input.ProjectID <= 0 {
			targetProjectID = nil
		} else {
			targetProjectID = input.ProjectID
		}
	}

	nextVer := currentVer + 1
	var newVerID int64
	if err := tx.QueryRow(ctx, `
		INSERT INTO test_case_versions (test_case_id, version_number, title, description, preconditions, test_inputs, steps, expected_result, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING id
	`, id, nextVer, strings.TrimSpace(input.Title), strings.TrimSpace(input.Description),
		strings.TrimSpace(input.Preconditions), strings.TrimSpace(input.TestInputs),
		stepsJSON, strings.TrimSpace(input.ExpectedResult), actor.ID,
	).Scan(&newVerID); err != nil {
		return TestCase{}, fmt.Errorf("inserting test case v%d: %w", nextVer, err)
	}

	if _, err := tx.Exec(ctx, `
		UPDATE test_cases
		SET code = $1, project_id = $2, category_id = $3, module = $4, priority = $5, status = $6,
		    current_version_number = $7, updated_by = $8, updated_at = NOW()
		WHERE id = $9
	`, code, targetProjectID, input.CategoryID, strings.TrimSpace(input.Module), input.Priority, input.Status, nextVer, actor.ID, id); err != nil {
		if isUniqueViolation(err) {
			return TestCase{}, ErrDuplicateCode
		}
		return TestCase{}, fmt.Errorf("updating test case %d: %w", id, err)
	}

	// Sync any Not-run assignments in active (non-Completed) testing instances to the new revision.
	if _, err := tx.Exec(ctx, `
		UPDATE test_instance_cases tic
		SET test_case_version_id = $1
		FROM testing_instances ti
		WHERE tic.testing_instance_id = ti.id
		  AND tic.test_case_id = $2
		  AND ti.status <> 'Completed'
		  AND NOT EXISTS (
		      SELECT 1 FROM test_executions te WHERE te.test_instance_case_id = tic.id
		  )
	`, newVerID, id); err != nil {
		return TestCase{}, fmt.Errorf("syncing not-run instance cases: %w", err)
	}

	if err := autoLinkTestCaseTx(ctx, tx, id, targetProjectID, input.Module, input.Title, input.Description, input.TestInputs); err != nil {
		return TestCase{}, fmt.Errorf("auto-linking traceability: %w", err)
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
		&tc.ID, &tc.Code, &tc.ProjectID, &tc.ProjectCode, &tc.ProjectName,
		&tc.CategoryID, &tc.CategoryName, &tc.Module, &tc.Priority, &tc.Status,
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

func autoLinkTestCaseTx(ctx context.Context, tx pgx.Tx, tcID int64, projectID *int64, module, title, description, testInputs string) error {
	var pid int64
	if projectID != nil {
		pid = *projectID
	}
	_, err := tx.Exec(ctx, `
		INSERT INTO requirement_test_cases (requirement_id, test_case_id)
		SELECT r.id, $1
		FROM requirements r
		LEFT JOIN project_test_cases ptc ON ptc.project_id = r.project_id AND ptc.test_case_id = $1
		WHERE (ptc.test_case_id IS NOT NULL OR ($2::bigint > 0 AND r.project_id = $2::bigint))
		  AND (
		      (NULLIF(TRIM($3), '') IS NOT NULL AND (r.title ILIKE '%' || TRIM($3) || '%' OR r.description ILIKE '%' || TRIM($3) || '%'))
		      OR $4 ILIKE '%' || r.code || '%'
		      OR $5 ILIKE '%' || r.code || '%'
		      OR $6 ILIKE '%' || r.code || '%'
		  )
		ON CONFLICT (requirement_id, test_case_id) DO NOTHING
	`, tcID, pid, strings.TrimSpace(module), title, description, testInputs)
	return err
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}
