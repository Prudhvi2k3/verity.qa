package reports

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"verity-qa/internal/auth"
)

// Filter holds reporting scope parameters.
type Filter struct {
	ProjectID  int64
	InstanceID int64
	FromDate   *time.Time
	ToDate     *time.Time
}

// ProjectSummary holds aggregated execution and defect metrics per project.
type ProjectSummary struct {
	ProjectID     int64
	ProjectCode   string
	ProjectName   string
	Status        string
	Instances     int
	TotalCases    int
	NotApplicable int
	Passed        int
	Failed        int
	Blocked       int
	InProgress    int
	NotRun        int
	CompletionPct int
	OpenDefects   int
}

// InstanceSummary holds execution breakdown per testing instance.
type InstanceSummary struct {
	InstanceID    int64
	InstanceName  string
	ProjectName   string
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
	CompletionPct int
}

// CountItem represents a named count (severity or status).
type CountItem struct {
	Label string
	Count int
}

// WorkloadItem represents QA engineer execution workload.
type WorkloadItem struct {
	UserID    int64
	FullName  string
	Initials  string
	Tone      string
	Assigned  int
	Completed int
	Passed    int
	Failed    int
}

// DailyTrend represents test execution counts on a given date.
type DailyTrend struct {
	DateLabel string
	Total     int
	Passed    int
	Failed    int
	Blocked   int
}

// ReportData holds all PostgreSQL-backed analytics for /reports.
type ReportData struct {
	ProjectSummaries  []ProjectSummary
	InstanceSummaries []InstanceSummary
	DefectsBySeverity []CountItem
	DefectsByStatus   []CountItem
	Workloads         []WorkloadItem
	Trends            []DailyTrend
	TotalExecuted     int
	TotalPassed       int
	TotalFailed       int
	TotalBlocked      int
	TotalOpenDefects  int
}

// Repository defines reporting queries.
type Repository interface {
	Generate(ctx context.Context, actor *auth.SessionUser, f Filter) (ReportData, error)
}

