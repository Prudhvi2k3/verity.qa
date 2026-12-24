package releases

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
	ErrReleaseNotFound  = errors.New("release assessment not found")
	ErrForbidden        = errors.New("you do not have permission to access or modify this release")
	ErrDuplicateVersion = errors.New("this project already has a release with that version")
)

// DefectCounts holds unresolved defect counts by severity for a project.
type DefectCounts struct {
	Critical int
	High     int
	Medium   int
	Low      int
	Total    int
}

// AssociatedInstance summarizes a testing instance linked to a release.
type AssociatedInstance struct {
	ID            int64
	Name          string
	BuildVersion  string
	Environment   string
	Status        string
	TotalCases    int
	NotApplicable int
	Passed        int
	Failed        int
	Blocked       int
	InProgress    int
	NotRun        int
}

// Release represents a release assessment with dynamically computed readiness metrics.
type Release struct {
	ID            int64
	ProjectID     int64
	ProjectCode   string
	ProjectName   string
	Version       string
	Title         string
	Description   string
	TargetDate    *time.Time
	TotalCases    int
	NotApplicable int
	Passed        int
	Failed        int
	Blocked       int
	InProgress    int
	NotRun        int
	CompletionPct int
	Defects       DefectCounts
	Readiness     string // Ready, Blocked, In progress
	Blockers      []string
	InstanceCount int
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// CreateInput holds fields for creating a release assessment.
type CreateInput struct {
	ProjectID   int64
	Version     string
	Title       string
	Description string
	TargetDate  *time.Time
	InstanceIDs []int64
}

// UpdateInput holds fields for editing a release assessment.
type UpdateInput struct {
	Version     string
	Title       string
	Description string
	TargetDate  *time.Time
	InstanceIDs []int64
}

// Repository defines release assessment persistence operations.
type Repository interface {
	List(ctx context.Context, actor *auth.SessionUser, projectID int64) ([]Release, error)
	GetDetail(ctx context.Context, id int64, actor *auth.SessionUser) (Release, []AssociatedInstance, string, error)
	Create(ctx context.Context, in CreateInput, actor *auth.SessionUser) (Release, error)
	Update(ctx context.Context, id int64, in UpdateInput, actor *auth.SessionUser) (Release, error)
}

// Store implements Repository backed by PostgreSQL.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore creates a PostgreSQL-backed releases store.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// CanManageRelease reports whether actor/projectRole can create or edit release assessments.
func CanManageRelease(actor *auth.SessionUser, projectRole string) bool {
	if actor == nil {
		return false
	}
	if actor.Role == "admin" {
		return true
	}
	return projectRole == "project_owner" || projectRole == "qa_lead"
}

// EvaluateReadiness computes release readiness and explicit blockers from real execution and defect counts.
func EvaluateReadiness(r *Release) {
	if r.TotalCases > 0 {
		completed := r.Passed + r.Failed + r.Blocked
		r.CompletionPct = (completed * 100) / r.TotalCases
	} else if r.NotApplicable > 0 {
		r.CompletionPct = 100
	}

	var blockers []string
	if r.InstanceCount == 0 {
		blockers = append(blockers, "No testing instances are associated with this release.")
	} else if r.TotalCases == 0 && r.NotApplicable == 0 {
		blockers = append(blockers, "Associated testing instances have 0 assigned test cases.")
	}
	if r.Failed > 0 {
		blockers = append(blockers, fmt.Sprintf("%d failed test case(s) remain unresolved.", r.Failed))
	}
	if r.Blocked > 0 {
		blockers = append(blockers, fmt.Sprintf("%d blocked test case(s) cannot complete.", r.Blocked))
	}
	if r.Defects.Critical > 0 {
		blockers = append(blockers, fmt.Sprintf("%d unresolved Critical defect(s) in project.", r.Defects.Critical))
	}
	if r.Defects.High > 0 {
		blockers = append(blockers, fmt.Sprintf("%d unresolved High defect(s) in project.", r.Defects.High))
	}

	r.Blockers = blockers
	switch {
	case len(blockers) > 0:
		r.Readiness = "Blocked"
	case r.NotRun > 0 || r.InProgress > 0 || r.CompletionPct < 100:
		r.Readiness = "In progress"
	default:
		r.Readiness = "Ready"
	}
}

// List returns release assessments visible to actor with dynamically computed readiness.
func (s *Store) List(ctx context.Context, actor *auth.SessionUser, projectID int64) ([]Release, error) {
	isAdmin := actor != nil && actor.Role == "admin"
	var actorID int64
	if actor != nil {
		actorID = actor.ID
	}

	const sql = `
		WITH latest_exec AS (
			SELECT DISTINCT ON (te.test_instance_case_id)
			       te.test_instance_case_id, te.status
			FROM test_executions te
			ORDER BY te.test_instance_case_id, te.executed_at DESC, te.id DESC
		),
		rel_exec AS (
			SELECT rti.release_id,
			       COUNT(DISTINCT rti.testing_instance_id) AS instance_count,
			       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') <> 'Not applicable') AS total_cases,
			       COUNT(tic.id) FILTER (WHERE le.status = 'Not applicable') AS not_applicable,
			       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') = 'Passed') AS passed,
			       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') = 'Failed') AS failed,
			       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') = 'Blocked') AS blocked,
			       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') = 'In progress') AS in_prog,
			       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') = 'Not run') AS not_run
			FROM release_testing_instances rti
			LEFT JOIN test_instance_cases tic ON tic.testing_instance_id = rti.testing_instance_id
			LEFT JOIN latest_exec le ON le.test_instance_case_id = tic.id
			GROUP BY rti.release_id
		),
		proj_defects AS (
			SELECT project_id,
			       COUNT(*) FILTER (WHERE status <> 'Closed' AND severity = 'Critical') AS crit,
			       COUNT(*) FILTER (WHERE status <> 'Closed' AND severity = 'High') AS high,
			       COUNT(*) FILTER (WHERE status <> 'Closed' AND severity = 'Medium') AS med,
			       COUNT(*) FILTER (WHERE status <> 'Closed' AND severity = 'Low') AS low,
			       COUNT(*) FILTER (WHERE status <> 'Closed') AS total_open
			FROM defects
			GROUP BY project_id
		)
		SELECT rel.id, rel.project_id, p.code, p.name, rel.version, rel.title, rel.description, rel.target_date,
		       COALESCE(re.instance_count, 0),
		       COALESCE(re.total_cases, 0), COALESCE(re.not_applicable, 0), COALESCE(re.passed, 0), COALESCE(re.failed, 0),
		       COALESCE(re.blocked, 0), COALESCE(re.in_prog, 0), COALESCE(re.not_run, 0),
		       COALESCE(pd.crit, 0), COALESCE(pd.high, 0), COALESCE(pd.med, 0), COALESCE(pd.low, 0), COALESCE(pd.total_open, 0),
		       rel.created_at, rel.updated_at
		FROM releases rel
		JOIN projects p ON p.id = rel.project_id
		LEFT JOIN rel_exec re ON re.release_id = rel.id
		LEFT JOIN proj_defects pd ON pd.project_id = rel.project_id
		WHERE ($1 = TRUE OR p.owner_id = $2 OR EXISTS (
		          SELECT 1 FROM project_members pm WHERE pm.project_id = p.id AND pm.user_id = $2
		      ))
		  AND ($3 = 0 OR rel.project_id = $3)
		ORDER BY rel.target_date ASC NULLS LAST, rel.updated_at DESC
	`

	rows, err := s.pool.Query(ctx, sql, isAdmin, actorID, projectID)
	if err != nil {
		return nil, fmt.Errorf("listing releases: %w", err)
	}
	defer rows.Close()

	var list []Release
	for rows.Next() {
		var r Release
		if err := rows.Scan(
			&r.ID, &r.ProjectID, &r.ProjectCode, &r.ProjectName, &r.Version, &r.Title, &r.Description, &r.TargetDate,
			&r.InstanceCount,
			&r.TotalCases, &r.NotApplicable, &r.Passed, &r.Failed, &r.Blocked, &r.InProgress, &r.NotRun,
			&r.Defects.Critical, &r.Defects.High, &r.Defects.Medium, &r.Defects.Low, &r.Defects.Total,
			&r.CreatedAt, &r.UpdatedAt,
		); err != nil {
			return nil, err
		}
		EvaluateReadiness(&r)
		list = append(list, r)
	}
	return list, rows.Err()
}

// GetDetail fetches a single release, its associated testing instances, and actor's project role.
func (s *Store) GetDetail(ctx context.Context, id int64, actor *auth.SessionUser) (Release, []AssociatedInstance, string, error) {
	const relSQL = `
		SELECT rel.id, rel.project_id, p.code, p.name, rel.version, rel.title, rel.description,
		       rel.target_date, rel.created_at, rel.updated_at
		FROM releases rel
		JOIN projects p ON p.id = rel.project_id
		WHERE rel.id = $1
	`
	var r Release
	err := s.pool.QueryRow(ctx, relSQL, id).Scan(
		&r.ID, &r.ProjectID, &r.ProjectCode, &r.ProjectName, &r.Version, &r.Title, &r.Description,
		&r.TargetDate, &r.CreatedAt, &r.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Release{}, nil, "", ErrReleaseNotFound
		}
		return Release{}, nil, "", err
	}

	role, err := s.resolveProjectRole(ctx, r.ProjectID, actor)
	if err != nil {
		return Release{}, nil, "", err
	}

	const instSQL = `
		WITH latest_exec AS (
			SELECT DISTINCT ON (te.test_instance_case_id)
			       te.test_instance_case_id, te.status
			FROM test_executions te
			ORDER BY te.test_instance_case_id, te.executed_at DESC, te.id DESC
		)
		SELECT ti.id, ti.name, ti.build_version, ti.environment, ti.status,
		       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') <> 'Not applicable'),
		       COUNT(tic.id) FILTER (WHERE le.status = 'Not applicable'),
		       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') = 'Passed'),
		       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') = 'Failed'),
		       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') = 'Blocked'),
		       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') = 'In progress'),
		       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') = 'Not run')
		FROM release_testing_instances rti
		JOIN testing_instances ti ON ti.id = rti.testing_instance_id
		LEFT JOIN test_instance_cases tic ON tic.testing_instance_id = ti.id
		LEFT JOIN latest_exec le ON le.test_instance_case_id = tic.id
		WHERE rti.release_id = $1
		GROUP BY ti.id, ti.name, ti.build_version, ti.environment, ti.status
		ORDER BY ti.id DESC
	`
	rows, err := s.pool.Query(ctx, instSQL, id)
	if err != nil {
		return Release{}, nil, "", err
	}
	defer rows.Close()

	var insts []AssociatedInstance
	for rows.Next() {
		var ai AssociatedInstance
		if err := rows.Scan(
			&ai.ID, &ai.Name, &ai.BuildVersion, &ai.Environment, &ai.Status,
			&ai.TotalCases, &ai.NotApplicable, &ai.Passed, &ai.Failed, &ai.Blocked, &ai.InProgress, &ai.NotRun,
		); err != nil {
			return Release{}, nil, "", err
		}
		insts = append(insts, ai)
		r.InstanceCount++
		r.TotalCases += ai.TotalCases
		r.NotApplicable += ai.NotApplicable
		r.Passed += ai.Passed
		r.Failed += ai.Failed
		r.Blocked += ai.Blocked
		r.InProgress += ai.InProgress
		r.NotRun += ai.NotRun
	}
	if err := rows.Err(); err != nil {
		return Release{}, nil, "", err
	}

	const defSQL = `
		SELECT
			COUNT(*) FILTER (WHERE status <> 'Closed' AND severity = 'Critical'),
			COUNT(*) FILTER (WHERE status <> 'Closed' AND severity = 'High'),
			COUNT(*) FILTER (WHERE status <> 'Closed' AND severity = 'Medium'),
			COUNT(*) FILTER (WHERE status <> 'Closed' AND severity = 'Low'),
			COUNT(*) FILTER (WHERE status <> 'Closed')
		FROM defects
		WHERE project_id = $1
	`
	if err := s.pool.QueryRow(ctx, defSQL, r.ProjectID).Scan(
		&r.Defects.Critical, &r.Defects.High, &r.Defects.Medium, &r.Defects.Low, &r.Defects.Total,
	); err != nil {
		return Release{}, nil, "", err
	}

	EvaluateReadiness(&r)
	return r, insts, role, nil
}

