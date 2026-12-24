package traceability

import (
	"context"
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
	ErrReqNotFound   = errors.New("requirement not found")
	ErrForbidden     = errors.New("you do not have permission to access or modify this requirement")
	ErrDuplicateCode = errors.New("a requirement with this code already exists in the project")
	ErrInvalidInput  = errors.New("invalid requirement input")
)

var (
	ValidPriorities = []string{"Critical", "High", "Medium", "Low"}
	ValidStatuses   = []string{"Draft", "Active", "Deprecated"}
)

// Requirement represents a product requirement and its computed test coverage.
type Requirement struct {
	ID            int64
	ProjectID     int64
	ProjectCode   string
	ProjectName   string
	Code          string
	Title         string
	Description   string
	Priority      string
	Status        string
	LinkedCount   int
	CoverageLabel string // Covered, Uncovered
	LatestStatus  string // Passed, Failed, Blocked, In progress, Not run, Not applicable
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// LinkedTestCase represents a reusable test case mapped to a requirement and its latest execution status.
type LinkedTestCase struct {
	TestCaseID    int64
	Code          string
	Title         string
	Priority      string
	VersionNumber int
	LatestExec    string
	OpenDefects   int
}

// Summary holds portfolio/filtered requirement coverage metrics.
type Summary struct {
	Total       int
	Covered     int
	Uncovered   int
	CoveragePct int
}

// Filter holds search and filter parameters for /traceability.
type Filter struct {
	Query     string
	ProjectID int64
	Status    string
	Coverage  string // covered, uncovered
}

// CreateInput holds fields for creating a requirement.
type CreateInput struct {
	ProjectID   int64
	Code        string
	Title       string
	Description string
	Priority    string
	Status      string
	TestCaseIDs []int64
}

// UpdateInput holds fields for updating a requirement.
type UpdateInput struct {
	Title       string
	Description string
	Priority    string
	Status      string
}

// Repository defines traceability persistence operations.
type Repository interface {
	List(ctx context.Context, actor *auth.SessionUser, f Filter) ([]Requirement, Summary, error)
	GetDetail(ctx context.Context, id int64, actor *auth.SessionUser) (Requirement, []LinkedTestCase, string, error)
	Create(ctx context.Context, in CreateInput, actor *auth.SessionUser) (Requirement, error)
	Update(ctx context.Context, id int64, in UpdateInput, actor *auth.SessionUser) (Requirement, error)
	LinkTestCases(ctx context.Context, reqID int64, testCaseIDs []int64, actor *auth.SessionUser) (int, error)
	UnlinkTestCase(ctx context.Context, reqID, testCaseID int64, actor *auth.SessionUser) error
	AutoLink(ctx context.Context, projectID int64, actor *auth.SessionUser) (int, error)
}

// Store implements Repository backed by PostgreSQL.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore creates a PostgreSQL-backed traceability store.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// CanManageRequirements reports whether actor/projectRole can create/edit/link requirements.
func CanManageRequirements(actor *auth.SessionUser, projectRole string) bool {
	if actor == nil {
		return false
	}
	if actor.Role == "admin" {
		return true
	}
	return projectRole == "project_owner" || projectRole == "qa_lead"
}

// List returns requirements visible to actor along with computed coverage summary.
func (s *Store) List(ctx context.Context, actor *auth.SessionUser, f Filter) ([]Requirement, Summary, error) {
	isAdmin := actor != nil && actor.Role == "admin"
	var actorID int64
	if actor != nil {
		actorID = actor.ID
	}

	const sql = `
		WITH latest_case_exec AS (
			SELECT DISTINCT ON (tic.test_case_id)
			       tic.test_case_id,
			       COALESCE(te.status, 'Not run') AS status
			FROM test_instance_cases tic
			JOIN testing_instances ti ON ti.id = tic.testing_instance_id
			LEFT JOIN test_executions te ON te.test_instance_case_id = tic.id
			ORDER BY tic.test_case_id, te.executed_at DESC NULLS LAST, te.id DESC NULLS LAST
		),
		req_stats AS (
			SELECT rtc.requirement_id,
			       COUNT(rtc.test_case_id) AS linked_count,
			       CASE
			           WHEN COUNT(rtc.test_case_id) = 0 THEN 'Not run'
			           WHEN BOOL_OR(lce.status = 'Failed') THEN 'Failed'
			           WHEN BOOL_OR(lce.status = 'Blocked') THEN 'Blocked'
			           WHEN BOOL_OR(lce.status = 'In progress') THEN 'In progress'
			           WHEN BOOL_AND(lce.status = 'Passed') FILTER (
			               WHERE COALESCE(lce.status, 'Not run') <> 'Not applicable'
			           ) AND COUNT(lce.test_case_id) FILTER (
			               WHERE COALESCE(lce.status, 'Not run') <> 'Not applicable'
			           ) > 0 THEN 'Passed'
			           ELSE 'Not run'
			       END AS latest_status
			FROM requirement_test_cases rtc
			LEFT JOIN latest_case_exec lce ON lce.test_case_id = rtc.test_case_id
			GROUP BY rtc.requirement_id
		)
		SELECT r.id, r.project_id, p.code, p.name, r.code, r.title, r.description,
		       r.priority, r.status, COALESCE(rs.linked_count, 0),
		       COALESCE(rs.latest_status, 'Not run'), r.created_at, r.updated_at
		FROM requirements r
		JOIN projects p ON p.id = r.project_id
		LEFT JOIN req_stats rs ON rs.requirement_id = r.id
		WHERE ($1 = TRUE OR p.owner_id = $2 OR EXISTS (
		          SELECT 1 FROM project_members pm WHERE pm.project_id = p.id AND pm.user_id = $2
		      ))
		  AND ($3 = '' OR LOWER(r.code) LIKE '%' || LOWER($3) || '%'
		               OR LOWER(r.title) LIKE '%' || LOWER($3) || '%'
		               OR LOWER(r.description) LIKE '%' || LOWER($3) || '%')
		  AND ($4 = 0 OR r.project_id = $4)
		  AND ($5 = '' OR r.status = $5)
		  AND ($6 = '' OR ($6 = 'covered' AND COALESCE(rs.linked_count, 0) > 0)
		               OR ($6 = 'uncovered' AND COALESCE(rs.linked_count, 0) = 0))
		ORDER BY r.project_id ASC, r.code ASC
	`

	rows, err := s.pool.Query(ctx, sql,
		isAdmin, actorID, strings.TrimSpace(f.Query), f.ProjectID, strings.TrimSpace(f.Status), strings.TrimSpace(f.Coverage),
	)
	if err != nil {
		return nil, Summary{}, fmt.Errorf("listing requirements: %w", err)
	}
	defer rows.Close()

	var list []Requirement
	var sum Summary
	for rows.Next() {
		var r Requirement
		if err := rows.Scan(
			&r.ID, &r.ProjectID, &r.ProjectCode, &r.ProjectName, &r.Code, &r.Title, &r.Description,
			&r.Priority, &r.Status, &r.LinkedCount, &r.LatestStatus, &r.CreatedAt, &r.UpdatedAt,
		); err != nil {
			return nil, Summary{}, err
		}
		if r.LinkedCount > 0 {
			r.CoverageLabel = "Covered"
			sum.Covered++
		} else {
			r.CoverageLabel = "Uncovered"
			sum.Uncovered++
		}
		sum.Total++
		list = append(list, r)
	}
	if sum.Total > 0 {
		sum.CoveragePct = (sum.Covered * 100) / sum.Total
	}
	return list, sum, rows.Err()
}

// GetDetail fetches a requirement, its linked test cases + latest executions, and actor's project role.
func (s *Store) GetDetail(ctx context.Context, id int64, actor *auth.SessionUser) (Requirement, []LinkedTestCase, string, error) {
	const reqSQL = `
		SELECT r.id, r.project_id, p.code, p.name, r.code, r.title, r.description,
		       r.priority, r.status, r.created_at, r.updated_at
		FROM requirements r
		JOIN projects p ON p.id = r.project_id
		WHERE r.id = $1
	`
	var req Requirement
	err := s.pool.QueryRow(ctx, reqSQL, id).Scan(
		&req.ID, &req.ProjectID, &req.ProjectCode, &req.ProjectName, &req.Code, &req.Title, &req.Description,
		&req.Priority, &req.Status, &req.CreatedAt, &req.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Requirement{}, nil, "", ErrReqNotFound
		}
		return Requirement{}, nil, "", err
	}

	role, err := s.resolveProjectRole(ctx, req.ProjectID, actor)
	if err != nil {
		return Requirement{}, nil, "", err
	}

	const linksSQL = `
		WITH latest_exec AS (
			SELECT DISTINCT ON (tic.test_case_id)
			       tic.test_case_id, COALESCE(te.status, 'Not run') AS status
			FROM test_instance_cases tic
			JOIN testing_instances ti ON ti.id = tic.testing_instance_id
			LEFT JOIN test_executions te ON te.test_instance_case_id = tic.id
			WHERE ti.project_id = $2
			ORDER BY tic.test_case_id, te.executed_at DESC NULLS LAST, te.id DESC NULLS LAST
		),
		case_defects AS (
			SELECT test_case_id, COUNT(*) FILTER (WHERE status <> 'Closed') AS open_cnt
			FROM defects
			WHERE project_id = $2 AND test_case_id IS NOT NULL
			GROUP BY test_case_id
		)
		SELECT tc.id, tc.code, v.title, tc.priority, tc.current_version_number,
		       COALESCE(le.status, 'Not run'), COALESCE(cd.open_cnt, 0)
		FROM requirement_test_cases rtc
		JOIN test_cases tc ON tc.id = rtc.test_case_id
		JOIN test_case_versions v ON v.test_case_id = tc.id AND v.version_number = tc.current_version_number
		LEFT JOIN latest_exec le ON le.test_case_id = tc.id
		LEFT JOIN case_defects cd ON cd.test_case_id = tc.id
		WHERE rtc.requirement_id = $1
		ORDER BY tc.code ASC
	`
	rows, err := s.pool.Query(ctx, linksSQL, id, req.ProjectID)
	if err != nil {
		return Requirement{}, nil, "", fmt.Errorf("loading linked test cases: %w", err)
	}
	defer rows.Close()

	var linked []LinkedTestCase
	for rows.Next() {
		var l LinkedTestCase
		if err := rows.Scan(&l.TestCaseID, &l.Code, &l.Title, &l.Priority, &l.VersionNumber, &l.LatestExec, &l.OpenDefects); err != nil {
			return Requirement{}, nil, "", err
		}
		linked = append(linked, l)
	}
	req.LinkedCount = len(linked)
	if req.LinkedCount > 0 {
		req.CoverageLabel = "Covered"
	} else {
		req.CoverageLabel = "Uncovered"
	}

	return req, linked, role, rows.Err()
}

