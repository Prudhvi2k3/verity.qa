package excel

import (
	"context"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/xuri/excelize/v2"

	"verity-qa/internal/auth"
	"verity-qa/internal/users"
)

// BulkSummary reports counts for quick CSV/XLSX bulk imports.
type BulkSummary struct {
	Target  string
	Created int
	Skipped int
}

// ReadTabularRows reads rows from either a .csv or the first sheet of an .xlsx file.
func ReadTabularRows(filename string, r io.Reader) ([][]string, error) {
	ext := strings.ToLower(filepath.Ext(filename))
	switch ext {
	case ".csv":
		cr := csv.NewReader(r)
		cr.FieldsPerRecord = -1
		return cr.ReadAll()
	case ".xlsx":
		wb, err := excelize.OpenReader(r)
		if err != nil {
			return nil, fmt.Errorf("opening .xlsx file: %w", err)
		}
		defer func() { _ = wb.Close() }()
		sheets := wb.GetSheetList()
		if len(sheets) == 0 {
			return nil, errors.New("workbook has no sheets")
		}
		return wb.GetRows(sheets[0])
	default:
		return nil, errors.New("unsupported file format; upload a .csv or .xlsx file")
	}
}

// BulkImportUsers validates and imports users:
// Columns: full_name, email, role, initial_password, avatar_tone
func BulkImportUsers(ctx context.Context, pool *pgxpool.Pool, rows [][]string, actor *auth.SessionUser) (BulkSummary, []ValidationError, error) {
	if len(rows) < 2 {
		return BulkSummary{}, []ValidationError{{Sheet: "Bulk Users", Row: 1, Column: "A", Message: "File must include a header row and at least one data row"}}, ErrValidationFailed
	}

	var errs []ValidationError
	type parsedUser struct {
		FullName, Email, Role, Password, Tone string
	}
	var valid []parsedUser

	for i := 1; i < len(rows); i++ {
		row := rows[i]
		if isRowEmpty(row) {
			continue
		}
		rowNum := i + 1
		name := strings.TrimSpace(safeIdx(row, 0))
		email := strings.TrimSpace(safeIdx(row, 1))
		role := strings.TrimSpace(safeIdx(row, 2))
		pw := safeIdx(row, 3)
		tone := strings.TrimSpace(safeIdx(row, 4))
		if tone == "" {
			tone = "indigo"
		}
		if name == "" {
			errs = append(errs, ValidationError{Sheet: "Bulk Users", Row: rowNum, Column: "A (full_name)", Message: "Full name is required"})
		}
		if email == "" || !strings.Contains(email, "@") {
			errs = append(errs, ValidationError{Sheet: "Bulk Users", Row: rowNum, Column: "B (email)", Message: "Valid email is required"})
		}
		if role == "" {
			role = "qa_engineer"
		}
		if !users.IsValidRole(role) {
			errs = append(errs, ValidationError{Sheet: "Bulk Users", Row: rowNum, Column: "C (role)", Message: fmt.Sprintf("Invalid role %q", role)})
		}
		if len(pw) < 8 {
			errs = append(errs, ValidationError{Sheet: "Bulk Users", Row: rowNum, Column: "D (initial_password)", Message: "Password must be at least 8 characters"})
		}
		valid = append(valid, parsedUser{FullName: name, Email: email, Role: role, Password: pw, Tone: tone})
	}

	if len(errs) > 0 {
		return BulkSummary{}, errs, ErrValidationFailed
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return BulkSummary{}, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	sum := BulkSummary{Target: "users"}
	for _, r := range valid {
		var exists int64
		err := tx.QueryRow(ctx, `SELECT id FROM users WHERE LOWER(email) = LOWER($1)`, r.Email).Scan(&exists)
		if err == nil {
			sum.Skipped++
			continue
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return BulkSummary{}, nil, err
		}

		hash, err := auth.HashPassword(r.Password)
		if err != nil {
			return BulkSummary{}, nil, err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO users (email, full_name, initials, avatar_tone, role, is_active, password_hash)
			VALUES ($1, $2, $3, $4, $5, TRUE, $6)
		`, r.Email, r.FullName, users.ComputeInitials(r.FullName), r.Tone, r.Role, hash); err != nil {
			return BulkSummary{}, nil, err
		}
		sum.Created++
	}

	if err := tx.Commit(ctx); err != nil {
		return BulkSummary{}, nil, err
	}
	return sum, nil, nil
}

// BulkImportProjects validates and imports projects:
// Columns: code, name, description, owner_email, status
func BulkImportProjects(ctx context.Context, pool *pgxpool.Pool, rows [][]string, actor *auth.SessionUser) (BulkSummary, []ValidationError, error) {
	if len(rows) < 2 {
		return BulkSummary{}, []ValidationError{{Sheet: "Bulk Projects", Row: 1, Column: "A", Message: "File must include a header row and at least one data row"}}, ErrValidationFailed
	}

	var errs []ValidationError
	type parsedProj struct {
		Code, Name, Description, OwnerEmail, Status string
	}
	var valid []parsedProj

	for i := 1; i < len(rows); i++ {
		row := rows[i]
		if isRowEmpty(row) {
			continue
		}
		rowNum := i + 1
		name := strings.TrimSpace(safeIdx(row, 1))
		if name == "" {
			errs = append(errs, ValidationError{Sheet: "Bulk Projects", Row: rowNum, Column: "B (name)", Message: "Project name is required"})
		}
		ownerEmail := strings.TrimSpace(safeIdx(row, 3))
		st := strings.TrimSpace(safeIdx(row, 4))
		// Backwards-compatible 4-col format (code, name, description, status) if col 4 is empty & col 3 is a status.
		if st == "" && (ownerEmail == "Active" || ownerEmail == "At risk" || ownerEmail == "On hold" || ownerEmail == "Completed" || ownerEmail == "Archived") {
			st = ownerEmail
			ownerEmail = ""
		}
		if st == "" {
			st = "Active"
		}
		if st != "Active" && st != "At risk" && st != "On hold" && st != "Completed" && st != "Archived" {
			errs = append(errs, ValidationError{Sheet: "Bulk Projects", Row: rowNum, Column: "E (status)", Message: fmt.Sprintf("Invalid status %q", st)})
		}
		valid = append(valid, parsedProj{
			Code:        strings.TrimSpace(strings.ToUpper(safeIdx(row, 0))),
			Name:        name,
			Description: strings.TrimSpace(safeIdx(row, 2)),
			OwnerEmail:  ownerEmail,
			Status:      st,
		})
	}

	if len(errs) > 0 {
		return BulkSummary{}, errs, ErrValidationFailed
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return BulkSummary{}, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	sum := BulkSummary{Target: "projects"}
	for _, r := range valid {
		code := r.Code
		if code != "" {
			var exists int64
			err := tx.QueryRow(ctx, `SELECT id FROM projects WHERE code = $1`, code).Scan(&exists)
			if err == nil {
				sum.Skipped++
				continue
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return BulkSummary{}, nil, err
			}
		} else {
			var nextNum int64
			if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(id), 0) + 1 FROM projects`).Scan(&nextNum); err != nil {
				return BulkSummary{}, nil, err
			}
			code = fmt.Sprintf("PRJ-%03d", nextNum)
		}

		ownerID := actor.ID
		if r.OwnerEmail != "" {
			_ = tx.QueryRow(ctx, `SELECT id FROM users WHERE LOWER(email) = LOWER($1)`, r.OwnerEmail).Scan(&ownerID)
		}

		var projID int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO projects (code, name, description, owner_id, status, initials, avatar_tone)
			VALUES ($1, $2, $3, $4, $5, $6, 'indigo') RETURNING id
		`, code, r.Name, r.Description, ownerID, r.Status, users.ComputeInitials(r.Name)).Scan(&projID); err != nil {
			return BulkSummary{}, nil, err
		}

		if _, err := tx.Exec(ctx,
			`INSERT INTO project_members (project_id, user_id, project_role) VALUES ($1, $2, 'project_owner') ON CONFLICT DO NOTHING`,
			projID, ownerID,
		); err != nil {
			return BulkSummary{}, nil, err
		}
		sum.Created++
	}

	if err := tx.Commit(ctx); err != nil {
		return BulkSummary{}, nil, err
	}
	return sum, nil, nil
}

// BulkImportMembers validates and assigns users to projects:
// Columns: project_code, user_email, project_role
func BulkImportMembers(ctx context.Context, pool *pgxpool.Pool, rows [][]string) (BulkSummary, []ValidationError, error) {
	if len(rows) < 2 {
		return BulkSummary{}, []ValidationError{{Sheet: "Bulk Members", Row: 1, Column: "A", Message: "File must include a header row and at least one data row"}}, ErrValidationFailed
	}

	var errs []ValidationError
	type parsedMem struct {
		ProjectCode, UserEmail, Role string
	}
	var valid []parsedMem
	allowed := map[string]bool{"project_owner": true, "qa_lead": true, "qa_engineer": true, "developer": true, "viewer": true}

	for i := 1; i < len(rows); i++ {
		row := rows[i]
		if isRowEmpty(row) {
			continue
		}
		rowNum := i + 1
		pCode := strings.TrimSpace(strings.ToUpper(safeIdx(row, 0)))
		email := strings.TrimSpace(safeIdx(row, 1))
		role := strings.TrimSpace(safeIdx(row, 2))
		if role == "" {
			role = "qa_engineer"
		}
		if pCode == "" {
			errs = append(errs, ValidationError{Sheet: "Bulk Members", Row: rowNum, Column: "A (project_code)", Message: "Project code is required"})
		}
		if email == "" {
			errs = append(errs, ValidationError{Sheet: "Bulk Members", Row: rowNum, Column: "B (user_email)", Message: "User email is required"})
		}
		if !allowed[role] {
			errs = append(errs, ValidationError{Sheet: "Bulk Members", Row: rowNum, Column: "C (project_role)", Message: fmt.Sprintf("Invalid project role %q", role)})
		}
		valid = append(valid, parsedMem{ProjectCode: pCode, UserEmail: email, Role: role})
	}
	if len(errs) > 0 {
		return BulkSummary{}, errs, ErrValidationFailed
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return BulkSummary{}, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	sum := BulkSummary{Target: "project members"}
	for _, r := range valid {
		var projID, userID int64
		if err := tx.QueryRow(ctx, `SELECT id FROM projects WHERE code = $1`, r.ProjectCode).Scan(&projID); err != nil {
			sum.Skipped++
			continue
		}
		if err := tx.QueryRow(ctx, `SELECT id FROM users WHERE LOWER(email) = LOWER($1)`, r.UserEmail).Scan(&userID); err != nil {
			sum.Skipped++
			continue
		}
		tag, err := tx.Exec(ctx,
			`INSERT INTO project_members (project_id, user_id, project_role) VALUES ($1, $2, $3) ON CONFLICT (project_id, user_id) DO NOTHING`,
			projID, userID, r.Role,
		)
		if err != nil {
			return BulkSummary{}, nil, err
		}
		if tag.RowsAffected() > 0 {
			sum.Created++
		} else {
			sum.Skipped++
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return BulkSummary{}, nil, err
	}
	return sum, nil, nil
}

// BulkImportTestCases validates and imports test cases from tabular rows:
// Columns: code, title, category, module, priority, status, preconditions, inputs, steps, expected_result
func BulkImportTestCases(ctx context.Context, pool *pgxpool.Pool, rows [][]string, actor *auth.SessionUser) (BulkSummary, []ValidationError, error) {
	if len(rows) < 2 {
		return BulkSummary{}, []ValidationError{{Sheet: "Bulk Test Cases", Row: 1, Column: "A", Message: "File must include a header row and at least one data row"}}, ErrValidationFailed
	}

	var errs []ValidationError
	type parsedRow struct {
		Code, Title, Category, Module, Priority, Status, Preconditions, Inputs, Steps, Expected string
	}
	var valid []parsedRow

	for i := 1; i < len(rows); i++ {
		row := rows[i]
		if isRowEmpty(row) {
			continue
		}
		rowNum := i + 1
		title := strings.TrimSpace(safeIdx(row, 1))
		if title == "" {
			errs = append(errs, ValidationError{Sheet: "Bulk Test Cases", Row: rowNum, Column: "B (title)", Message: "Title is required"})
		}
		steps := strings.TrimSpace(safeIdx(row, 8))
		if steps == "" {
			errs = append(errs, ValidationError{Sheet: "Bulk Test Cases", Row: rowNum, Column: "I (steps)", Message: "Steps are required (separate steps with ; or newline)"})
		}
		expected := strings.TrimSpace(safeIdx(row, 9))
		if expected == "" {
			errs = append(errs, ValidationError{Sheet: "Bulk Test Cases", Row: rowNum, Column: "J (expected_result)", Message: "Expected result is required"})
		}

		pri := strings.TrimSpace(safeIdx(row, 4))
		if pri == "" {
			pri = "Medium"
		}
		if pri != "Critical" && pri != "High" && pri != "Medium" && pri != "Low" {
			errs = append(errs, ValidationError{Sheet: "Bulk Test Cases", Row: rowNum, Column: "E (priority)", Message: fmt.Sprintf("Invalid priority %q", pri)})
		}

		st := strings.TrimSpace(safeIdx(row, 5))
		if st == "" {
			st = "Approved"
		}
		if st != "Draft" && st != "In review" && st != "Approved" && st != "Archived" {
			errs = append(errs, ValidationError{Sheet: "Bulk Test Cases", Row: rowNum, Column: "F (status)", Message: fmt.Sprintf("Invalid status %q", st)})
		}

		cat := strings.TrimSpace(safeIdx(row, 2))
		if cat == "" {
			cat = "Core workflows"
		}

		valid = append(valid, parsedRow{
			Code:          strings.TrimSpace(strings.ToUpper(safeIdx(row, 0))),
			Title:         title,
			Category:      cat,
			Module:        strings.TrimSpace(safeIdx(row, 3)),
			Priority:      pri,
			Status:        st,
			Preconditions: strings.TrimSpace(safeIdx(row, 6)),
			Inputs:        strings.TrimSpace(safeIdx(row, 7)),
			Steps:         steps,
			Expected:      expected,
		})
	}

	if len(errs) > 0 {
		return BulkSummary{}, errs, ErrValidationFailed
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return BulkSummary{}, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	sum := BulkSummary{Target: "test cases"}
	for _, r := range valid {
		code := r.Code
		if code != "" {
			var exists int64
			err := tx.QueryRow(ctx, `SELECT id FROM test_cases WHERE code = $1`, code).Scan(&exists)
			if err == nil {
				sum.Skipped++
				continue
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return BulkSummary{}, nil, err
			}
		} else {
			var nextNum int64
			if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(id), 0) + 2048 FROM test_cases`).Scan(&nextNum); err != nil {
				return BulkSummary{}, nil, err
			}
			code = fmt.Sprintf("TC-%d", nextNum)
		}

		var catID int64
		if err := tx.QueryRow(ctx,
			`INSERT INTO test_categories (name, description) VALUES ($1, '')
			 ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name RETURNING id`,
			r.Category,
		).Scan(&catID); err != nil {
			return BulkSummary{}, nil, err
		}

		var tcID int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO test_cases (code, category_id, module, priority, status, current_version_number, created_by, updated_by)
			VALUES ($1, $2, $3, $4, $5, 1, $6, $6) RETURNING id
		`, code, catID, r.Module, r.Priority, r.Status, actor.ID).Scan(&tcID); err != nil {
			return BulkSummary{}, nil, err
		}

		rawSteps := strings.ReplaceAll(r.Steps, ";", "\n")
		stepsJSON, _ := json.Marshal(splitLines(rawSteps))
		if _, err := tx.Exec(ctx, `
			INSERT INTO test_case_versions (test_case_id, version_number, title, description, preconditions, test_inputs, steps, expected_result, created_by)
			VALUES ($1, 1, $2, '', $3, $4, $5, $6, $7)
		`, tcID, r.Title, r.Preconditions, r.Inputs, stepsJSON, r.Expected, actor.ID); err != nil {
			return BulkSummary{}, nil, err
		}
		sum.Created++
	}

	if err := tx.Commit(ctx); err != nil {
		return BulkSummary{}, nil, err
	}
	return sum, nil, nil
}

// BulkImportExecutions validates and imports testing instances, assignments, and execution records:
// Columns: project_code, instance_name, build_version, environment, test_case_code, assignee_email, executed_by_email, status, actual_result, notes
func BulkImportExecutions(ctx context.Context, pool *pgxpool.Pool, rows [][]string, actor *auth.SessionUser) (BulkSummary, []ValidationError, error) {
	if len(rows) < 2 {
		return BulkSummary{}, []ValidationError{{Sheet: "Bulk Executions", Row: 1, Column: "A", Message: "File must include a header row and at least one data row"}}, ErrValidationFailed
	}

	var errs []ValidationError
	type parsedExec struct {
		ProjectCode, InstanceName, Build, Env, TestCaseCode, AssigneeEmail, ExecByEmail, Status, Actual, Notes string
	}
	var valid []parsedExec
	allowedStatus := map[string]bool{"Not run": true, "Not applicable": true, "In progress": true, "Passed": true, "Failed": true, "Blocked": true}

	for i := 1; i < len(rows); i++ {
		row := rows[i]
		if isRowEmpty(row) {
			continue
		}
		rowNum := i + 1
		pCode := strings.TrimSpace(strings.ToUpper(safeIdx(row, 0)))
		instName := strings.TrimSpace(safeIdx(row, 1))
		tcCode := strings.TrimSpace(strings.ToUpper(safeIdx(row, 4)))
		status := strings.TrimSpace(safeIdx(row, 7))
		if mapped := MapExcelExecStatusToDB(status); mapped != "" {
			status = mapped
		}
		if status == "" {
			status = "Not run"
		}
		if pCode == "" {
			errs = append(errs, ValidationError{Sheet: "Bulk Executions", Row: rowNum, Column: "A (project_code)", Message: "Project code is required"})
		}
		if instName == "" {
			errs = append(errs, ValidationError{Sheet: "Bulk Executions", Row: rowNum, Column: "B (instance_name)", Message: "Instance name is required"})
		}
		if tcCode == "" {
			errs = append(errs, ValidationError{Sheet: "Bulk Executions", Row: rowNum, Column: "E (test_case_code)", Message: "Test case code is required"})
		}
		if !allowedStatus[status] {
			errs = append(errs, ValidationError{Sheet: "Bulk Executions", Row: rowNum, Column: "H (status)", Message: fmt.Sprintf("Invalid execution status %q", status)})
		}
		valid = append(valid, parsedExec{
			ProjectCode: pCode, InstanceName: instName,
			Build: strings.TrimSpace(safeIdx(row, 2)), Env: strings.TrimSpace(safeIdx(row, 3)),
			TestCaseCode: tcCode, AssigneeEmail: strings.TrimSpace(safeIdx(row, 5)),
			ExecByEmail: strings.TrimSpace(safeIdx(row, 6)), Status: status,
			Actual: strings.TrimSpace(safeIdx(row, 8)), Notes: strings.TrimSpace(safeIdx(row, 9)),
		})
	}
	if len(errs) > 0 {
		return BulkSummary{}, errs, ErrValidationFailed
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return BulkSummary{}, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	sum := BulkSummary{Target: "executions"}
	for _, r := range valid {
		var projID, tcID, verID int64
		if err := tx.QueryRow(ctx, `SELECT id FROM projects WHERE code = $1`, r.ProjectCode).Scan(&projID); err != nil {
			sum.Skipped++
			continue
		}
		if err := tx.QueryRow(ctx, `
			SELECT tc.id, v.id
			FROM test_cases tc
			JOIN test_case_versions v ON v.test_case_id = tc.id AND v.version_number = tc.current_version_number
			WHERE tc.code = $1
		`, r.TestCaseCode).Scan(&tcID, &verID); err != nil {
			sum.Skipped++
			continue
		}

		var instID int64
		err := tx.QueryRow(ctx, `SELECT id FROM testing_instances WHERE project_id = $1 AND name = $2`, projID, r.InstanceName).Scan(&instID)
		if errors.Is(err, pgx.ErrNoRows) {
			if err := tx.QueryRow(ctx, `
				INSERT INTO testing_instances (project_id, name, build_version, environment, owner_id, status)
				VALUES ($1, $2, $3, $4, $5, 'In progress') RETURNING id
			`, projID, r.InstanceName, r.Build, r.Env, actor.ID).Scan(&instID); err != nil {
				return BulkSummary{}, nil, err
			}
		} else if err != nil {
			return BulkSummary{}, nil, err
		}

		var assigneePtr *int64
		if r.AssigneeEmail != "" {
			var aid int64
			if err := tx.QueryRow(ctx, `SELECT id FROM users WHERE LOWER(email) = LOWER($1)`, r.AssigneeEmail).Scan(&aid); err == nil {
				assigneePtr = &aid
			}
		}

		var ticID int64
		err = tx.QueryRow(ctx, `SELECT id FROM test_instance_cases WHERE testing_instance_id = $1 AND test_case_id = $2`, instID, tcID).Scan(&ticID)
		if errors.Is(err, pgx.ErrNoRows) {
			if err := tx.QueryRow(ctx, `
				INSERT INTO test_instance_cases (testing_instance_id, test_case_id, test_case_version_id, assignee_id)
				VALUES ($1, $2, $3, $4) RETURNING id
			`, instID, tcID, verID, assigneePtr).Scan(&ticID); err != nil {
				return BulkSummary{}, nil, err
			}
		} else if err != nil {
			return BulkSummary{}, nil, err
		}

		if r.Status != "Not run" {
			execBy := actor.ID
			if r.ExecByEmail != "" {
				_ = tx.QueryRow(ctx, `SELECT id FROM users WHERE LOWER(email) = LOWER($1)`, r.ExecByEmail).Scan(&execBy)
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO test_executions (test_instance_case_id, test_case_version_id, executed_by, status, actual_result, notes)
				VALUES ($1, $2, $3, $4, $5, $6)
			`, ticID, verID, execBy, r.Status, r.Actual, r.Notes); err != nil {
				return BulkSummary{}, nil, err
			}
		}
		sum.Created++
	}
	if err := tx.Commit(ctx); err != nil {
		return BulkSummary{}, nil, err
	}
	return sum, nil, nil
}

