package defects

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
	"verity-qa/internal/executions"
)

var (
	ErrDefectNotFound   = errors.New("defect not found")
	ErrEvidenceNotFound = errors.New("evidence attachment not found")
	ErrForbidden        = errors.New("you do not have permission to access or modify this defect")
	ErrInvalidSeverity  = errors.New("invalid severity")
	ErrInvalidPriority  = errors.New("invalid priority")
	ErrInvalidStatus    = errors.New("invalid defect status")
)

var (
	ValidSeverities = []string{"Critical", "High", "Medium", "Low"}
	ValidPriorities = []string{"P1", "P2", "P3", "P4"}
	ValidStatuses   = []string{"Open", "In progress", "Resolved", "Ready to retest", "Closed", "Reopened"}
)

// LinkedTestCase represents a test case linked to a defect.
type LinkedTestCase struct {
	ID    int64
	Code  string
	Title string
}

// Defect represents a tracked bug linked to a project and optionally a test case/execution.
type Defect struct {
	ID                int64
	Code              string
	ProjectID         int64
	ProjectCode       string
	ProjectName       string
	TestExecutionID   *int64
	TestCaseID        *int64
	TestCaseCode      string
	TestCaseTitle     string
	LinkedCases       []LinkedTestCase
	Title             string
	Description       string
	ExpectedBehavior  string
	ActualBehavior    string
	ReproductionSteps []string
	Severity          string
	Priority          string
	Status            string
	AssigneeID        *int64
	AssigneeName      string
	AssigneeInitials  string
	AssigneeTone      string
	ReportedBy        int64
	ReporterName      string
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// FailedExecutionOption represents a recent failed execution for linking when reporting a defect.
type FailedExecutionOption struct {
	ExecutionID  int64
	InstanceName string
	TestCaseID   int64
	TestCaseCode string
	ExecutedAt   time.Time
}

// AuditEntry represents a defect audit trail item.
type AuditEntry struct {
	ActorName string
	Action    string
	Summary   string
	CreatedAt time.Time
}

// ListFilter holds search, filter, and sort parameters.
type ListFilter struct {
	Query      string
	ProjectID  int64
	Severity   string
	Status     string
	AssigneeID int64
	SortBy     string
}

// CreateInput holds fields for creating a defect.
type CreateInput struct {
	ProjectID         int64
	TestExecutionID   *int64
	TestCaseID        *int64
	TestCaseIDs       []int64
	Title             string
	Description       string
	ExpectedBehavior  string
	ActualBehavior    string
	ReproductionSteps []string
	Severity          string
	Priority          string
	Status            string
	AssigneeID        *int64
}

// UpdateInput holds fields for updating a defect.
type UpdateInput struct {
	Title             string
	Description       string
	ExpectedBehavior  string
	ActualBehavior    string
	ReproductionSteps []string
	Severity          string
	Priority          string
	Status            string
	AssigneeID        *int64
}

// Repository defines defect persistence operations.
type Repository interface {
	List(ctx context.Context, actor *auth.SessionUser, f ListFilter) ([]Defect, error)
	ListFailedExecutions(ctx context.Context, actor *auth.SessionUser) ([]FailedExecutionOption, error)
	GetDetail(ctx context.Context, id int64, actor *auth.SessionUser) (Defect, []executions.EvidenceItem, []AuditEntry, string, error)
	Create(ctx context.Context, in CreateInput, ev *executions.NewEvidenceInput, actor *auth.SessionUser) (Defect, error)
	Update(ctx context.Context, id int64, in UpdateInput, actor *auth.SessionUser) (Defect, error)
	AddEvidence(ctx context.Context, defectID int64, ev executions.NewEvidenceInput, actor *auth.SessionUser) error
	GetEvidenceForDownload(ctx context.Context, evidenceID int64, actor *auth.SessionUser) (executions.EvidenceItem, error)
}

// Store implements Repository backed by PostgreSQL.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore creates a PostgreSQL-backed defect store.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// CanEditDefect reports whether the global or project role can create/edit defects.
func CanEditDefect(actor *auth.SessionUser, projectRole string) bool {
	if actor == nil {
		return false
	}
	if actor.Role == "admin" {
		return true
	}
	return projectRole == "project_owner" || projectRole == "qa_lead" || projectRole == "qa_engineer" || projectRole == "developer"
}

// ParseSteps splits newline-delimited reproduction steps.
func ParseSteps(raw string) []string {
	lines := strings.Split(raw, "\n")
	steps := make([]string, 0, len(lines))
	for _, l := range lines {
		if s := strings.TrimSpace(l); s != "" {
			steps = append(steps, s)
		}
	}
	return steps
}

// List returns defects across projects visible to actor.
func (s *Store) List(ctx context.Context, actor *auth.SessionUser, f ListFilter) ([]Defect, error) {
	isAdmin := actor != nil && actor.Role == "admin"
	var actorID int64
	if actor != nil {
		actorID = actor.ID
	}

	orderClause := "d.updated_at DESC, d.id DESC"
	switch f.SortBy {
	case "severity":
		orderClause = "CASE d.severity WHEN 'Critical' THEN 1 WHEN 'High' THEN 2 WHEN 'Medium' THEN 3 ELSE 4 END ASC, d.updated_at DESC"
	case "status":
		orderClause = "d.status ASC, d.updated_at DESC"
	}

	sql := fmt.Sprintf(`
		SELECT d.id, d.code, d.project_id, p.code, p.name, d.test_execution_id, d.test_case_id,
		       COALESCE(tc.code, ''), COALESCE(tcv.title, ''),
		       d.title, d.description, d.expected_behavior, d.actual_behavior, d.reproduction_steps,
		       d.severity, d.priority, d.status,
		       d.assignee_id, COALESCE(au.full_name, ''), COALESCE(au.initials, ''), COALESCE(au.avatar_tone, 'indigo'),
		       d.reported_by, ru.full_name, d.created_at, d.updated_at
		FROM defects d
		JOIN projects p ON p.id = d.project_id
		JOIN users ru ON ru.id = d.reported_by
		LEFT JOIN users au ON au.id = d.assignee_id
		LEFT JOIN test_cases tc ON tc.id = d.test_case_id
		LEFT JOIN test_case_versions tcv ON tcv.test_case_id = tc.id AND tcv.version_number = tc.current_version_number
		WHERE ($1 = TRUE OR p.owner_id = $2 OR EXISTS (
		          SELECT 1 FROM project_members pm WHERE pm.project_id = p.id AND pm.user_id = $2
		      ))
		  AND ($3 = '' OR LOWER(d.code) LIKE '%%' || LOWER($3) || '%%'
		               OR LOWER(d.title) LIKE '%%' || LOWER($3) || '%%'
		               OR LOWER(d.description) LIKE '%%' || LOWER($3) || '%%')
		  AND ($4 = 0 OR d.project_id = $4)
		  AND ($5 = '' OR d.severity = $5)
		  AND ($6 = '' OR d.status = $6)
		  AND ($7 = 0 OR d.assignee_id = $7)
		ORDER BY %s
	`, orderClause)

	rows, err := s.pool.Query(ctx, sql,
		isAdmin, actorID,
		strings.TrimSpace(f.Query), f.ProjectID, strings.TrimSpace(f.Severity), strings.TrimSpace(f.Status), f.AssigneeID,
	)
	if err != nil {
		return nil, fmt.Errorf("listing defects: %w", err)
	}
	defer rows.Close()

	var list []Defect
	for rows.Next() {
		d, err := scanDefect(rows)
		if err != nil {
			return nil, err
		}
		list = append(list, d)
	}
	return list, rows.Err()
}

// ListFailedExecutions returns recent failed executions in projects visible to actor.
func (s *Store) ListFailedExecutions(ctx context.Context, actor *auth.SessionUser) ([]FailedExecutionOption, error) {
	isAdmin := actor != nil && actor.Role == "admin"
	var actorID int64
	if actor != nil {
		actorID = actor.ID
	}

	const sql = `
		SELECT te.id, ti.name, tc.id, tc.code, te.executed_at
		FROM test_executions te
		JOIN test_instance_cases tic ON tic.id = te.test_instance_case_id
		JOIN testing_instances ti ON ti.id = tic.testing_instance_id
		JOIN projects p ON p.id = ti.project_id
		JOIN test_cases tc ON tc.id = tic.test_case_id
		WHERE te.status = 'Failed'
		  AND ($1 = TRUE OR p.owner_id = $2 OR EXISTS (
		      SELECT 1 FROM project_members pm WHERE pm.project_id = p.id AND pm.user_id = $2
		  ))
		ORDER BY te.executed_at DESC
		LIMIT 25
	`
	rows, err := s.pool.Query(ctx, sql, isAdmin, actorID)
	if err != nil {
		return nil, fmt.Errorf("listing failed executions: %w", err)
	}
	defer rows.Close()

	var out []FailedExecutionOption
	for rows.Next() {
		var o FailedExecutionOption
		if err := rows.Scan(&o.ExecutionID, &o.InstanceName, &o.TestCaseID, &o.TestCaseCode, &o.ExecutedAt); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

// GetDetail returns a defect, its evidence attachments, its audit history, and the actor's project role.
func (s *Store) GetDetail(ctx context.Context, id int64, actor *auth.SessionUser) (Defect, []executions.EvidenceItem, []AuditEntry, string, error) {
	const sql = `
		SELECT d.id, d.code, d.project_id, p.code, p.name, d.test_execution_id, d.test_case_id,
		       COALESCE(tc.code, ''), COALESCE(tcv.title, ''),
		       d.title, d.description, d.expected_behavior, d.actual_behavior, d.reproduction_steps,
		       d.severity, d.priority, d.status,
		       d.assignee_id, COALESCE(au.full_name, ''), COALESCE(au.initials, ''), COALESCE(au.avatar_tone, 'indigo'),
		       d.reported_by, ru.full_name, d.created_at, d.updated_at
		FROM defects d
		JOIN projects p ON p.id = d.project_id
		JOIN users ru ON ru.id = d.reported_by
		LEFT JOIN users au ON au.id = d.assignee_id
		LEFT JOIN test_cases tc ON tc.id = d.test_case_id
		LEFT JOIN test_case_versions tcv ON tcv.test_case_id = tc.id AND tcv.version_number = tc.current_version_number
		WHERE d.id = $1
	`
	d, err := scanDefect(s.pool.QueryRow(ctx, sql, id))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Defect{}, nil, nil, "", ErrDefectNotFound
		}
		return Defect{}, nil, nil, "", fmt.Errorf("fetching defect %d: %w", id, err)
	}

	role, err := s.resolveProjectRole(ctx, d.ProjectID, actor)
	if err != nil {
		return Defect{}, nil, nil, "", err
	}

	const evSQL = `
		SELECT ea.id, ea.code, COALESCE(ea.test_execution_id, 0), ea.file_name, ea.content_type,
		       ea.file_size_bytes, ea.storage_key, u.full_name, ea.created_at
		FROM evidence_attachments ea
		JOIN users u ON u.id = ea.uploaded_by
		WHERE ea.defect_id = $1
		ORDER BY ea.created_at DESC
	`
	evRows, err := s.pool.Query(ctx, evSQL, id)
	if err != nil {
		return Defect{}, nil, nil, "", err
	}
	defer evRows.Close()

	var evs []executions.EvidenceItem
	for evRows.Next() {
		var ev executions.EvidenceItem
		if err := evRows.Scan(&ev.ID, &ev.Code, &ev.ExecutionID, &ev.FileName, &ev.ContentType, &ev.FileSizeBytes, &ev.StorageKey, &ev.UploadedBy, &ev.CreatedAt); err != nil {
			return Defect{}, nil, nil, "", err
		}
		evs = append(evs, ev)
	}
	if err := evRows.Err(); err != nil {
		return Defect{}, nil, nil, "", err
	}

	const auditSQL = `
		SELECT COALESCE(u.full_name, 'System'), a.action, a.summary, a.created_at
		FROM audit_logs a
		LEFT JOIN users u ON u.id = a.actor_id
		WHERE a.entity_type = 'defect' AND a.entity_id = $1
		ORDER BY a.created_at DESC
		LIMIT 20
	`
	aRows, err := s.pool.Query(ctx, auditSQL, id)
	if err != nil {
		return Defect{}, nil, nil, "", err
	}
	defer aRows.Close()

	var logs []AuditEntry
	for aRows.Next() {
		var entry AuditEntry
		if err := aRows.Scan(&entry.ActorName, &entry.Action, &entry.Summary, &entry.CreatedAt); err != nil {
			return Defect{}, nil, nil, "", err
		}
		logs = append(logs, entry)
	}
	if err := aRows.Err(); err != nil {
		return Defect{}, nil, nil, "", err
	}

	const tcSQL = `
		SELECT tc.id, tc.code, v.title
		FROM defect_test_cases dtc
		JOIN test_cases tc ON tc.id = dtc.test_case_id
		JOIN test_case_versions v ON v.test_case_id = tc.id AND v.version_number = tc.current_version_number
		WHERE dtc.defect_id = $1
		ORDER BY tc.code ASC
	`
	if tcRows, tcErr := s.pool.Query(ctx, tcSQL, id); tcErr == nil {
		defer tcRows.Close()
		for tcRows.Next() {
			var ltc LinkedTestCase
			if scanErr := tcRows.Scan(&ltc.ID, &ltc.Code, &ltc.Title); scanErr == nil {
				d.LinkedCases = append(d.LinkedCases, ltc)
			}
		}
	}

	return d, evs, logs, role, nil
}

// Create inserts a new defect (with BUG-XXXX code), optional evidence, and an audit log in one transaction.
func (s *Store) Create(ctx context.Context, in CreateInput, ev *executions.NewEvidenceInput, actor *auth.SessionUser) (Defect, error) {
	role, err := s.resolveProjectRole(ctx, in.ProjectID, actor)
	if err != nil {
		return Defect{}, err
	}
	if !CanEditDefect(actor, role) {
		return Defect{}, ErrForbidden
	}
	if !isValid(in.Severity, ValidSeverities) {
		return Defect{}, ErrInvalidSeverity
	}
	if !isValid(in.Priority, ValidPriorities) {
		return Defect{}, ErrInvalidPriority
	}
	status := strings.TrimSpace(in.Status)
	if status == "" {
		status = "Open"
	}
	if !isValid(status, ValidStatuses) {
		return Defect{}, ErrInvalidStatus
	}

	stepsJSON, err := json.Marshal(in.ReproductionSteps)
	if err != nil {
		return Defect{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Defect{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var nextNum int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(id), 0) + 461 FROM defects`).Scan(&nextNum); err != nil {
		return Defect{}, err
	}
	code := fmt.Sprintf("BUG-%d", nextNum)

	var defectID int64
	err = tx.QueryRow(ctx, `
		INSERT INTO defects (code, project_id, test_execution_id, test_case_id, title, description,
		                     expected_behavior, actual_behavior, reproduction_steps,
		                     severity, priority, status, assignee_id, reported_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14)
		RETURNING id
	`, code, in.ProjectID, in.TestExecutionID, in.TestCaseID,
		strings.TrimSpace(in.Title), strings.TrimSpace(in.Description),
		strings.TrimSpace(in.ExpectedBehavior), strings.TrimSpace(in.ActualBehavior),
		stepsJSON, in.Severity, in.Priority, status, in.AssigneeID, actor.ID,
	).Scan(&defectID)
	if err != nil {
		return Defect{}, fmt.Errorf("inserting defect: %w", err)
	}

	seenTC := make(map[int64]bool)
	var allTCIDs []int64
	if in.TestCaseID != nil && *in.TestCaseID > 0 {
		seenTC[*in.TestCaseID] = true
		allTCIDs = append(allTCIDs, *in.TestCaseID)
	}
	for _, tcID := range in.TestCaseIDs {
		if tcID > 0 && !seenTC[tcID] {
			seenTC[tcID] = true
			allTCIDs = append(allTCIDs, tcID)
		}
	}
	for _, tcID := range allTCIDs {
		if _, err := tx.Exec(ctx,
			`INSERT INTO defect_test_cases (defect_id, test_case_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
			defectID, tcID,
		); err != nil {
			return Defect{}, fmt.Errorf("linking defect test case %d: %w", tcID, err)
		}
	}

	if ev != nil {
		if err := insertDefectEvidence(ctx, tx, defectID, *ev, actor.ID); err != nil {
			return Defect{}, err
		}
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO audit_logs (actor_id, project_id, entity_type, entity_id, action, summary)
		 VALUES ($1, $2, 'defect', $3, 'reported', $4)`,
		actor.ID, in.ProjectID, defectID, fmt.Sprintf("Reported %s · %s (%s)", code, strings.TrimSpace(in.Title), in.Severity),
	); err != nil {
		return Defect{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return Defect{}, err
	}

	created, _, _, _, err := s.GetDetail(ctx, defectID, actor)
	return created, err
}

// Update modifies a defect and records an audit entry.
func (s *Store) Update(ctx context.Context, id int64, in UpdateInput, actor *auth.SessionUser) (Defect, error) {
	existing, _, _, role, err := s.GetDetail(ctx, id, actor)
	if err != nil {
		return Defect{}, err
	}
	if !CanEditDefect(actor, role) {
		return Defect{}, ErrForbidden
	}
	if !isValid(in.Severity, ValidSeverities) {
		return Defect{}, ErrInvalidSeverity
	}
	if !isValid(in.Priority, ValidPriorities) {
		return Defect{}, ErrInvalidPriority
	}
	if !isValid(in.Status, ValidStatuses) {
		return Defect{}, ErrInvalidStatus
	}

	stepsJSON, err := json.Marshal(in.ReproductionSteps)
	if err != nil {
		return Defect{}, err
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Defect{}, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		UPDATE defects
		SET title = $1, description = $2, expected_behavior = $3, actual_behavior = $4,
		    reproduction_steps = $5, severity = $6, priority = $7, status = $8, assignee_id = $9, updated_at = NOW()
		WHERE id = $10
	`, strings.TrimSpace(in.Title), strings.TrimSpace(in.Description),
		strings.TrimSpace(in.ExpectedBehavior), strings.TrimSpace(in.ActualBehavior),
		stepsJSON, in.Severity, in.Priority, in.Status, in.AssigneeID, id,
	); err != nil {
		return Defect{}, fmt.Errorf("updating defect %d: %w", id, err)
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO audit_logs (actor_id, project_id, entity_type, entity_id, action, summary)
		 VALUES ($1, $2, 'defect', $3, 'updated', $4)`,
		actor.ID, existing.ProjectID, id, fmt.Sprintf("Updated %s (%s · %s)", existing.Code, in.Status, in.Severity),
	); err != nil {
		return Defect{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return Defect{}, err
	}

	updated, _, _, _, err := s.GetDetail(ctx, id, actor)
	return updated, err
}

// AddEvidence attaches a file to an existing defect.
func (s *Store) AddEvidence(ctx context.Context, defectID int64, ev executions.NewEvidenceInput, actor *auth.SessionUser) error {
	existing, _, _, role, err := s.GetDetail(ctx, defectID, actor)
	if err != nil {
		return err
	}
	if !CanEditDefect(actor, role) {
		return ErrForbidden
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := insertDefectEvidence(ctx, tx, defectID, ev, actor.ID); err != nil {
		return err
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO audit_logs (actor_id, project_id, entity_type, entity_id, action, summary)
		 VALUES ($1, $2, 'defect', $3, 'attached_evidence', $4)`,
		actor.ID, existing.ProjectID, defectID, fmt.Sprintf("Attached evidence %s to %s", ev.FileName, existing.Code),
	); err != nil {
		return err
	}

	return tx.Commit(ctx)
}

// GetEvidenceForDownload verifies project membership before serving defect evidence.
func (s *Store) GetEvidenceForDownload(ctx context.Context, evidenceID int64, actor *auth.SessionUser) (executions.EvidenceItem, error) {
	const sql = `
		SELECT ea.id, ea.code, COALESCE(ea.test_execution_id, 0), ea.file_name, ea.content_type,
		       ea.file_size_bytes, ea.storage_key, u.full_name, ea.created_at, d.project_id
		FROM evidence_attachments ea
		JOIN users u ON u.id = ea.uploaded_by
		JOIN defects d ON d.id = ea.defect_id
		WHERE ea.id = $1
	`
	var ev executions.EvidenceItem
	var projectID int64
	err := s.pool.QueryRow(ctx, sql, evidenceID).Scan(
		&ev.ID, &ev.Code, &ev.ExecutionID, &ev.FileName, &ev.ContentType,
		&ev.FileSizeBytes, &ev.StorageKey, &ev.UploadedBy, &ev.CreatedAt, &projectID,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return executions.EvidenceItem{}, ErrEvidenceNotFound
		}
		return executions.EvidenceItem{}, err
	}

	if _, err := s.resolveProjectRole(ctx, projectID, actor); err != nil {
		return executions.EvidenceItem{}, err
	}
	return ev, nil
}

func insertDefectEvidence(ctx context.Context, tx pgx.Tx, defectID int64, ev executions.NewEvidenceInput, actorID int64) error {
	var nextEvNum int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(id), 0) + 2001 FROM evidence_attachments`).Scan(&nextEvNum); err != nil {
		return err
	}
	evCode := fmt.Sprintf("EV-%d", nextEvNum)
	_, err := tx.Exec(ctx, `
		INSERT INTO evidence_attachments (code, defect_id, file_name, content_type, file_size_bytes, storage_key, uploaded_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
	`, evCode, defectID, ev.FileName, ev.ContentType, ev.FileSizeBytes, ev.StorageKey, actorID)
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
			return "", ErrDefectNotFound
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

type rowScanner interface {
	Scan(dest ...any) error
}

func scanDefect(r rowScanner) (Defect, error) {
	var d Defect
	var stepsRaw []byte
	err := r.Scan(
		&d.ID, &d.Code, &d.ProjectID, &d.ProjectCode, &d.ProjectName, &d.TestExecutionID, &d.TestCaseID,
		&d.TestCaseCode, &d.TestCaseTitle,
		&d.Title, &d.Description, &d.ExpectedBehavior, &d.ActualBehavior, &stepsRaw,
		&d.Severity, &d.Priority, &d.Status,
		&d.AssigneeID, &d.AssigneeName, &d.AssigneeInitials, &d.AssigneeTone,
		&d.ReportedBy, &d.ReporterName, &d.CreatedAt, &d.UpdatedAt,
	)
	if err != nil {
		return Defect{}, err
	}
	_ = json.Unmarshal(stepsRaw, &d.ReproductionSteps)
	return d, nil
}

func isValid(val string, allowed []string) bool {
	for _, a := range allowed {
		if a == val {
			return true
		}
	}
	return false
}