// Create inserts a new requirement and optional test case links inside a transaction.
func (s *Store) Create(ctx context.Context, in CreateInput, actor *auth.SessionUser) (Requirement, error) {
	role, err := s.resolveProjectRole(ctx, in.ProjectID, actor)
	if err != nil {
		return Requirement{}, err
	}
	if !CanManageRequirements(actor, role) {
		return Requirement{}, ErrForbidden
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Requirement{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	code := strings.TrimSpace(strings.ToUpper(in.Code))
	if code == "" {
		var nextNum int64
		if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(id), 0) + 101 FROM requirements`).Scan(&nextNum); err != nil {
			return Requirement{}, err
		}
		code = fmt.Sprintf("REQ-%d", nextNum)
	}

	var id int64
	err = tx.QueryRow(ctx, `
		INSERT INTO requirements (project_id, code, title, description, priority, status, created_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING id
	`, in.ProjectID, code, strings.TrimSpace(in.Title), strings.TrimSpace(in.Description), in.Priority, in.Status, actor.ID).Scan(&id)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return Requirement{}, ErrDuplicateCode
		}
		return Requirement{}, fmt.Errorf("inserting requirement: %w", err)
	}

	for _, tcID := range in.TestCaseIDs {
		if tcID <= 0 {
			continue
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO requirement_test_cases (requirement_id, test_case_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
			id, tcID,
		); err != nil {
			return Requirement{}, err
		}
	}

	if err := autoLinkRequirementTx(ctx, tx, id, in.ProjectID, code, strings.TrimSpace(in.Title), strings.TrimSpace(in.Description)); err != nil {
		return Requirement{}, err
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO audit_logs (actor_id, project_id, entity_type, entity_id, action, summary)
		 VALUES ($1, $2, 'requirement', $3, 'created', $4)`,
		actor.ID, in.ProjectID, id, fmt.Sprintf("Created requirement %s · %s", code, strings.TrimSpace(in.Title)),
	); err != nil {
		return Requirement{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return Requirement{}, err
	}
	created, _, _, err := s.GetDetail(ctx, id, actor)
	return created, err
}

// Update edits requirement details.
func (s *Store) Update(ctx context.Context, id int64, in UpdateInput, actor *auth.SessionUser) (Requirement, error) {
	req, _, role, err := s.GetDetail(ctx, id, actor)
	if err != nil {
		return Requirement{}, err
	}
	if !CanManageRequirements(actor, role) {
		return Requirement{}, ErrForbidden
	}

	if _, err := s.pool.Exec(ctx, `
		UPDATE requirements
		SET title = $1, description = $2, priority = $3, status = $4, updated_at = NOW()
		WHERE id = $5
	`, strings.TrimSpace(in.Title), strings.TrimSpace(in.Description), in.Priority, in.Status, id); err != nil {
		return Requirement{}, err
	}

	_, _ = s.pool.Exec(ctx, `
		INSERT INTO requirement_test_cases (requirement_id, test_case_id)
		SELECT $1, tc.id
		FROM test_cases tc
		LEFT JOIN project_test_cases ptc ON ptc.project_id = $2 AND ptc.test_case_id = tc.id
		JOIN test_case_versions v ON v.test_case_id = tc.id AND v.version_number = tc.current_version_number
		WHERE tc.status <> 'Archived'
		  AND (ptc.test_case_id IS NOT NULL OR tc.project_id = $2)
		  AND (
		      (NULLIF(TRIM(tc.module), '') IS NOT NULL AND ($4 ILIKE '%' || TRIM(tc.module) || '%' OR $5 ILIKE '%' || TRIM(tc.module) || '%'))
		      OR v.title ILIKE '%' || $3 || '%'
		      OR v.description ILIKE '%' || $3 || '%'
		      OR v.test_inputs ILIKE '%' || $3 || '%'
		  )
		ON CONFLICT (requirement_id, test_case_id) DO NOTHING
	`, id, req.ProjectID, req.Code, strings.TrimSpace(in.Title), strings.TrimSpace(in.Description))

	_, _ = s.pool.Exec(ctx,
		`INSERT INTO audit_logs (actor_id, project_id, entity_type, entity_id, action, summary)
		 VALUES ($1, $2, 'requirement', $3, 'updated', $4)`,
		actor.ID, req.ProjectID, id, fmt.Sprintf("Updated requirement %s", req.Code),
	)

	updated, _, _, err := s.GetDetail(ctx, id, actor)
	return updated, err
}

// LinkTestCases links one or more reusable test cases to a requirement.
func (s *Store) LinkTestCases(ctx context.Context, reqID int64, testCaseIDs []int64, actor *auth.SessionUser) (int, error) {
	_, _, role, err := s.GetDetail(ctx, reqID, actor)
	if err != nil {
		return 0, err
	}
	if !CanManageRequirements(actor, role) {
		return 0, ErrForbidden
	}

	added := 0
	for _, tcID := range testCaseIDs {
		if tcID <= 0 {
			continue
		}
		tag, err := s.pool.Exec(ctx,
			`INSERT INTO requirement_test_cases (requirement_id, test_case_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
			reqID, tcID,
		)
		if err != nil {
			return 0, err
		}
		added += int(tag.RowsAffected())
	}
	return added, nil
}

// UnlinkTestCase removes a test case link from a requirement.
func (s *Store) UnlinkTestCase(ctx context.Context, reqID, testCaseID int64, actor *auth.SessionUser) error {
	_, _, role, err := s.GetDetail(ctx, reqID, actor)
	if err != nil {
		return err
	}
	if !CanManageRequirements(actor, role) {
		return ErrForbidden
	}

	_, err = s.pool.Exec(ctx,
		`DELETE FROM requirement_test_cases WHERE requirement_id = $1 AND test_case_id = $2`,
		reqID, testCaseID,
	)
	return err
}

// AutoLink automatically links project test cases to requirements matching by Module or REQ-XXX code.
func (s *Store) AutoLink(ctx context.Context, projectID int64, actor *auth.SessionUser) (int, error) {
	if actor == nil {
		return 0, ErrForbidden
	}
	if projectID > 0 {
		role, err := s.resolveProjectRole(ctx, projectID, actor)
		if err != nil {
			return 0, err
		}
		if !CanManageRequirements(actor, role) {
			return 0, ErrForbidden
		}
	} else if actor.Role != "admin" && actor.Role != "qa_lead" {
		return 0, ErrForbidden
	}

	isAdmin := actor.Role == "admin"
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO requirement_test_cases (requirement_id, test_case_id)
		SELECT r.id, tc.id
		FROM requirements r
		JOIN projects p ON p.id = r.project_id
		JOIN project_test_cases ptc ON ptc.project_id = r.project_id
		JOIN test_cases tc ON tc.id = ptc.test_case_id
		JOIN test_case_versions v ON v.test_case_id = tc.id AND v.version_number = tc.current_version_number
		WHERE tc.status <> 'Archived'
		  AND ($1::bigint = 0 OR r.project_id = $1::bigint)
		  AND ($2::boolean = TRUE OR p.owner_id = $3 OR EXISTS (
		      SELECT 1 FROM project_members pm
		      WHERE pm.project_id = p.id AND pm.user_id = $3 AND pm.project_role IN ('project_owner', 'qa_lead')
		  ))
		  AND (
		      (NULLIF(TRIM(tc.module), '') IS NOT NULL AND (r.title ILIKE '%' || TRIM(tc.module) || '%' OR r.description ILIKE '%' || TRIM(tc.module) || '%'))
		      OR v.title ILIKE '%' || r.code || '%'
		      OR v.description ILIKE '%' || r.code || '%'
		      OR v.test_inputs ILIKE '%' || r.code || '%'
		  )
		ON CONFLICT (requirement_id, test_case_id) DO NOTHING
	`, projectID, isAdmin, actor.ID)
	if err != nil {
		return 0, fmt.Errorf("auto-linking traceability: %w", err)
	}
	return int(tag.RowsAffected()), nil
}

func autoLinkRequirementTx(ctx context.Context, tx interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}, reqID, projectID int64, code, title, description string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO requirement_test_cases (requirement_id, test_case_id)
		SELECT $1, tc.id
		FROM test_cases tc
		LEFT JOIN project_test_cases ptc ON ptc.project_id = $2 AND ptc.test_case_id = tc.id
		JOIN test_case_versions v ON v.test_case_id = tc.id AND v.version_number = tc.current_version_number
		WHERE tc.status <> 'Archived'
		  AND (ptc.test_case_id IS NOT NULL OR tc.project_id = $2)
		  AND (
		      (NULLIF(TRIM(tc.module), '') IS NOT NULL AND ($4 ILIKE '%' || TRIM(tc.module) || '%' OR $5 ILIKE '%' || TRIM(tc.module) || '%'))
		      OR v.title ILIKE '%' || $3 || '%'
		      OR v.description ILIKE '%' || $3 || '%'
		      OR v.test_inputs ILIKE '%' || $3 || '%'
		  )
		ON CONFLICT (requirement_id, test_case_id) DO NOTHING
	`, reqID, projectID, code, title, description)
	return err
}

func (s *Store) resolveProjectRole(ctx context.Context, projectID int64, actor *auth.SessionUser) (string, error) {
	if actor == nil {
		return "", ErrForbidden
	}
	if actor.Role == "admin" {
		return "admin", nil
	}
	var ownerID int64
	err := s.pool.QueryRow(ctx, `SELECT owner_id FROM projects WHERE id = $1`, projectID).Scan(&ownerID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrReqNotFound
		}
		return "", err
	}
	if ownerID == actor.ID {
		return "project_owner", nil
	}
	var role string
	err = s.pool.QueryRow(ctx,
		`SELECT project_role FROM project_members WHERE project_id = $1 AND user_id = $2`,
		projectID, actor.ID,
	).Scan(&role)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return "", ErrForbidden
		}
		return "", err
	}
	return role, nil
}
