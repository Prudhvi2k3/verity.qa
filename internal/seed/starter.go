package seed

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"verity-qa/internal/auth"
	"verity-qa/internal/library"
	"verity-qa/internal/users"
)

// EnsureDefaultAdmin creates an initial administrator account if the users table is empty.
// Uses DEFAULT_ADMIN_EMAIL / DEFAULT_ADMIN_NAME / DEFAULT_ADMIN_PASSWORD when set, or generates
// a one-time random password and logs it to stdout on first boot.
func EnsureDefaultAdmin(ctx context.Context, pool *pgxpool.Pool) error {
	if pool == nil {
		return nil
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}

	email := strings.TrimSpace(os.Getenv("DEFAULT_ADMIN_EMAIL"))
	if email == "" {
		email = "admin@verity.qa"
	}
	name := strings.TrimSpace(os.Getenv("DEFAULT_ADMIN_NAME"))
	if name == "" {
		name = "Verity Admin"
	}
	password := os.Getenv("DEFAULT_ADMIN_PASSWORD")
	generated := false
	if password == "" {
		tok, err := auth.GenerateRandomToken()
		if err != nil {
			return err
		}
		password = tok[:12]
		generated = true
	}

	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}

	if _, err := pool.Exec(ctx, `
		INSERT INTO users (email, full_name, initials, avatar_tone, role, is_active, password_hash)
		VALUES ($1, $2, $3, 'indigo', 'admin', TRUE, $4)
		ON CONFLICT (email) DO NOTHING
	`, email, name, users.ComputeInitials(name), hash); err != nil {
		return fmt.Errorf("creating default administrator: %w", err)
	}

	if generated {
		log.Printf("created default administrator: email=%s password=%s (change after login or set DEFAULT_ADMIN_PASSWORD)", email, password)
	} else {
		log.Printf("created default administrator: email=%s (from DEFAULT_ADMIN_PASSWORD)", email)
	}
	return nil
}

