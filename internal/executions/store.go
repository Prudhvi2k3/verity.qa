package executions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"verity-qa/internal/auth"
)

var (
	ErrInstanceNotFound  = errors.New("testing instance not found")
	ErrCaseItemNotFound  = errors.New("assigned test case not found in this instance")
	ErrEvidenceNotFound  = errors.New("evidence attachment not found")
	ErrForbidden         = errors.New("you do not have permission for this action")
	ErrAlreadyExecuted   = errors.New("cannot remove a test case that already has execution records")
	ErrInvalidStatus     = errors.New("invalid status")
	ErrInvalidTransition = errors.New("invalid instance status transition")
)

var (
	ValidInstanceStatuses = []string{"Not started", "In progress", "Paused", "Completed", "Blocked"}
	ValidExecutionStatus  = []string{"Not run", "Not applicable", "In progress", "Passed", "Failed", "Blocked"}
)

// Instance represents a project testing cycle/instance.
type Instance struct {
	ID                 int64
	ProjectID          int64
	ProjectCode        string
	ProjectName        string
	Name               string
	Description        string
	BuildVersion       string
	Environment        string
	CycleLabel         string
	OwnerID            int64
	OwnerName          string
	OwnerInitials      string
	OwnerTone          string
	Status             string
	TargetDate         *time.Time
	StartedAt          *time.Time
	CompletedAt        *time.Time
	TotalCases         int
	PassedCount        int
	FailedCount        int
	BlockedCount       int
	InProgCount        int
	NotRunCount        int
	NotApplicableCount int
	CompletionPct      int
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// InstanceCase represents a reusable test case pinned to a specific version inside an instance.
type InstanceCase struct {
	ID               int64
	InstanceID       int64
	TestCaseID       int64
	TestCaseCode     string
	VersionID        int64
	VersionNumber    int
	Title            string
	Description      string
	Priority         string
	Module           string
	CategoryName     string
	Preconditions    string
	TestInputs       string
	Steps            []string
	ExpectedResult   string
	AssigneeID       *int64
	AssigneeName     string
	AssigneeInitials string
	AssigneeTone     string
	LatestStatus     string
	LatestExecAt     *time.Time
	ExecutionCount   int
}

// ExecutionRecord represents an immutable historical execution run.
type ExecutionRecord struct {
	ID             int64
	InstanceCaseID int64
	VersionID      int64
	VersionNumber  int
	ExecutedBy     int64
	ExecutorName   string
	ExecutorInit   string
	ExecutorTone   string
	Status         string
	ActualResult   string
	Notes          string
	ExecutedAt     time.Time
	Evidence       []EvidenceItem
}

// EvidenceItem represents metadata for an uploaded evidence file.
type EvidenceItem struct {
	ID            int64
	Code          string
	ExecutionID   int64
	FileName      string
	ContentType   string
	FileSizeBytes int64
	StorageKey    string
	UploadedBy    string
	CreatedAt     time.Time
}

// PriorityStat holds priority distribution counts for an instance.
type PriorityStat struct {
	Priority string
	Count    int
}

// EngineerWorkload holds per-assignee execution counts for an instance.
type EngineerWorkload struct {
	UserID    int64
	FullName  string
	Initials  string
	Tone      string
	Assigned  int
	Completed int
	Passed    int
	Failed    int
}

// InstanceDashboard holds computed PostgreSQL metrics for an instance.
type InstanceDashboard struct {
	TotalCases    int
	Passed        int
	Failed        int
	Blocked       int
	InProgress    int
	NotRun        int
	NotApplicable int
	CompletionPct int
	ByPriority    []PriorityStat
	Workloads     []EngineerWorkload
}

// LibraryCaseOption represents a selectable test case from the library.
type LibraryCaseOption struct {
	ID            int64
	Code          string
	Title         string
	CategoryName  string
	Priority      string
	VersionNumber int
	AlreadyAdded  bool
}

// ListFilter filters testing instances.
type ListFilter struct {
	Query       string
	ProjectID   int64
	Status      string
	Environment string
	OwnerID     int64
}

// CreateInstanceInput holds fields to create a testing instance.
type CreateInstanceInput struct {
	ProjectID    int64
	Name         string
	Description  string
	BuildVersion string
	Environment  string
	CycleLabel   string
	OwnerID      int64
	TargetDate   *time.Time
	CategoryIDs  []int64
}

// CategoryOption represents a test category available when creating an instance.
type CategoryOption struct {
	ID   int64
	Name string
}

// UpdateInstanceInput holds fields to edit an existing testing instance.
type UpdateInstanceInput struct {
	Name         string
	Description  string
	BuildVersion string
	Environment  string
	CycleLabel   string
	OwnerID      int64
	TargetDate   *time.Time
}

// RecordExecutionInput holds fields for recording a test execution run.
type RecordExecutionInput struct {
	Status       string
	ActualResult string
	Notes        string
}

// NewEvidenceInput holds metadata for a saved evidence attachment.
type NewEvidenceInput struct {
	FileName      string
	ContentType   string
	FileSizeBytes int64
	StorageKey    string
}

// Repository defines persistence operations for testing instances, assignments, executions, and evidence.
type Repository interface {
	List(ctx context.Context, actor *auth.SessionUser, f ListFilter) ([]Instance, error)
	ListCategories(ctx context.Context) ([]CategoryOption, error)
	GetDetail(ctx context.Context, instanceID int64, actor *auth.SessionUser) (Instance, []InstanceCase, InstanceDashboard, string, error)
	SearchLibraryCases(ctx context.Context, instanceID int64, query string, categoryID int64, availableOnly bool) ([]LibraryCaseOption, error)
	CreateInstance(ctx context.Context, in CreateInstanceInput, actor *auth.SessionUser) (Instance, error)
	UpdateInstance(ctx context.Context, instanceID int64, in UpdateInstanceInput, actor *auth.SessionUser) (Instance, error)
	TransitionStatus(ctx context.Context, instanceID int64, action string, actor *auth.SessionUser) (Instance, error)
	AddCases(ctx context.Context, instanceID int64, testCaseIDs []int64, assigneeID *int64, actor *auth.SessionUser) (int, error)
	AssignCase(ctx context.Context, instanceID, caseItemID int64, assigneeID *int64, actor *auth.SessionUser) error
	RemoveCase(ctx context.Context, instanceID, caseItemID int64, actor *auth.SessionUser) error
	GetCaseDetail(ctx context.Context, instanceID, caseItemID int64, actor *auth.SessionUser) (Instance, InstanceCase, []ExecutionRecord, string, error)
	RecordExecution(ctx context.Context, instanceID, caseItemID int64, in RecordExecutionInput, ev *NewEvidenceInput, actor *auth.SessionUser) (ExecutionRecord, error)
	AddExecutionEvidence(ctx context.Context, instanceID, caseItemID, execID int64, ev NewEvidenceInput, actor *auth.SessionUser) error
	GetEvidenceForDownload(ctx context.Context, evidenceID int64, actor *auth.SessionUser) (EvidenceItem, error)
}

// Store implements Repository backed by PostgreSQL.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore creates a PostgreSQL-backed executions store.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// CanManageInstance reports whether the global or project role can create/edit/assign/transition instances.
func CanManageInstance(actor *auth.SessionUser, projectRole string) bool {
	if actor == nil {
		return false
	}
	if actor.Role == "admin" {
		return true
	}
	return projectRole == "project_owner" || projectRole == "qa_lead"
}

// CanExecuteCase reports whether actor can record execution results for a specific test_instance_case.
func CanExecuteCase(actor *auth.SessionUser, projectRole string, assigneeID *int64) bool {
	if actor == nil {
		return false
	}
	if CanManageInstance(actor, projectRole) {
		return true
	}
	if projectRole == "qa_engineer" && assigneeID != nil && *assigneeID == actor.ID {
		return true
	}
	return false
}

// ListCategories returns all test categories ordered by name.
func (s *Store) ListCategories(ctx context.Context) ([]CategoryOption, error) {
	rows, err := s.pool.Query(ctx, `SELECT id, name FROM test_categories ORDER BY name ASC`)
	if err != nil {
		return nil, fmt.Errorf("listing categories: %w", err)
	}
	defer rows.Close()

	var out []CategoryOption
	for rows.Next() {
		var c CategoryOption
		if err := rows.Scan(&c.ID, &c.Name); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// List returns testing instances across projects visible to actor.
func (s *Store) List(ctx context.Context, actor *auth.SessionUser, f ListFilter) ([]Instance, error) {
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
		inst_counts AS (
			SELECT tic.testing_instance_id,
			       COUNT(*) FILTER (WHERE COALESCE(le.status, 'Not run') <> 'Not applicable') AS total_cases,
			       COUNT(*) FILTER (WHERE COALESCE(le.status, 'Not run') = 'Passed') AS passed_count,
			       COUNT(*) FILTER (WHERE COALESCE(le.status, 'Not run') = 'Failed') AS failed_count,
			       COUNT(*) FILTER (WHERE COALESCE(le.status, 'Not run') = 'Blocked') AS blocked_count,
			       COUNT(*) FILTER (WHERE COALESCE(le.status, 'Not run') = 'In progress') AS in_prog_count,
			       COUNT(*) FILTER (WHERE COALESCE(le.status, 'Not run') = 'Not run') AS not_run_count,
			       COUNT(*) FILTER (WHERE le.status = 'Not applicable') AS not_applicable_count
			FROM test_instance_cases tic
			LEFT JOIN latest_exec le ON le.test_instance_case_id = tic.id
			GROUP BY tic.testing_instance_id
		)
		SELECT ti.id, ti.project_id, p.code, p.name, ti.name, ti.description,
		       ti.build_version, ti.environment, ti.cycle_label,
		       ti.owner_id, u.full_name, u.initials, u.avatar_tone,
		       ti.status, ti.target_date, ti.started_at, ti.completed_at,
		       COALESCE(ic.total_cases, 0),
		       COALESCE(ic.passed_count, 0),
		       COALESCE(ic.failed_count, 0),
		       COALESCE(ic.blocked_count, 0),
		       COALESCE(ic.in_prog_count, 0),
		       COALESCE(ic.not_run_count, 0),
		       COALESCE(ic.not_applicable_count, 0),
		       ti.created_at, ti.updated_at
		FROM testing_instances ti
		JOIN projects p ON p.id = ti.project_id
		JOIN users u ON u.id = ti.owner_id
		LEFT JOIN inst_counts ic ON ic.testing_instance_id = ti.id
		WHERE ($1 = TRUE OR p.owner_id = $2 OR EXISTS (
		          SELECT 1 FROM project_members pm WHERE pm.project_id = p.id AND pm.user_id = $2
		      ))
		  AND ($3 = '' OR LOWER(ti.name) LIKE '%' || LOWER($3) || '%'
		               OR LOWER(ti.build_version) LIKE '%' || LOWER($3) || '%'
		               OR LOWER(ti.cycle_label) LIKE '%' || LOWER($3) || '%'
		               OR LOWER(p.name) LIKE '%' || LOWER($3) || '%')
		  AND ($4 = 0 OR ti.project_id = $4)
		  AND ($5 = '' OR ti.status = $5)
		  AND ($6 = '' OR LOWER(ti.environment) = LOWER($6))
		  AND ($7 = 0 OR ti.owner_id = $7)
		ORDER BY ti.updated_at DESC, ti.id DESC
	`

	rows, err := s.pool.Query(ctx, sql,
		isAdmin, actorID,
		strings.TrimSpace(f.Query), f.ProjectID, strings.TrimSpace(f.Status), strings.TrimSpace(f.Environment), f.OwnerID,
	)
	if err != nil {
		return nil, fmt.Errorf("listing testing instances: %w", err)
	}
	defer rows.Close()

	var list []Instance
	for rows.Next() {
		var inst Instance
		if err := rows.Scan(
			&inst.ID, &inst.ProjectID, &inst.ProjectCode, &inst.ProjectName, &inst.Name, &inst.Description,
			&inst.BuildVersion, &inst.Environment, &inst.CycleLabel,
			&inst.OwnerID, &inst.OwnerName, &inst.OwnerInitials, &inst.OwnerTone,
			&inst.Status, &inst.TargetDate, &inst.StartedAt, &inst.CompletedAt,
			&inst.TotalCases, &inst.PassedCount, &inst.FailedCount, &inst.BlockedCount,
			&inst.InProgCount, &inst.NotRunCount, &inst.NotApplicableCount, &inst.CreatedAt, &inst.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("scanning testing instance: %w", err)
		}
		inst.CompletionPct = computeCompletionPct(inst.TotalCases, inst.NotApplicableCount, inst.PassedCount, inst.FailedCount, inst.BlockedCount)
		list = append(list, inst)
	}
	return list, rows.Err()
}

// GetDetail fetches an instance, its assigned pinned test cases, and computed PostgreSQL dashboard metrics.
func (s *Store) GetDetail(ctx context.Context, instanceID int64, actor *auth.SessionUser) (Instance, []InstanceCase, InstanceDashboard, string, error) {
	inst, role, err := s.loadInstanceWithAccess(ctx, instanceID, actor)
	if err != nil {
		return Instance{}, nil, InstanceDashboard{}, "", err
	}

	const casesSQL = `
		WITH latest_exec AS (
			SELECT DISTINCT ON (te.test_instance_case_id)
			       te.test_instance_case_id, te.status, te.executed_at
			FROM test_executions te
			ORDER BY te.test_instance_case_id, te.executed_at DESC, te.id DESC
		),
		exec_counts AS (
			SELECT test_instance_case_id, COUNT(*) AS cnt
			FROM test_executions
			GROUP BY test_instance_case_id
		)
		SELECT tic.id, tic.testing_instance_id, tic.test_case_id, tc.code,
		       tic.test_case_version_id, v.version_number,
		       v.title, v.description, tc.priority, tc.module, cat.name,
		       v.preconditions, v.test_inputs, v.steps, v.expected_result,
		       tic.assignee_id, COALESCE(au.full_name, ''), COALESCE(au.initials, ''), COALESCE(au.avatar_tone, 'indigo'),
		       COALESCE(le.status, 'Not run'), le.executed_at, COALESCE(ec.cnt, 0)
		FROM test_instance_cases tic
		JOIN test_cases tc ON tc.id = tic.test_case_id
		JOIN test_categories cat ON cat.id = tc.category_id
		JOIN test_case_versions v ON v.id = tic.test_case_version_id
		LEFT JOIN users au ON au.id = tic.assignee_id
		LEFT JOIN latest_exec le ON le.test_instance_case_id = tic.id
		LEFT JOIN exec_counts ec ON ec.test_instance_case_id = tic.id
		WHERE tic.testing_instance_id = $1
		ORDER BY tic.display_order ASC, tic.id ASC
	`

	rows, err := s.pool.Query(ctx, casesSQL, instanceID)
	if err != nil {
		return Instance{}, nil, InstanceDashboard{}, "", fmt.Errorf("loading instance cases: %w", err)
	}
	defer rows.Close()

	var cases []InstanceCase
	priorityCounts := map[string]int{"Critical": 0, "High": 0, "Medium": 0, "Low": 0}
	workloadMap := make(map[int64]*EngineerWorkload)
	var workloadOrder []int64

	var dash InstanceDashboard
	for rows.Next() {
		var c InstanceCase
		var stepsRaw []byte
		if err := rows.Scan(
			&c.ID, &c.InstanceID, &c.TestCaseID, &c.TestCaseCode,
			&c.VersionID, &c.VersionNumber,
			&c.Title, &c.Description, &c.Priority, &c.Module, &c.CategoryName,
			&c.Preconditions, &c.TestInputs, &stepsRaw, &c.ExpectedResult,
			&c.AssigneeID, &c.AssigneeName, &c.AssigneeInitials, &c.AssigneeTone,
			&c.LatestStatus, &c.LatestExecAt, &c.ExecutionCount,
		); err != nil {
			return Instance{}, nil, InstanceDashboard{}, "", fmt.Errorf("scanning instance case: %w", err)
		}
		_ = json.Unmarshal(stepsRaw, &c.Steps)
		cases = append(cases, c)

		if c.LatestStatus == "Not applicable" {
			dash.NotApplicable++
			continue
		}

		dash.TotalCases++
		priorityCounts[c.Priority]++
		switch c.LatestStatus {
		case "Passed":
			dash.Passed++
		case "Failed":
			dash.Failed++
		case "Blocked":
			dash.Blocked++
		case "In progress":
			dash.InProgress++
		default:
			dash.NotRun++
		}

		if c.AssigneeID != nil {
			w, ok := workloadMap[*c.AssigneeID]
			if !ok {
				w = &EngineerWorkload{
					UserID:   *c.AssigneeID,
					FullName: c.AssigneeName,
					Initials: c.AssigneeInitials,
					Tone:     c.AssigneeTone,
				}
				workloadMap[*c.AssigneeID] = w
				workloadOrder = append(workloadOrder, *c.AssigneeID)
			}
			w.Assigned++
			if c.LatestStatus == "Passed" || c.LatestStatus == "Failed" || c.LatestStatus == "Blocked" {
				w.Completed++
			}
			if c.LatestStatus == "Passed" {
				w.Passed++
			}
			if c.LatestStatus == "Failed" {
				w.Failed++
			}
		}
	}
	if err := rows.Err(); err != nil {
		return Instance{}, nil, InstanceDashboard{}, "", err
	}

	dash.CompletionPct = computeCompletionPct(dash.TotalCases, dash.NotApplicable, dash.Passed, dash.Failed, dash.Blocked)
	for _, p := range []string{"Critical", "High", "Medium", "Low"} {
		dash.ByPriority = append(dash.ByPriority, PriorityStat{Priority: p, Count: priorityCounts[p]})
	}
	for _, uid := range workloadOrder {
		dash.Workloads = append(dash.Workloads, *workloadMap[uid])
	}

	inst.TotalCases = dash.TotalCases
	inst.PassedCount = dash.Passed
	inst.FailedCount = dash.Failed
	inst.BlockedCount = dash.Blocked
	inst.InProgCount = dash.InProgress
	inst.NotRunCount = dash.NotRun
	inst.NotApplicableCount = dash.NotApplicable
	inst.CompletionPct = dash.CompletionPct

	return inst, cases, dash, role, nil
}

// SearchLibraryCases returns reusable non-archived test cases for selection, marking cases already in the instance.
func (s *Store) SearchLibraryCases(ctx context.Context, instanceID int64, query string, categoryID int64, availableOnly bool) ([]LibraryCaseOption, error) {
	const sql = `
		SELECT tc.id, tc.code, v.title, cat.name, tc.priority, tc.current_version_number,
		       EXISTS (
		           SELECT 1 FROM test_instance_cases tic
		           WHERE tic.testing_instance_id = $1 AND tic.test_case_id = tc.id
		       ) AS already_added
		FROM test_cases tc
		JOIN test_categories cat ON cat.id = tc.category_id
		JOIN test_case_versions v ON v.test_case_id = tc.id AND v.version_number = tc.current_version_number
		WHERE tc.status <> 'Archived'
		  AND ($2 = '' OR LOWER(tc.code) LIKE '%' || LOWER($2) || '%'
		               OR LOWER(v.title) LIKE '%' || LOWER($2) || '%'
		               OR LOWER(tc.module) LIKE '%' || LOWER($2) || '%')
		  AND ($3 = 0 OR tc.category_id = $3)
		  AND (NOT $4 OR NOT EXISTS (
		           SELECT 1 FROM test_instance_cases tic
		           WHERE tic.testing_instance_id = $1 AND tic.test_case_id = tc.id
		       ))
		ORDER BY already_added ASC, tc.code ASC
		LIMIT 40
	`
	rows, err := s.pool.Query(ctx, sql, instanceID, strings.TrimSpace(query), categoryID, availableOnly)
	if err != nil {
		return nil, fmt.Errorf("searching library cases: %w", err)
	}
	defer rows.Close()

	var opts []LibraryCaseOption
	for rows.Next() {
		var o LibraryCaseOption
		if err := rows.Scan(&o.ID, &o.Code, &o.Title, &o.CategoryName, &o.Priority, &o.VersionNumber, &o.AlreadyAdded); err != nil {
			return nil, fmt.Errorf("scanning library option: %w", err)
		}
		opts = append(opts, o)
	}
	return opts, rows.Err()
}

// CreateInstance inserts a new testing instance for a project and records an audit log.
func (s *Store) CreateInstance(ctx context.Context, in CreateInstanceInput, actor *auth.SessionUser) (Instance, error) {
	role, err := s.resolveProjectRole(ctx, in.ProjectID, actor)
	if err != nil {
		return Instance{}, err
	}
	if !CanManageInstance(actor, role) {
		return Instance{}, ErrForbidden
	}

	ownerID := in.OwnerID
	if ownerID <= 0 {
		ownerID = actor.ID
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Instance{}, fmt.Errorf("starting transaction: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var id int64
	err = tx.QueryRow(ctx, `
		INSERT INTO testing_instances
		    (project_id, name, description, build_version, environment, cycle_label, owner_id, status, target_date)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 'Not started', $8)
		RETURNING id
	`, in.ProjectID, strings.TrimSpace(in.Name), strings.TrimSpace(in.Description),
		strings.TrimSpace(in.BuildVersion), strings.TrimSpace(in.Environment), strings.TrimSpace(in.CycleLabel),
		ownerID, in.TargetDate,
	).Scan(&id)
	if err != nil {
		return Instance{}, fmt.Errorf("inserting testing instance: %w", err)
	}

	// Auto-populate the new testing instance with all test cases selected for this project
	// (optionally filtered by selected categories) in the plain (Not run) state, pinned to each test case's current version.
	var catFilter []int64
	if len(in.CategoryIDs) > 0 {
		catFilter = in.CategoryIDs
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO test_instance_cases (testing_instance_id, test_case_id, test_case_version_id, display_order)
		SELECT $1, tc.id, v.id, ROW_NUMBER() OVER (ORDER BY tc.code ASC)
		FROM project_test_cases ptc
		JOIN test_cases tc ON tc.id = ptc.test_case_id
		JOIN test_case_versions v ON v.test_case_id = tc.id AND v.version_number = tc.current_version_number
		WHERE ptc.project_id = $2
		  AND tc.status <> 'Archived'
		  AND ($3::bigint[] IS NULL OR tc.category_id = ANY($3::bigint[]))
		ON CONFLICT (testing_instance_id, test_case_id) DO NOTHING
	`, id, in.ProjectID, catFilter); err != nil {
		return Instance{}, fmt.Errorf("populating project test cases into instance: %w", err)
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO audit_logs (actor_id, project_id, entity_type, entity_id, action, summary)
		 VALUES ($1, $2, 'testing_instance', $3, 'created', $4)`,
		actor.ID, in.ProjectID, id, fmt.Sprintf("Created testing instance %s", strings.TrimSpace(in.Name)),
	); err != nil {
		return Instance{}, fmt.Errorf("recording instance audit log: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return Instance{}, err
	}

	inst, _, err := s.loadInstanceWithAccess(ctx, id, actor)
	return inst, err
}

// UpdateInstance edits testing instance metadata.
func (s *Store) UpdateInstance(ctx context.Context, instanceID int64, in UpdateInstanceInput, actor *auth.SessionUser) (Instance, error) {
	inst, role, err := s.loadInstanceWithAccess(ctx, instanceID, actor)
	if err != nil {
		return Instance{}, err
	}
	if !CanManageInstance(actor, role) {
		return Instance{}, ErrForbidden
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Instance{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		UPDATE testing_instances
		SET name = $1, description = $2, build_version = $3, environment = $4,
		    cycle_label = $5, owner_id = $6, target_date = $7, updated_at = NOW()
		WHERE id = $8
	`, strings.TrimSpace(in.Name), strings.TrimSpace(in.Description), strings.TrimSpace(in.BuildVersion),
		strings.TrimSpace(in.Environment), strings.TrimSpace(in.CycleLabel), in.OwnerID, in.TargetDate, instanceID,
	); err != nil {
		return Instance{}, fmt.Errorf("updating testing instance: %w", err)
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO audit_logs (actor_id, project_id, entity_type, entity_id, action, summary)
		 VALUES ($1, $2, 'testing_instance', $3, 'updated', $4)`,
		actor.ID, inst.ProjectID, instanceID, fmt.Sprintf("Updated testing instance %s", strings.TrimSpace(in.Name)),
	); err != nil {
		return Instance{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return Instance{}, err
	}

	updated, _, err := s.loadInstanceWithAccess(ctx, instanceID, actor)
	return updated, err
}

// TransitionStatus applies start, pause, complete, or reopen transitions.
func (s *Store) TransitionStatus(ctx context.Context, instanceID int64, action string, actor *auth.SessionUser) (Instance, error) {
	inst, role, err := s.loadInstanceWithAccess(ctx, instanceID, actor)
	if err != nil {
		return Instance{}, err
	}
	if !CanManageInstance(actor, role) {
		return Instance{}, ErrForbidden
	}

	var nextStatus string
	switch action {
	case "start":
		nextStatus = "In progress"
	case "pause":
		nextStatus = "Paused"
	case "complete":
		nextStatus = "Completed"
	case "reopen":
		nextStatus = "In progress"
	default:
		return Instance{}, ErrInvalidTransition
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Instance{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		UPDATE testing_instances
		SET status = $1::varchar,
		    started_at = CASE WHEN $1::varchar = 'In progress' THEN COALESCE(started_at, NOW()) ELSE started_at END,
		    completed_at = CASE WHEN $1::varchar = 'Completed' THEN NOW() ELSE NULL END,
		    updated_at = NOW()
		WHERE id = $2
	`, nextStatus, instanceID); err != nil {
		return Instance{}, fmt.Errorf("updating instance status: %w", err)
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO audit_logs (actor_id, project_id, entity_type, entity_id, action, summary)
		 VALUES ($1, $2, 'testing_instance', $3, $4, $5)`,
		actor.ID, inst.ProjectID, instanceID, action, fmt.Sprintf("%s testing instance %s (%s)", strings.ToUpper(action[:1])+action[1:], inst.Name, nextStatus),
	); err != nil {
		return Instance{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return Instance{}, err
	}

	updated, _, err := s.loadInstanceWithAccess(ctx, instanceID, actor)
	return updated, err
}

// AddCases pins each selected test case's current version into test_instance_cases, skipping duplicates.
func (s *Store) AddCases(ctx context.Context, instanceID int64, testCaseIDs []int64, assigneeID *int64, actor *auth.SessionUser) (int, error) {
	inst, role, err := s.loadInstanceWithAccess(ctx, instanceID, actor)
	if err != nil {
		return 0, err
	}
	if !CanManageInstance(actor, role) {
		return 0, ErrForbidden
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var nextOrder int
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(display_order), 0) FROM test_instance_cases WHERE testing_instance_id = $1`, instanceID).Scan(&nextOrder); err != nil {
		return 0, err
	}

	added := 0
	for _, tcID := range testCaseIDs {
		if tcID <= 0 {
			continue
		}
		var verID int64
		err := tx.QueryRow(ctx, `
			SELECT v.id
			FROM test_cases tc
			JOIN test_case_versions v ON v.test_case_id = tc.id AND v.version_number = tc.current_version_number
			WHERE tc.id = $1 AND tc.status <> 'Archived'
		`, tcID).Scan(&verID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			return 0, fmt.Errorf("resolving current version for test case %d: %w", tcID, err)
		}

		nextOrder++
		tag, err := tx.Exec(ctx, `
			INSERT INTO test_instance_cases (testing_instance_id, test_case_id, test_case_version_id, assignee_id, display_order)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (testing_instance_id, test_case_id) DO NOTHING
		`, instanceID, tcID, verID, assigneeID, nextOrder)
		if err != nil {
			return 0, fmt.Errorf("assigning test case %d: %w", tcID, err)
		}
		added += int(tag.RowsAffected())
	}

	if added > 0 {
		if _, err := tx.Exec(ctx, `UPDATE testing_instances SET updated_at = NOW() WHERE id = $1`, instanceID); err != nil {
			return 0, err
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO audit_logs (actor_id, project_id, entity_type, entity_id, action, summary)
			 VALUES ($1, $2, 'testing_instance', $3, 'assigned_cases', $4)`,
			actor.ID, inst.ProjectID, instanceID, fmt.Sprintf("Added %d test case(s) to %s", added, inst.Name),
		); err != nil {
			return 0, err
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, err
	}
	return added, nil
}

// AssignCase updates the assigned QA engineer for a test_instance_case.
func (s *Store) AssignCase(ctx context.Context, instanceID, caseItemID int64, assigneeID *int64, actor *auth.SessionUser) error {
	_, role, err := s.loadInstanceWithAccess(ctx, instanceID, actor)
	if err != nil {
		return err
	}
	if !CanManageInstance(actor, role) {
		return ErrForbidden
	}

	tag, err := s.pool.Exec(ctx,
		`UPDATE test_instance_cases SET assignee_id = $1 WHERE id = $2 AND testing_instance_id = $3`,
		assigneeID, caseItemID, instanceID,
	)
	if err != nil {
		return fmt.Errorf("assigning case %d: %w", caseItemID, err)
	}
	if tag.RowsAffected() == 0 {
		return ErrCaseItemNotFound
	}
	return nil
}

// RemoveCase removes an assigned test case only if no execution records exist yet.
func (s *Store) RemoveCase(ctx context.Context, instanceID, caseItemID int64, actor *auth.SessionUser) error {
	_, role, err := s.loadInstanceWithAccess(ctx, instanceID, actor)
	if err != nil {
		return err
	}
	if !CanManageInstance(actor, role) {
		return ErrForbidden
	}

	var execCount int
	if err := s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM test_executions WHERE test_instance_case_id = $1`, caseItemID).Scan(&execCount); err != nil {
		return err
	}
	if execCount > 0 {
		return ErrAlreadyExecuted
	}

	tag, err := s.pool.Exec(ctx,
		`DELETE FROM test_instance_cases WHERE id = $1 AND testing_instance_id = $2`,
		caseItemID, instanceID,
	)
	if err != nil {
		return fmt.Errorf("removing assigned test case: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrCaseItemNotFound
	}
	return nil
}

// GetCaseDetail returns the instance, the pinned test case specification, and its full execution + evidence history.
func (s *Store) GetCaseDetail(ctx context.Context, instanceID, caseItemID int64, actor *auth.SessionUser) (Instance, InstanceCase, []ExecutionRecord, string, error) {
	inst, role, err := s.loadInstanceWithAccess(ctx, instanceID, actor)
	if err != nil {
		return Instance{}, InstanceCase{}, nil, "", err
	}

	const caseSQL = `
		WITH latest_exec AS (
			SELECT DISTINCT ON (te.test_instance_case_id)
			       te.test_instance_case_id, te.status, te.executed_at
			FROM test_executions te
			WHERE te.test_instance_case_id = $2
			ORDER BY te.test_instance_case_id, te.executed_at DESC, te.id DESC
		),
		exec_counts AS (
			SELECT test_instance_case_id, COUNT(*) AS cnt
			FROM test_executions
			WHERE test_instance_case_id = $2
			GROUP BY test_instance_case_id
		)
		SELECT tic.id, tic.testing_instance_id, tic.test_case_id, tc.code,
		       tic.test_case_version_id, v.version_number,
		       v.title, v.description, tc.priority, tc.module, cat.name,
		       v.preconditions, v.test_inputs, v.steps, v.expected_result,
		       tic.assignee_id, COALESCE(au.full_name, ''), COALESCE(au.initials, ''), COALESCE(au.avatar_tone, 'indigo'),
		       COALESCE(le.status, 'Not run'), le.executed_at, COALESCE(ec.cnt, 0)
		FROM test_instance_cases tic
		JOIN test_cases tc ON tc.id = tic.test_case_id
		JOIN test_categories cat ON cat.id = tc.category_id
		JOIN test_case_versions v ON v.id = tic.test_case_version_id
		LEFT JOIN users au ON au.id = tic.assignee_id
		LEFT JOIN latest_exec le ON le.test_instance_case_id = tic.id
		LEFT JOIN exec_counts ec ON ec.test_instance_case_id = tic.id
		WHERE tic.testing_instance_id = $1 AND tic.id = $2
	`
	var c InstanceCase
	var stepsRaw []byte
	err = s.pool.QueryRow(ctx, caseSQL, instanceID, caseItemID).Scan(
		&c.ID, &c.InstanceID, &c.TestCaseID, &c.TestCaseCode,
		&c.VersionID, &c.VersionNumber,
		&c.Title, &c.Description, &c.Priority, &c.Module, &c.CategoryName,
		&c.Preconditions, &c.TestInputs, &stepsRaw, &c.ExpectedResult,
		&c.AssigneeID, &c.AssigneeName, &c.AssigneeInitials, &c.AssigneeTone,
		&c.LatestStatus, &c.LatestExecAt, &c.ExecutionCount,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Instance{}, InstanceCase{}, nil, "", ErrCaseItemNotFound
		}
		return Instance{}, InstanceCase{}, nil, "", fmt.Errorf("loading assigned case: %w", err)
	}
	_ = json.Unmarshal(stepsRaw, &c.Steps)

	const execSQL = `
		SELECT te.id, te.test_instance_case_id, te.test_case_version_id, v.version_number,
		       te.executed_by, u.full_name, u.initials, u.avatar_tone,
		       te.status, te.actual_result, te.notes, te.executed_at
		FROM test_executions te
		JOIN test_case_versions v ON v.id = te.test_case_version_id
		JOIN users u ON u.id = te.executed_by
		WHERE te.test_instance_case_id = $1
		ORDER BY te.executed_at DESC, te.id DESC
	`
	eRows, err := s.pool.Query(ctx, execSQL, caseItemID)
	if err != nil {
		return Instance{}, InstanceCase{}, nil, "", fmt.Errorf("loading execution history: %w", err)
	}
	defer eRows.Close()

	var history []ExecutionRecord
	var execIDs []int64
	for eRows.Next() {
		var rec ExecutionRecord
		if err := eRows.Scan(
			&rec.ID, &rec.InstanceCaseID, &rec.VersionID, &rec.VersionNumber,
			&rec.ExecutedBy, &rec.ExecutorName, &rec.ExecutorInit, &rec.ExecutorTone,
			&rec.Status, &rec.ActualResult, &rec.Notes, &rec.ExecutedAt,
		); err != nil {
			return Instance{}, InstanceCase{}, nil, "", err
		}
		history = append(history, rec)
		execIDs = append(execIDs, rec.ID)
	}
	if err := eRows.Err(); err != nil {
		return Instance{}, InstanceCase{}, nil, "", err
	}

	if len(execIDs) > 0 {
		const evSQL = `
			SELECT ea.id, ea.code, ea.test_execution_id, ea.file_name, ea.content_type,
			       ea.file_size_bytes, ea.storage_key, u.full_name, ea.created_at
			FROM evidence_attachments ea
			JOIN users u ON u.id = ea.uploaded_by
			WHERE ea.test_execution_id = ANY($1)
			ORDER BY ea.created_at ASC
		`
		evRows, err := s.pool.Query(ctx, evSQL, execIDs)
		if err != nil {
			return Instance{}, InstanceCase{}, nil, "", fmt.Errorf("loading evidence attachments: %w", err)
		}
		defer evRows.Close()

		byExec := make(map[int64][]EvidenceItem)
		for evRows.Next() {
			var ev EvidenceItem
			if err := evRows.Scan(
				&ev.ID, &ev.Code, &ev.ExecutionID, &ev.FileName, &ev.ContentType,
				&ev.FileSizeBytes, &ev.StorageKey, &ev.UploadedBy, &ev.CreatedAt,
			); err != nil {
				return Instance{}, InstanceCase{}, nil, "", err
			}
			byExec[ev.ExecutionID] = append(byExec[ev.ExecutionID], ev)
		}
		if err := evRows.Err(); err != nil {
			return Instance{}, InstanceCase{}, nil, "", err
		}
		for i := range history {
			history[i].Evidence = byExec[history[i].ID]
		}
	}

	return inst, c, history, role, nil
}

// RecordExecution appends a new immutable execution record (and optional evidence) inside a transaction.
func (s *Store) RecordExecution(ctx context.Context, instanceID, caseItemID int64, in RecordExecutionInput, ev *NewEvidenceInput, actor *auth.SessionUser) (ExecutionRecord, error) {
	if !isValidExecStatus(in.Status) {
		return ExecutionRecord{}, ErrInvalidStatus
	}

	inst, role, err := s.loadInstanceWithAccess(ctx, instanceID, actor)
	if err != nil {
		return ExecutionRecord{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ExecutionRecord{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var versionID int64
	var assigneeID *int64
	var tcCode string
	err = tx.QueryRow(ctx, `
		SELECT tic.test_case_version_id, tic.assignee_id, tc.code
		FROM test_instance_cases tic
		JOIN test_cases tc ON tc.id = tic.test_case_id
		WHERE tic.id = $1 AND tic.testing_instance_id = $2
	`, caseItemID, instanceID).Scan(&versionID, &assigneeID, &tcCode)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ExecutionRecord{}, ErrCaseItemNotFound
		}
		return ExecutionRecord{}, err
	}

	if !CanExecuteCase(actor, role, assigneeID) {
		return ExecutionRecord{}, ErrForbidden
	}

	var rec ExecutionRecord
	err = tx.QueryRow(ctx, `
		INSERT INTO test_executions (test_instance_case_id, test_case_version_id, executed_by, status, actual_result, notes)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING id, test_instance_case_id, test_case_version_id, executed_by, status, actual_result, notes, executed_at
	`, caseItemID, versionID, actor.ID, in.Status, strings.TrimSpace(in.ActualResult), strings.TrimSpace(in.Notes)).
		Scan(&rec.ID, &rec.InstanceCaseID, &rec.VersionID, &rec.ExecutedBy, &rec.Status, &rec.ActualResult, &rec.Notes, &rec.ExecutedAt)
	if err != nil {
		return ExecutionRecord{}, fmt.Errorf("recording test execution: %w", err)
	}

	if ev != nil {
		var nextEvNum int64
		if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(id), 0) + 2001 FROM evidence_attachments`).Scan(&nextEvNum); err != nil {
			return ExecutionRecord{}, err
		}
		evCode := fmt.Sprintf("EV-%d", nextEvNum)
		if _, err := tx.Exec(ctx, `
			INSERT INTO evidence_attachments (code, test_execution_id, file_name, content_type, file_size_bytes, storage_key, uploaded_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7)
		`, evCode, rec.ID, ev.FileName, ev.ContentType, ev.FileSizeBytes, ev.StorageKey, actor.ID); err != nil {
			return ExecutionRecord{}, fmt.Errorf("saving evidence metadata: %w", err)
		}
	}

	if _, err := tx.Exec(ctx, `UPDATE testing_instances SET updated_at = NOW() WHERE id = $1`, instanceID); err != nil {
		return ExecutionRecord{}, err
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO audit_logs (actor_id, project_id, entity_type, entity_id, action, summary)
		 VALUES ($1, $2, 'test_execution', $3, 'executed', $4)`,
		actor.ID, inst.ProjectID, rec.ID, fmt.Sprintf("Executed %s · %s (%s)", tcCode, in.Status, inst.Name),
	); err != nil {
		return ExecutionRecord{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return ExecutionRecord{}, err
	}
	return rec, nil
}

// AddExecutionEvidence attaches an additional evidence file to an existing execution record.
func (s *Store) AddExecutionEvidence(ctx context.Context, instanceID, caseItemID, execID int64, ev NewEvidenceInput, actor *auth.SessionUser) error {
	_, role, err := s.loadInstanceWithAccess(ctx, instanceID, actor)
	if err != nil {
		return err
	}
	var assigneeID *int64
	if err := s.pool.QueryRow(ctx, `SELECT assignee_id FROM test_instance_cases WHERE id = $1 AND testing_instance_id = $2`, caseItemID, instanceID).Scan(&assigneeID); err != nil {
		return err
	}
	if !CanExecuteCase(actor, role, assigneeID) {
		return ErrForbidden
	}
	var nextEvNum int64
	if err := s.pool.QueryRow(ctx, `SELECT COALESCE(MAX(id), 0) + 2001 FROM evidence_attachments`).Scan(&nextEvNum); err != nil {
		return err
	}
	evCode := fmt.Sprintf("EV-%d", nextEvNum)
	_, err = s.pool.Exec(ctx, `
		INSERT INTO evidence_attachments (code, test_execution_id, file_name, content_type, file_size_bytes, storage_key, uploaded_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, evCode, execID, ev.FileName, ev.ContentType, ev.FileSizeBytes, ev.StorageKey, actor.ID)
	return err
}

// GetEvidenceForDownload verifies project membership before returning evidence metadata for download.
func (s *Store) GetEvidenceForDownload(ctx context.Context, evidenceID int64, actor *auth.SessionUser) (EvidenceItem, error) {
	const sql = `
		SELECT ea.id, ea.code, ea.test_execution_id, ea.file_name, ea.content_type,
		       ea.file_size_bytes, ea.storage_key, u.full_name, ea.created_at,
		       ti.project_id
		FROM evidence_attachments ea
		JOIN users u ON u.id = ea.uploaded_by
		JOIN test_executions te ON te.id = ea.test_execution_id
		JOIN test_instance_cases tic ON tic.id = te.test_instance_case_id
		JOIN testing_instances ti ON ti.id = tic.testing_instance_id
		WHERE ea.id = $1
	`
	var ev EvidenceItem
	var projectID int64
	err := s.pool.QueryRow(ctx, sql, evidenceID).Scan(
		&ev.ID, &ev.Code, &ev.ExecutionID, &ev.FileName, &ev.ContentType,
		&ev.FileSizeBytes, &ev.StorageKey, &ev.UploadedBy, &ev.CreatedAt, &projectID,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return EvidenceItem{}, ErrEvidenceNotFound
		}
		return EvidenceItem{}, err
	}

	if _, err := s.resolveProjectRole(ctx, projectID, actor); err != nil {
		return EvidenceItem{}, err
	}
	return ev, nil
}

func (s *Store) loadInstanceWithAccess(ctx context.Context, instanceID int64, actor *auth.SessionUser) (Instance, string, error) {
	const sql = `
		SELECT ti.id, ti.project_id, p.code, p.name, ti.name, ti.description,
		       ti.build_version, ti.environment, ti.cycle_label,
		       ti.owner_id, u.full_name, u.initials, u.avatar_tone,
		       ti.status, ti.target_date, ti.started_at, ti.completed_at,
		       ti.created_at, ti.updated_at
		FROM testing_instances ti
		JOIN projects p ON p.id = ti.project_id
		JOIN users u ON u.id = ti.owner_id
		WHERE ti.id = $1
	`
	var inst Instance
	err := s.pool.QueryRow(ctx, sql, instanceID).Scan(
		&inst.ID, &inst.ProjectID, &inst.ProjectCode, &inst.ProjectName, &inst.Name, &inst.Description,
		&inst.BuildVersion, &inst.Environment, &inst.CycleLabel,
		&inst.OwnerID, &inst.OwnerName, &inst.OwnerInitials, &inst.OwnerTone,
		&inst.Status, &inst.TargetDate, &inst.StartedAt, &inst.CompletedAt,
		&inst.CreatedAt, &inst.UpdatedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Instance{}, "", ErrInstanceNotFound
		}
		return Instance{}, "", fmt.Errorf("loading instance %d: %w", instanceID, err)
	}

	role, err := s.resolveProjectRole(ctx, inst.ProjectID, actor)
	if err != nil {
		return Instance{}, "", err
	}
	return inst, role, nil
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
			return "", ErrInstanceNotFound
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

func computeCompletionPct(total, notApplicable, passed, failed, blocked int) int {
	if total <= 0 {
		if notApplicable > 0 {
			return 100
		}
		return 0
	}
	completed := passed + failed + blocked
	return (completed * 100) / total
}

func isValidExecStatus(s string) bool {
	for _, v := range ValidExecutionStatus {
		if v == s {
			return true
		}
	}
	return false
}