// Store implements Repository backed by PostgreSQL.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore creates a PostgreSQL-backed reporting store.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Generate computes live project, instance, defect, workload, and trend metrics from PostgreSQL.
func (s *Store) Generate(ctx context.Context, actor *auth.SessionUser, f Filter) (ReportData, error) {
	isAdmin := actor != nil && actor.Role == "admin"
	var actorID int64
	if actor != nil {
		actorID = actor.ID
	}

	var out ReportData

	// 1. Project-wise summary
	const projSQL = `
		WITH latest_exec AS (
			SELECT DISTINCT ON (te.test_instance_case_id)
			       te.test_instance_case_id, te.status
			FROM test_executions te
			WHERE ($3::timestamptz IS NULL OR te.executed_at >= $3)
			  AND ($4::timestamptz IS NULL OR te.executed_at < $4 + INTERVAL '1 day')
			ORDER BY te.test_instance_case_id, te.executed_at DESC, te.id DESC
		),
		proj_cases AS (
			SELECT ti.project_id,
			       COUNT(DISTINCT ti.id) AS instance_count,
			       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') <> 'Not applicable') AS total_cases,
			       COUNT(tic.id) FILTER (WHERE le.status = 'Not applicable') AS not_applicable,
			       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') = 'Passed') AS passed,
			       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') = 'Failed') AS failed,
			       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') = 'Blocked') AS blocked,
			       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') = 'In progress') AS in_prog,
			       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') = 'Not run') AS not_run
			FROM testing_instances ti
			LEFT JOIN test_instance_cases tic ON tic.testing_instance_id = ti.id
			LEFT JOIN latest_exec le ON le.test_instance_case_id = tic.id
			WHERE ($5 = 0 OR ti.id = $5)
			GROUP BY ti.project_id
		),
		proj_defects AS (
			SELECT project_id, COUNT(*) FILTER (WHERE status <> 'Closed') AS open_defects
			FROM defects
			GROUP BY project_id
		)
		SELECT p.id, p.code, p.name, p.status,
		       COALESCE(pc.instance_count, 0),
		       COALESCE(pc.total_cases, 0),
		       COALESCE(pc.not_applicable, 0),
		       COALESCE(pc.passed, 0),
		       COALESCE(pc.failed, 0),
		       COALESCE(pc.blocked, 0),
		       COALESCE(pc.in_prog, 0),
		       COALESCE(pc.not_run, 0),
		       COALESCE(pd.open_defects, 0)
		FROM projects p
		LEFT JOIN proj_cases pc ON pc.project_id = p.id
		LEFT JOIN proj_defects pd ON pd.project_id = p.id
		WHERE ($1 = TRUE OR p.owner_id = $2 OR EXISTS (
		          SELECT 1 FROM project_members pm WHERE pm.project_id = p.id AND pm.user_id = $2
		      ))
		  AND ($6 = 0 OR p.id = $6)
		ORDER BY p.name ASC
	`
	pRows, err := s.pool.Query(ctx, projSQL, isAdmin, actorID, f.FromDate, f.ToDate, f.InstanceID, f.ProjectID)
	if err != nil {
		return ReportData{}, fmt.Errorf("querying project report: %w", err)
	}
	defer pRows.Close()

	for pRows.Next() {
		var ps ProjectSummary
		if err := pRows.Scan(
			&ps.ProjectID, &ps.ProjectCode, &ps.ProjectName, &ps.Status,
			&ps.Instances, &ps.TotalCases, &ps.NotApplicable, &ps.Passed, &ps.Failed,
			&ps.Blocked, &ps.InProgress, &ps.NotRun, &ps.OpenDefects,
		); err != nil {
			return ReportData{}, err
		}
		ps.CompletionPct = coveragePct(ps.Passed+ps.Failed+ps.Blocked, ps.TotalCases, ps.NotApplicable)
		out.ProjectSummaries = append(out.ProjectSummaries, ps)
	}
	if err := pRows.Err(); err != nil {
		return ReportData{}, err
	}

	// 2. Testing-instance summary
	const instSQL = `
		WITH latest_exec AS (
			SELECT DISTINCT ON (te.test_instance_case_id)
			       te.test_instance_case_id, te.status
			FROM test_executions te
			WHERE ($3::timestamptz IS NULL OR te.executed_at >= $3)
			  AND ($4::timestamptz IS NULL OR te.executed_at < $4 + INTERVAL '1 day')
			ORDER BY te.test_instance_case_id, te.executed_at DESC, te.id DESC
		)
		SELECT ti.id, ti.name, p.name, ti.build_version, ti.environment, ti.status,
		       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') <> 'Not applicable'),
		       COUNT(tic.id) FILTER (WHERE le.status = 'Not applicable'),
		       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') = 'Passed'),
		       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') = 'Failed'),
		       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') = 'Blocked'),
		       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') = 'In progress'),
		       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') = 'Not run')
		FROM testing_instances ti
		JOIN projects p ON p.id = ti.project_id
		LEFT JOIN test_instance_cases tic ON tic.testing_instance_id = ti.id
		LEFT JOIN latest_exec le ON le.test_instance_case_id = tic.id
		WHERE ($1 = TRUE OR p.owner_id = $2 OR EXISTS (
		          SELECT 1 FROM project_members pm WHERE pm.project_id = p.id AND pm.user_id = $2
		      ))
		  AND ($5 = 0 OR p.id = $5)
		  AND ($6 = 0 OR ti.id = $6)
		GROUP BY ti.id, ti.name, p.name, ti.build_version, ti.environment, ti.status, ti.updated_at
		ORDER BY ti.updated_at DESC
	`
	iRows, err := s.pool.Query(ctx, instSQL, isAdmin, actorID, f.FromDate, f.ToDate, f.ProjectID, f.InstanceID)
	if err != nil {
		return ReportData{}, fmt.Errorf("querying instance report: %w", err)
	}
	defer iRows.Close()

	for iRows.Next() {
		var is InstanceSummary
		if err := iRows.Scan(
			&is.InstanceID, &is.InstanceName, &is.ProjectName, &is.BuildVersion, &is.Environment, &is.Status,
			&is.TotalCases, &is.NotApplicable, &is.Passed, &is.Failed, &is.Blocked, &is.InProgress, &is.NotRun,
		); err != nil {
			return ReportData{}, err
		}
		is.CompletionPct = coveragePct(is.Passed+is.Failed+is.Blocked, is.TotalCases, is.NotApplicable)
		out.InstanceSummaries = append(out.InstanceSummaries, is)
	}
	if err := iRows.Err(); err != nil {
		return ReportData{}, err
	}

	// 3. Defect statistics by severity & status
	const defSQL = `
		SELECT d.severity, d.status
		FROM defects d
		JOIN projects p ON p.id = d.project_id
		WHERE ($1 = TRUE OR p.owner_id = $2 OR EXISTS (
		          SELECT 1 FROM project_members pm WHERE pm.project_id = p.id AND pm.user_id = $2
		      ))
		  AND ($3 = 0 OR d.project_id = $3)
		  AND ($4::timestamptz IS NULL OR d.created_at >= $4)
		  AND ($5::timestamptz IS NULL OR d.created_at < $5 + INTERVAL '1 day')
	`
	dRows, err := s.pool.Query(ctx, defSQL, isAdmin, actorID, f.ProjectID, f.FromDate, f.ToDate)
	if err != nil {
		return ReportData{}, fmt.Errorf("querying defect report: %w", err)
	}
	defer dRows.Close()

	sevMap := map[string]int{"Critical": 0, "High": 0, "Medium": 0, "Low": 0}
	stMap := map[string]int{"Open": 0, "In progress": 0, "Resolved": 0, "Ready to retest": 0, "Closed": 0, "Reopened": 0}
	for dRows.Next() {
		var sev, st string
		if err := dRows.Scan(&sev, &st); err != nil {
			return ReportData{}, err
		}
		sevMap[sev]++
		stMap[st]++
		if st != "Closed" {
			out.TotalOpenDefects++
		}
	}
	if err := dRows.Err(); err != nil {
		return ReportData{}, err
	}
	for _, s := range []string{"Critical", "High", "Medium", "Low"} {
		out.DefectsBySeverity = append(out.DefectsBySeverity, CountItem{Label: s, Count: sevMap[s]})
	}
	for _, st := range []string{"Open", "In progress", "Resolved", "Ready to retest", "Reopened", "Closed"} {
		out.DefectsByStatus = append(out.DefectsByStatus, CountItem{Label: st, Count: stMap[st]})
	}

	// 4. QA engineer workload
	const workSQL = `
		WITH latest_exec AS (
			SELECT DISTINCT ON (te.test_instance_case_id)
			       te.test_instance_case_id, te.status
			FROM test_executions te
			ORDER BY te.test_instance_case_id, te.executed_at DESC, te.id DESC
		)
		SELECT u.id, u.full_name, u.initials, u.avatar_tone,
		       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') <> 'Not applicable') AS assigned,
		       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') IN ('Passed', 'Failed', 'Blocked')) AS completed,
		       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') = 'Passed') AS passed,
		       COUNT(tic.id) FILTER (WHERE COALESCE(le.status, 'Not run') = 'Failed') AS failed
		FROM test_instance_cases tic
		JOIN testing_instances ti ON ti.id = tic.testing_instance_id
		JOIN projects p ON p.id = ti.project_id
		JOIN users u ON u.id = tic.assignee_id
		LEFT JOIN latest_exec le ON le.test_instance_case_id = tic.id
		WHERE ($1 = TRUE OR p.owner_id = $2 OR EXISTS (
		          SELECT 1 FROM project_members pm WHERE pm.project_id = p.id AND pm.user_id = $2
		      ))
		  AND ($3 = 0 OR p.id = $3)
		  AND ($4 = 0 OR ti.id = $4)
		GROUP BY u.id, u.full_name, u.initials, u.avatar_tone
		ORDER BY assigned DESC, u.full_name ASC
	`
	wRows, err := s.pool.Query(ctx, workSQL, isAdmin, actorID, f.ProjectID, f.InstanceID)
	if err != nil {
		return ReportData{}, fmt.Errorf("querying workload report: %w", err)
	}
	defer wRows.Close()

	for wRows.Next() {
		var w WorkloadItem
		if err := wRows.Scan(&w.UserID, &w.FullName, &w.Initials, &w.Tone, &w.Assigned, &w.Completed, &w.Passed, &w.Failed); err != nil {
			return ReportData{}, err
		}
		out.Workloads = append(out.Workloads, w)
	}
	if err := wRows.Err(); err != nil {
		return ReportData{}, err
	}

	// 5. Execution trends over time
	const trendSQL = `
		SELECT DATE(te.executed_at) AS exec_day,
		       COUNT(*) FILTER (WHERE te.status <> 'Not applicable') AS total,
		       COUNT(*) FILTER (WHERE te.status = 'Passed') AS passed,
		       COUNT(*) FILTER (WHERE te.status = 'Failed') AS failed,
		       COUNT(*) FILTER (WHERE te.status = 'Blocked') AS blocked
		FROM test_executions te
		JOIN test_instance_cases tic ON tic.id = te.test_instance_case_id
		JOIN testing_instances ti ON ti.id = tic.testing_instance_id
		JOIN projects p ON p.id = ti.project_id
		WHERE ($1 = TRUE OR p.owner_id = $2 OR EXISTS (
		          SELECT 1 FROM project_members pm WHERE pm.project_id = p.id AND pm.user_id = $2
		      ))
		  AND ($3 = 0 OR p.id = $3)
		  AND ($4 = 0 OR ti.id = $4)
		  AND ($5::timestamptz IS NULL OR te.executed_at >= $5)
		  AND ($6::timestamptz IS NULL OR te.executed_at < $6 + INTERVAL '1 day')
		GROUP BY exec_day
		ORDER BY exec_day ASC
		LIMIT 14
	`
	tRows, err := s.pool.Query(ctx, trendSQL, isAdmin, actorID, f.ProjectID, f.InstanceID, f.FromDate, f.ToDate)
	if err != nil {
		return ReportData{}, fmt.Errorf("querying execution trends: %w", err)
	}
	defer tRows.Close()

	for tRows.Next() {
		var day time.Time
		var dt DailyTrend
		if err := tRows.Scan(&day, &dt.Total, &dt.Passed, &dt.Failed, &dt.Blocked); err != nil {
			return ReportData{}, err
		}
		dt.DateLabel = day.Format("Jan 2")
		out.Trends = append(out.Trends, dt)
		out.TotalExecuted += dt.Total
		out.TotalPassed += dt.Passed
		out.TotalFailed += dt.Failed
		out.TotalBlocked += dt.Blocked
	}
	return out, tRows.Err()
}

func pct(part, total int) int {
	if total <= 0 || part <= 0 {
		return 0
	}
	return (part * 100) / total
}

func coveragePct(part, applicable, notApplicable int) int {
	if applicable == 0 && notApplicable > 0 {
		return 100
	}
	return pct(part, applicable)
}