// BulkImportDefects validates and imports defects:
// Columns: code, project_code, test_case_code, title, description, severity, priority, status, assignee_email, expected_behavior, actual_behavior
func BulkImportDefects(ctx context.Context, pool *pgxpool.Pool, rows [][]string, actor *auth.SessionUser) (BulkSummary, []ValidationError, error) {
	if len(rows) < 2 {
		return BulkSummary{}, []ValidationError{{Sheet: "Bulk Defects", Row: 1, Column: "A", Message: "File must include a header row and at least one data row"}}, ErrValidationFailed
	}

	var errs []ValidationError
	type parsedDef struct {
		Code, ProjectCode, TCCode, Title, Desc, Sev, Pri, Status, AssigneeEmail, Expected, Actual string
	}
	var valid []parsedDef

	for i := 1; i < len(rows); i++ {
		row := rows[i]
		if isRowEmpty(row) {
			continue
		}
		rowNum := i + 1
		pCode := strings.TrimSpace(strings.ToUpper(safeIdx(row, 1)))
		title := strings.TrimSpace(safeIdx(row, 3))
		sev := strings.TrimSpace(safeIdx(row, 5))
		if sev == "" {
			sev = "Medium"
		}
		pri := strings.TrimSpace(safeIdx(row, 6))
		if pri == "" {
			pri = "P2"
		}
		st := strings.TrimSpace(safeIdx(row, 7))
		if st == "" {
			st = "Open"
		}
		if pCode == "" {
			errs = append(errs, ValidationError{Sheet: "Bulk Defects", Row: rowNum, Column: "B (project_code)", Message: "Project code is required"})
		}
		if title == "" {
			errs = append(errs, ValidationError{Sheet: "Bulk Defects", Row: rowNum, Column: "D (title)", Message: "Defect title is required"})
		}
		if sev != "Critical" && sev != "High" && sev != "Medium" && sev != "Low" {
			errs = append(errs, ValidationError{Sheet: "Bulk Defects", Row: rowNum, Column: "F (severity)", Message: fmt.Sprintf("Invalid severity %q", sev)})
		}
		valid = append(valid, parsedDef{
			Code: strings.TrimSpace(strings.ToUpper(safeIdx(row, 0))), ProjectCode: pCode,
			TCCode: strings.TrimSpace(strings.ToUpper(safeIdx(row, 2))), Title: title,
			Desc: strings.TrimSpace(safeIdx(row, 4)), Sev: sev, Pri: pri, Status: st,
			AssigneeEmail: strings.TrimSpace(safeIdx(row, 8)), Expected: strings.TrimSpace(safeIdx(row, 9)),
			Actual: strings.TrimSpace(safeIdx(row, 10)),
		})
	}
	if len(errs) > 0 {
		return BulkSummary{}, errs, ErrValidationFailed
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return BulkSummary{}, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	sum := BulkSummary{Target: "defects"}
	for _, r := range valid {
		var projID int64
		if err := tx.QueryRow(ctx, `SELECT id FROM projects WHERE code = $1`, r.ProjectCode).Scan(&projID); err != nil {
			sum.Skipped++
			continue
		}
		code := r.Code
		if code != "" {
			var exists int64
			err := tx.QueryRow(ctx, `SELECT id FROM defects WHERE code = $1`, code).Scan(&exists)
			if err == nil {
				sum.Skipped++
				continue
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return BulkSummary{}, nil, err
			}
		} else {
			var nextNum int64
			if err := tx.QueryRow(ctx, `SELECT COALESCE(MAX(id), 0) + 461 FROM defects`).Scan(&nextNum); err != nil {
				return BulkSummary{}, nil, err
			}
			code = fmt.Sprintf("BUG-%d", nextNum)
		}

		var tcPtr, assigneePtr *int64
		if r.TCCode != "" {
			var tcid int64
			if err := tx.QueryRow(ctx, `SELECT id FROM test_cases WHERE code = $1`, r.TCCode).Scan(&tcid); err == nil {
				tcPtr = &tcid
			}
		}
		if r.AssigneeEmail != "" {
			var aid int64
			if err := tx.QueryRow(ctx, `SELECT id FROM users WHERE LOWER(email) = LOWER($1)`, r.AssigneeEmail).Scan(&aid); err == nil {
				assigneePtr = &aid
			}
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO defects (code, project_id, test_case_id, title, description, expected_behavior, actual_behavior,
			                     reproduction_steps, severity, priority, status, assignee_id, reported_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, '[]'::jsonb, $8, $9, $10, $11, $12)
		`, code, projID, tcPtr, r.Title, r.Desc, r.Expected, r.Actual, r.Sev, r.Pri, r.Status, assigneePtr, actor.ID); err != nil {
			return BulkSummary{}, nil, err
		}
		sum.Created++
	}
	if err := tx.Commit(ctx); err != nil {
		return BulkSummary{}, nil, err
	}
	return sum, nil, nil
}