// Create inserts a new release assessment and associates selected testing instances in a transaction.
func (s *Store) Create(ctx context.Context, in CreateInput, actor *auth.SessionUser) (Release, error) {
	role, err := s.resolveProjectRole(ctx, in.ProjectID, actor)
	if err != nil {
		return Release{}, err
	}
	if !CanManageRelease(actor, role) {
		return Release{}, ErrForbidden
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Release{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var id int64
	err = tx.QueryRow(ctx, `
		INSERT INTO releases (project_id, version, title, description, target_date, created_by)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id
	`, in.ProjectID, strings.TrimSpace(in.Version), strings.TrimSpace(in.Title), strings.TrimSpace(in.Description), in.TargetDate, actor.ID).Scan(&id)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return Release{}, ErrDuplicateVersion
		}
		return Release{}, fmt.Errorf("inserting release: %w", err)
	}

	for _, instID := range in.InstanceIDs {
		if instID <= 0 {
			continue
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO release_testing_instances (release_id, testing_instance_id)
			 SELECT $1, ti.id FROM testing_instances ti WHERE ti.id = $2 AND ti.project_id = $3
			 ON CONFLICT DO NOTHING`,
			id, instID, in.ProjectID,
		); err != nil {
			return Release{}, err
		}
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO audit_logs (actor_id, project_id, entity_type, entity_id, action, summary)
		 VALUES ($1, $2, 'release', $3, 'created', $4)`,
		actor.ID, in.ProjectID, id, fmt.Sprintf("Created release assessment %s", strings.TrimSpace(in.Version)),
	); err != nil {
		return Release{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return Release{}, err
	}
	created, _, _, err := s.GetDetail(ctx, id, actor)
	return created, err
}

// Update edits release metadata and replaces associated testing instances in a transaction.
func (s *Store) Update(ctx context.Context, id int64, in UpdateInput, actor *auth.SessionUser) (Release, error) {
	rel, _, role, err := s.GetDetail(ctx, id, actor)
	if err != nil {
		return Release{}, err
	}
	if !CanManageRelease(actor, role) {
		return Release{}, ErrForbidden
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Release{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		UPDATE releases
		SET version = $1, title = $2, description = $3, target_date = $4, updated_at = NOW()
		WHERE id = $5
	`, strings.TrimSpace(in.Version), strings.TrimSpace(in.Title), strings.TrimSpace(in.Description), in.TargetDate, id); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return Release{}, ErrDuplicateVersion
		}
		return Release{}, err
	}

	if _, err := tx.Exec(ctx, `DELETE FROM release_testing_instances WHERE release_id = $1`, id); err != nil {
		return Release{}, err
	}
	for _, instID := range in.InstanceIDs {
		if instID <= 0 {
			continue
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO release_testing_instances (release_id, testing_instance_id)
			 SELECT $1, ti.id FROM testing_instances ti WHERE ti.id = $2 AND ti.project_id = $3
			 ON CONFLICT DO NOTHING`,
			id, instID, rel.ProjectID,
		); err != nil {
			return Release{}, err
		}
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO audit_logs (actor_id, project_id, entity_type, entity_id, action, summary)
		 VALUES ($1, $2, 'release', $3, 'updated', $4)`,
		actor.ID, rel.ProjectID, id, fmt.Sprintf("Updated release assessment %s", strings.TrimSpace(in.Version)),
	); err != nil {
		return Release{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return Release{}, err
	}
	updated, _, _, err := s.GetDetail(ctx, id, actor)
	return updated, err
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
			return "", ErrReleaseNotFound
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