// EnsureStarterWorkspace seeds the 12 generalized reusable test cases and,
// when no projects exist yet, creates a complete Sample Web Application (Tour)
// project with testing instances, executions, defects, requirements, and a release
// assessment so first-time users can explore every module immediately.
func EnsureStarterWorkspace(ctx context.Context, pool *pgxpool.Pool) error {
	if pool == nil {
		return nil
	}

	if err := EnsureDefaultAdmin(ctx, pool); err != nil {
		return fmt.Errorf("seeding default admin: %w", err)
	}

	if err := library.EnsureDefaultTestCases(ctx, pool); err != nil {
		return fmt.Errorf("seeding default test cases: %w", err)
	}

	var projCount int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM projects`).Scan(&projCount); err != nil {
		return err
	}
	if projCount > 0 {
		return nil
	}

	var adminID int64
	err := pool.QueryRow(ctx, `SELECT id FROM users ORDER BY (role = 'admin') DESC, id ASC LIMIT 1`).Scan(&adminID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // Wait until at least one user exists.
		}
		return err
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// 1. Sample Tour Project
	var projID int64
	err = tx.QueryRow(ctx, `
		INSERT INTO projects (code, name, description, owner_id, status, initials, avatar_tone)
		VALUES ('PRJ-001', 'Sample Web Application (Tour)',
		        'Example onboarding project demonstrating testing instances, execution history, defects, traceability, and release readiness.',
		        $1, 'At risk', 'SW', 'indigo')
		ON CONFLICT (code) DO NOTHING
		RETURNING id
	`, adminID).Scan(&projID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		return fmt.Errorf("seeding tour project: %w", err)
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO project_members (project_id, user_id, project_role) VALUES ($1, $2, 'project_owner') ON CONFLICT DO NOTHING`,
		projID, adminID,
	); err != nil {
		return err
	}

	// Look up seeded test case IDs and their v1 version IDs.
	tcVerMap := make(map[string]struct {
		TCID  int64
		VerID int64
	})
	rows, err := tx.Query(ctx, `
		SELECT tc.code, tc.id, v.id
		FROM test_cases tc
		JOIN test_case_versions v ON v.test_case_id = tc.id AND v.version_number = tc.current_version_number
		WHERE tc.code LIKE 'TC-10%'
		ORDER BY tc.code ASC
	`)
	if err != nil {
		return err
	}
	for rows.Next() {
		var code string
		var tcID, verID int64
		if err := rows.Scan(&code, &tcID, &verID); err != nil {
			rows.Close()
			return err
		}
		tcVerMap[code] = struct {
			TCID  int64
			VerID int64
		}{TCID: tcID, VerID: verID}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	// 2. Two Testing Instances (one Completed Smoke, one In Progress Regression)
	now := time.Now().UTC()
	targetDate := now.AddDate(0, 0, 5)

	var smokeID int64
	if err := tx.QueryRow(ctx, `
		INSERT INTO testing_instances (project_id, name, description, build_version, environment, cycle_label, owner_id, status, started_at, completed_at)
		VALUES ($1, 'Sprint 1 · Smoke & Auth', 'Initial smoke verification on authentication and health endpoints.',
		        '1.0.0-rc.2', 'Staging', 'Smoke · Round 1', $2, 'Completed', $3, $4)
		RETURNING id
	`, projID, adminID, now.Add(-48*time.Hour), now.Add(-24*time.Hour)).Scan(&smokeID); err != nil {
		return err
	}

	var regID int64
	if err := tx.QueryRow(ctx, `
		INSERT INTO testing_instances (project_id, name, description, build_version, environment, cycle_label, owner_id, status, target_date, started_at)
		VALUES ($1, 'Sprint 1 · Core Regression', 'Full regression cycle covering RBAC, forms, versioning, and exports.',
		        '1.0.0-rc.3', 'Staging', 'Regression · Round 1', $2, 'In progress', $3, $4)
		RETURNING id
	`, projID, adminID, targetDate, now.Add(-12*time.Hour)).Scan(&regID); err != nil {
		return err
	}

	// Assign cases & record realistic executions in Smoke
	smokeCodes := []string{"TC-1001", "TC-1002", "TC-1012"}
	for idx, code := range smokeCodes {
		pair, ok := tcVerMap[code]
		if !ok {
			continue
		}
		var ticID int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO test_instance_cases (testing_instance_id, test_case_id, test_case_version_id, assignee_id, display_order)
			VALUES ($1, $2, $3, $4, $5) RETURNING id
		`, smokeID, pair.TCID, pair.VerID, adminID, idx+1).Scan(&ticID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO project_test_cases (project_id, test_case_id, added_by)
			VALUES ($1, $2, $3) ON CONFLICT DO NOTHING
		`, projID, pair.TCID, adminID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO test_executions (test_instance_case_id, test_case_version_id, executed_by, status, actual_result, notes, executed_at)
			VALUES ($1, $2, $3, 'Passed', 'Verified expected behavior on Staging.', 'Automated + manual check passed.', $4)
		`, ticID, pair.VerID, adminID, now.Add(-36*time.Hour)); err != nil {
			return err
		}
	}

	// Assign cases & record mixed executions in Regression
	type regSpec struct {
		Code   string
		Status string
		Actual string
		Notes  string
	}
	regSpecs := []regSpec{
		{Code: "TC-1003", Status: "Passed", Actual: "Deactivated user login returned 403.", Notes: "Session rejected cleanly."},
		{Code: "TC-1004", Status: "Passed", Actual: "Non-admin user received 403 Forbidden.", Notes: "Verified server-side RBAC."},
		{Code: "TC-1005", Status: "Failed", Actual: "Form submitted with whitespace-only name instead of showing validation error.", Notes: "Linked to BUG-461."},
		{Code: "TC-1007", Status: "Blocked", Actual: "Blocked pending fix for whitespace validation.", Notes: "Retest after BUG-461 is resolved."},
		{Code: "TC-1008", Status: "In progress", Actual: "Create and edit verified; testing archive/restore next.", Notes: "In progress."},
		{Code: "TC-1011", Status: "Not run", Actual: "", Notes: ""},
	}
	var failedExecID int64
	for idx, spec := range regSpecs {
		pair, ok := tcVerMap[spec.Code]
		if !ok {
			continue
		}
		var ticID int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO test_instance_cases (testing_instance_id, test_case_id, test_case_version_id, assignee_id, display_order)
			VALUES ($1, $2, $3, $4, $5) RETURNING id
		`, regID, pair.TCID, pair.VerID, adminID, idx+1).Scan(&ticID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO project_test_cases (project_id, test_case_id, added_by)
			VALUES ($1, $2, $3) ON CONFLICT DO NOTHING
		`, projID, pair.TCID, adminID); err != nil {
			return err
		}
		if spec.Status == "Not run" {
			continue
		}
		var execID int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO test_executions (test_instance_case_id, test_case_version_id, executed_by, status, actual_result, notes, executed_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7) RETURNING id
		`, ticID, pair.VerID, adminID, spec.Status, spec.Actual, spec.Notes, now.Add(-2*time.Hour)).Scan(&execID); err != nil {
			return err
		}
		if spec.Status == "Failed" {
			failedExecID = execID
		}
	}

	// 3. Example Defects
	if pair, ok := tcVerMap["TC-1005"]; ok {
		stepsJSON, _ := json.Marshal([]string{
			"Open the entity creation modal.",
			"Enter spaces only ('   ') in the required name field.",
			"Click Submit.",
		})
		var execPtr *int64
		if failedExecID > 0 {
			execPtr = &failedExecID
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO defects (code, project_id, test_execution_id, test_case_id, title, description,
			                     expected_behavior, actual_behavior, reproduction_steps,
			                     severity, priority, status, assignee_id, reported_by)
			VALUES ('BUG-461', $1, $2, $3, 'Whitespace-only input bypasses mandatory field check',
			        'Sample defect demonstrating linkage between a failed execution, a test case, and release readiness.',
			        'Validation rejects whitespace-only values with HTTP 422.',
			        'Form accepted whitespace input before trimming.',
			        $4, 'High', 'P1', 'Open', $5, $5)
			ON CONFLICT (code) DO NOTHING
		`, projID, execPtr, pair.TCID, stepsJSON, adminID); err != nil {
			return err
		}
	}

	// 4. Example Requirements & Traceability
	reqDefs := []struct {
		Code  string
		Title string
		Desc  string
		Pri   string
		TCs   []string
	}{
		{"REQ-101", "Secure user authentication", "Users authenticate with valid credentials and receive generic errors on failure.", "Critical", []string{"TC-1001", "TC-1002", "TC-1003"}},
		{"REQ-102", "Role-based access control", "Protected routes enforce server-side authorization.", "Critical", []string{"TC-1004"}},
		{"REQ-103", "Input validation & integrity", "Forms validate mandatory fields and prevent duplicate identifiers.", "High", []string{"TC-1005", "TC-1006"}},
		{"REQ-104", "Audit trail & compliance", "All administrative and QA mutations are recorded in audit history.", "Medium", nil},
	}
	for _, rd := range reqDefs {
		var reqID int64
		err := tx.QueryRow(ctx, `
			INSERT INTO requirements (project_id, code, title, description, priority, status, created_by)
			VALUES ($1, $2, $3, $4, $5, 'Active', $6)
			ON CONFLICT (project_id, code) DO NOTHING
			RETURNING id
		`, projID, rd.Code, rd.Title, rd.Desc, rd.Pri, adminID).Scan(&reqID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			return err
		}
		for _, tcCode := range rd.TCs {
			if pair, ok := tcVerMap[tcCode]; ok {
				_, _ = tx.Exec(ctx,
					`INSERT INTO requirement_test_cases (requirement_id, test_case_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
					reqID, pair.TCID,
				)
			}
		}
	}

	// 5. Example Release Assessment
	var relID int64
	if err := tx.QueryRow(ctx, `
		INSERT INTO releases (project_id, version, title, description, target_date, created_by)
		VALUES ($1, '1.0.0-rc.1', 'Initial Release Candidate (Tour)',
		        'Sample release assessment demonstrating live readiness gates and defect blockers.',
		        $2, $3)
		ON CONFLICT (project_id, version) DO NOTHING
		RETURNING id
	`, projID, targetDate, adminID).Scan(&relID); err == nil && relID > 0 {
		_, _ = tx.Exec(ctx,
			`INSERT INTO release_testing_instances (release_id, testing_instance_id) VALUES ($1, $2), ($1, $3) ON CONFLICT DO NOTHING`,
			relID, smokeID, regID,
		)
	}

	// 6. Audit Log entries for Overview Recent Activity
	_, _ = tx.Exec(ctx, `
		INSERT INTO audit_logs (actor_id, project_id, entity_type, entity_id, action, summary)
		VALUES ($1, $2, 'project', $2, 'seeded', 'Initialized Sample Web Application (Tour) workspace')
	`, adminID, projID)

	return tx.Commit(ctx)
}
