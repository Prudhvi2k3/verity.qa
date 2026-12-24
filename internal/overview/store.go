package overview

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"verity-qa/internal/auth"
)

// Repository loads dashboard metrics and activity from PostgreSQL.
type Repository interface {
	LoadDashboard(ctx context.Context, actor *auth.SessionUser) (DashboardStats, error)
}

// DashboardStats holds PostgreSQL-backed summary metrics for the overview page.
type DashboardStats struct {
	ActiveProjects    int
	ActiveUsers       int
	InProgressRuns    int
	TestCasesCount    int
	OpenDefectsCount  int
	CriticalDefects   int
	HighDefects       int
	MediumDefects     int
	LowDefects        int
	AttentionProjects []AttentionProject
	RecentActivity    []ActivityItem
	ExecutionDays     []ExecutionDay
	ExecutedTotal     int
	PassedTotal       int
	FailedTotal       int
	BlockedTotal      int
	PassRatePct       string
	Upcoming          *UpcomingRelease
}

// Store implements Repository backed by PostgreSQL.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore creates a PostgreSQL-backed overview store.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// LoadDashboard queries project, user, test case, defect, and audit log counts.
func (s *Store) LoadDashboard(ctx context.Context, actor *auth.SessionUser) (DashboardStats, error) {
	var stats DashboardStats
	isAdmin := actor != nil && actor.Role == "admin"
	var actorID int64
	if actor != nil {
		actorID = actor.ID
	}

	var projID int64
	if actor != nil {
		projID = actor.ActiveProjectID
	}

	const countSQL = `
		SELECT
			(SELECT COUNT(*) FROM projects p
			 WHERE p.status <> 'Archived'
			   AND ($3::bigint = 0 OR p.id = $3::bigint)
			   AND ($1 = TRUE OR p.owner_id = $2 OR EXISTS (
			       SELECT 1 FROM project_members pm WHERE pm.project_id = p.id AND pm.user_id = $2
			   ))),
			(SELECT COUNT(*) FROM users WHERE is_active = TRUE),
			(SELECT COUNT(*) FROM testing_instances ti
			 JOIN projects p ON p.id = ti.project_id
			 WHERE ti.status = 'In progress'
			   AND ($3::bigint = 0 OR p.id = $3::bigint)
			   AND ($1 = TRUE OR p.owner_id = $2 OR EXISTS (
			       SELECT 1 FROM project_members pm WHERE pm.project_id = p.id AND pm.user_id = $2
			   ))),
			(SELECT COUNT(*) FROM test_cases tc
			 LEFT JOIN project_test_cases ptc ON ptc.test_case_id = tc.id AND ptc.project_id = $3::bigint
			 WHERE tc.status <> 'Archived'
			   AND (($3::bigint = 0 AND tc.project_id IS NULL) OR ($3::bigint > 0 AND (ptc.project_id IS NOT NULL OR tc.project_id = $3::bigint)))),
			(SELECT COUNT(*) FROM defects WHERE status <> 'Closed' AND ($3::bigint = 0 OR project_id = $3::bigint)),
			(SELECT COUNT(*) FROM defects WHERE status <> 'Closed' AND severity = 'Critical' AND ($3::bigint = 0 OR project_id = $3::bigint)),
			(SELECT COUNT(*) FROM defects WHERE status <> 'Closed' AND severity = 'High' AND ($3::bigint = 0 OR project_id = $3::bigint)),
			(SELECT COUNT(*) FROM defects WHERE status <> 'Closed' AND severity = 'Medium' AND ($3::bigint = 0 OR project_id = $3::bigint)),
			(SELECT COUNT(*) FROM defects WHERE status <> 'Closed' AND severity = 'Low' AND ($3::bigint = 0 OR project_id = $3::bigint))
	`
	if err := s.pool.QueryRow(ctx, countSQL, isAdmin, actorID, projID).Scan(
		&stats.ActiveProjects,
		&stats.ActiveUsers,
		&stats.InProgressRuns,
		&stats.TestCasesCount,
		&stats.OpenDefectsCount,
		&stats.CriticalDefects,
		&stats.HighDefects,
		&stats.MediumDefects,
		&stats.LowDefects,
	); err != nil {
		return DashboardStats{}, fmt.Errorf("loading overview counts: %w", err)
	}

	const attentionSQL = `
		SELECT p.id, p.code, p.name, p.status
		FROM projects p
		WHERE p.status IN ('At risk', 'Active', 'On hold')
		  AND ($3::bigint = 0 OR p.id = $3::bigint)
		  AND ($1 = TRUE OR p.owner_id = $2 OR EXISTS (
		      SELECT 1 FROM project_members pm WHERE pm.project_id = p.id AND pm.user_id = $2
		  ))
		ORDER BY (p.status = 'At risk') DESC, p.updated_at DESC
		LIMIT 4
	`
	pRows, err := s.pool.Query(ctx, attentionSQL, isAdmin, actorID, projID)
	if err != nil {
		return DashboardStats{}, fmt.Errorf("loading attention projects: %w", err)
	}
	defer pRows.Close()

	for pRows.Next() {
		var id int64
		var code, name, status string
		if err := pRows.Scan(&id, &code, &name, &status); err != nil {
			return DashboardStats{}, fmt.Errorf("scanning attention project: %w", err)
		}
		reason := code + " · Active in portfolio"
		progress := 100
		if status == "At risk" {
			reason = code + " · Marked at risk"
			progress = 65
		} else if status == "On hold" {
			reason = code + " · On hold"
			progress = 40
		}
		stats.AttentionProjects = append(stats.AttentionProjects, AttentionProject{
			ID:       code,
			Name:     name,
			Reason:   reason,
			Status:   status,
			Progress: progress,
			Href:     "/projects/" + strconv.FormatInt(id, 10),
		})
	}
	if err := pRows.Err(); err != nil {
		return DashboardStats{}, err
	}

	const activitySQL = `
		SELECT COALESCE(u.initials, 'SY'), COALESCE(u.full_name, 'System'),
		       COALESCE(u.avatar_tone, 'indigo'), a.action, a.summary, a.created_at
		FROM audit_logs a
		LEFT JOIN users u ON u.id = a.actor_id
		WHERE ($3::bigint = 0 OR a.project_id = $3::bigint)
		  AND ($1 = TRUE OR a.project_id IS NULL OR EXISTS (
		      SELECT 1 FROM project_members pm WHERE pm.project_id = a.project_id AND pm.user_id = $2
		  ))
		ORDER BY a.created_at DESC
		LIMIT 6
	`
	aRows, err := s.pool.Query(ctx, activitySQL, isAdmin, actorID, projID)
	if err != nil {
		return DashboardStats{}, fmt.Errorf("loading recent activity: %w", err)
	}
	defer aRows.Close()

	for aRows.Next() {
		var initials, name, tone, action, summary string
		var createdAt time.Time
		if err := aRows.Scan(&initials, &name, &tone, &action, &summary, &createdAt); err != nil {
			return DashboardStats{}, fmt.Errorf("scanning activity row: %w", err)
		}
		stats.RecentActivity = append(stats.RecentActivity, ActivityItem{
			Initials: initials,
			Name:     name,
			Action:   action,
			Target:   summary,
			Detail:   "Audit event",
			Time:     createdAt.Format("Jan 2, 15:04"),
			Tone:     tone,
		})
	}
	if err := aRows.Err(); err != nil {
		return DashboardStats{}, err
	}

	// 7-day execution health from test_executions
	const execHealthSQL = `
		WITH days AS (
			SELECT generate_series(CURRENT_DATE - INTERVAL '6 days', CURRENT_DATE, INTERVAL '1 day')::date AS d
		),
		agg AS (
			SELECT DATE(te.executed_at) AS d,
			       COUNT(*) FILTER (WHERE te.status <> 'Not applicable') AS total,
			       COUNT(*) FILTER (WHERE te.status = 'Passed') AS passed,
			       COUNT(*) FILTER (WHERE te.status = 'Failed') AS failed,
			       COUNT(*) FILTER (WHERE te.status = 'Blocked') AS blocked
			FROM test_executions te
			JOIN test_instance_cases tic ON tic.id = te.test_instance_case_id
			JOIN testing_instances ti ON ti.id = tic.testing_instance_id
			JOIN projects p ON p.id = ti.project_id
			WHERE te.executed_at >= CURRENT_DATE - INTERVAL '6 days'
			  AND ($3::bigint = 0 OR p.id = $3::bigint)
			  AND ($1 = TRUE OR p.owner_id = $2 OR EXISTS (
			      SELECT 1 FROM project_members pm WHERE pm.project_id = p.id AND pm.user_id = $2
			  ))
			GROUP BY DATE(te.executed_at)
		)
		SELECT to_char(days.d, 'Dy'),
		       COALESCE(agg.total, 0),
		       COALESCE(agg.passed, 0),
		       COALESCE(agg.failed, 0),
		       COALESCE(agg.blocked, 0)
		FROM days
		LEFT JOIN agg ON agg.d = days.d
		ORDER BY days.d ASC
	`
	eRows, err := s.pool.Query(ctx, execHealthSQL, isAdmin, actorID, projID)
	if err != nil {
		return DashboardStats{}, fmt.Errorf("loading 7-day execution health: %w", err)
	}
	defer eRows.Close()

	for eRows.Next() {
		var label string
		var tot, p, f, b int
		if err := eRows.Scan(&label, &tot, &p, &f, &b); err != nil {
			return DashboardStats{}, err
		}
		stats.ExecutedTotal += tot
		stats.PassedTotal += p
		stats.FailedTotal += f
		stats.BlockedTotal += b
		var pPct, fPct, bPct int
		if tot > 0 {
			pPct = (p * 100) / tot
			fPct = (f * 100) / tot
			bPct = (b * 100) / tot
		}
		stats.ExecutionDays = append(stats.ExecutionDays, ExecutionDay{
			Day: label, Passed: pPct, Failed: fPct, Blocked: bPct,
		})
	}
	if err := eRows.Err(); err != nil {
		return DashboardStats{}, err
	}
	if stats.ExecutedTotal > 0 {
		stats.PassRatePct = fmt.Sprintf("%.1f%%", float64(stats.PassedTotal)*100.0/float64(stats.ExecutedTotal))
	} else {
		stats.PassRatePct = "0.0%"
	}

	// Next upcoming testing instance with target_date
	const upcomingSQL = `
		SELECT ti.id, ti.target_date, p.name, COALESCE(NULLIF(ti.build_version, ''), ti.name),
		       u.full_name, COALESCE(NULLIF(ti.environment, ''), 'QA'), ti.status
		FROM testing_instances ti
		JOIN projects p ON p.id = ti.project_id
		JOIN users u ON u.id = ti.owner_id
		WHERE ti.target_date IS NOT NULL AND ti.status <> 'Completed'
		  AND ($3::bigint = 0 OR p.id = $3::bigint)
		  AND ($1 = TRUE OR p.owner_id = $2 OR EXISTS (
		      SELECT 1 FROM project_members pm WHERE pm.project_id = p.id AND pm.user_id = $2
		  ))
		ORDER BY ti.target_date ASC
		LIMIT 1
	`
	var instID int64
	var targetDate time.Time
	var projName, version, ownerName, env, st string
	if err := s.pool.QueryRow(ctx, upcomingSQL, isAdmin, actorID, projID).Scan(&instID, &targetDate, &projName, &version, &ownerName, &env, &st); err == nil {
		stats.Upcoming = &UpcomingRelease{
			Month:       targetDate.Format("Jan"),
			Day:         targetDate.Format("2"),
			Project:     projName,
			Version:     version,
			Owner:       ownerName,
			Environment: env,
			Status:      st,
			Href:        "/executions/" + strconv.FormatInt(instID, 10),
		}
	}

	return stats, nil
}
