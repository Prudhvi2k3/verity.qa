package excel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/xuri/excelize/v2"

	"verity-qa/internal/auth"
)

var ErrValidationFailed = errors.New("workbook validation failed")

// ValidationError describes a structural or row-level problem in an uploaded workbook.
type ValidationError struct {
	Sheet   string
	Row     int
	Column  string
	Message string
}

// ParsedWorkbook holds validated records extracted from the 12-sheet workbook.
type ParsedWorkbook struct {
	TestCases       []ExportTestCase
	Defects         []ExportDefect
	Requirements    []ExportRequirement
	SampleRowsFound int
}

// ImportSummary reports the outcome of a transactional workbook import.
type ImportSummary struct {
	TestCasesCreated    int
	TestCasesSkipped    int
	RequirementsCreated int
	RequirementsSkipped int
	DefectsCreated      int
	DefectsSkipped      int
	SampleRowsIgnored   int
}

var expectedHeaders = map[string][]string{
	"04 Master Test Catalogue": {"Test ID", "Test Name", "Testing Category"},
	"05 Detailed Test Cases":   {"Test Case ID", "Related Test ID", "Test Category", "Test Name"},
	"06 Test Execution History": {"Execution ID", "Test Case ID", "Test ID"},
	"09 Defect Register":       {"Defect ID", "Related Test ID", "Related Test Case ID"},
	"10 Traceability Matrix":   {"Requirement ID", "Requirement Description", "Module"},
}

// ValidateWorkbook verifies all 12 sheets, expected headers, and row-level data integrity.
func ValidateWorkbook(f *excelize.File) (ParsedWorkbook, []ValidationError) {
	var errs []ValidationError
	var parsed ParsedWorkbook

	sheetSet := make(map[string]bool)
	for _, s := range f.GetSheetList() {
		sheetSet[s] = true
	}

	for _, req := range RequiredSheets {
		if !sheetSet[req] {
			errs = append(errs, ValidationError{
				Sheet:   req,
				Row:     0,
				Column:  "—",
				Message: fmt.Sprintf("Missing required sheet %q", req),
			})
		}
	}
	if len(errs) > 0 {
		return parsed, errs
	}

	// Validate key header columns on row 5.
	for sheet, prefix := range expectedHeaders {
		rows, err := f.GetRows(sheet)
		if err != nil || len(rows) < 5 {
			errs = append(errs, ValidationError{Sheet: sheet, Row: 5, Column: "A", Message: "Missing header row 5"})
			continue
		}
		hdr := rows[4]
		for i, want := range prefix {
			if i >= len(hdr) || strings.TrimSpace(hdr[i]) != want {
				col, _ := excelize.ColumnNumberToName(i + 1)
				errs = append(errs, ValidationError{
					Sheet:   sheet,
					Row:     5,
					Column:  col,
					Message: fmt.Sprintf("Expected header %q, got %q", want, safeIdx(hdr, i)),
				})
			}
		}
	}
	if len(errs) > 0 {
		return parsed, errs
	}

	// Build category lookup from Sheet 04.
	catByTestID := make(map[string]string)
	moduleByTestID := make(map[string]string)
	priorityByTestID := make(map[string]string)
	if catRows, err := f.GetRows("04 Master Test Catalogue"); err == nil {
		for i := 5; i < len(catRows); i++ {
			row := catRows[i]
			if isRowEmpty(row) {
				continue
			}
			if isSampleRow(row, 16) {
				parsed.SampleRowsFound++
				continue
			}
			testID := strings.TrimSpace(safeIdx(row, 0))
			if testID != "" {
				catByTestID[testID] = strings.TrimSpace(safeIdx(row, 2))
				moduleByTestID[testID] = strings.TrimSpace(safeIdx(row, 3))
				priorityByTestID[testID] = strings.TrimSpace(safeIdx(row, 10))
			}
		}
	}

	// Parse Sheet 05 Detailed Test Cases.
	if tcRows, err := f.GetRows("05 Detailed Test Cases"); err == nil {
		for i := 5; i < len(tcRows); i++ {
			row := tcRows[i]
			if isRowEmpty(row) {
				continue
			}
			if isSampleRow(row, 21) {
				parsed.SampleRowsFound++
				continue
			}
			rowNum := i + 1
			code := strings.TrimSpace(safeIdx(row, 0))
			testID := strings.TrimSpace(safeIdx(row, 1))
			cat := strings.TrimSpace(safeIdx(row, 2))
			if cat == "" || strings.HasPrefix(cat, "⚠") {
				cat = catByTestID[testID]
			}
			if cat == "" {
				cat = "Core workflows"
			}
			title := strings.TrimSpace(safeIdx(row, 3))
			steps := strings.TrimSpace(safeIdx(row, 9))
			expected := strings.TrimSpace(safeIdx(row, 10))

			if code == "" {
				errs = append(errs, ValidationError{Sheet: "05 Detailed Test Cases", Row: rowNum, Column: "A", Message: "Test Case ID is required"})
			}
			if title == "" {
				errs = append(errs, ValidationError{Sheet: "05 Detailed Test Cases", Row: rowNum, Column: "D", Message: "Test Name is required"})
			}
			if steps == "" {
				errs = append(errs, ValidationError{Sheet: "05 Detailed Test Cases", Row: rowNum, Column: "J", Message: "Execution Steps are required"})
			}
			if expected == "" {
				errs = append(errs, ValidationError{Sheet: "05 Detailed Test Cases", Row: rowNum, Column: "K", Message: "Expected Output is required"})
			}

			pri := priorityByTestID[testID]
			if pri != "Critical" && pri != "High" && pri != "Medium" && pri != "Low" {
				pri = "Medium"
			}

			parsed.TestCases = append(parsed.TestCases, ExportTestCase{
				Code:           code,
				TestID:         testID,
				Category:       cat,
				Module:         moduleByTestID[testID],
				Title:          title,
				Description:    strings.TrimSpace(safeIdx(row, 5)),
				Preconditions:  strings.TrimSpace(safeIdx(row, 6)),
				Inputs:         strings.TrimSpace(safeIdx(row, 8)),
				Steps:          steps,
				ExpectedResult: expected,
				Priority:       pri,
			})
		}
	}

	// Parse Sheet 09 Defect Register.
	if defRows, err := f.GetRows("09 Defect Register"); err == nil {
		for i := 5; i < len(defRows); i++ {
			row := defRows[i]
			if isRowEmpty(row) {
				continue
			}
			if isSampleRow(row, 24) {
				parsed.SampleRowsFound++
				continue
			}
			rowNum := i + 1
			code := strings.TrimSpace(safeIdx(row, 0))
			title := strings.TrimSpace(safeIdx(row, 5))
			sev := strings.TrimSpace(safeIdx(row, 10))
			if code == "" {
				errs = append(errs, ValidationError{Sheet: "09 Defect Register", Row: rowNum, Column: "A", Message: "Defect ID is required"})
			}
			if title == "" {
				errs = append(errs, ValidationError{Sheet: "09 Defect Register", Row: rowNum, Column: "F", Message: "Title is required"})
			}
			if sev != "Critical" && sev != "High" && sev != "Medium" && sev != "Low" {
				errs = append(errs, ValidationError{Sheet: "09 Defect Register", Row: rowNum, Column: "K", Message: fmt.Sprintf("Invalid Severity %q (must be Critical, High, Medium, or Low)", sev)})
			}

			parsed.Defects = append(parsed.Defects, ExportDefect{
				Code:         code,
				TestCaseCode: strings.TrimSpace(safeIdx(row, 2)),
				Title:        title,
				Description:  strings.TrimSpace(safeIdx(row, 6)),
				Steps:        strings.TrimSpace(safeIdx(row, 7)),
				Expected:     strings.TrimSpace(safeIdx(row, 8)),
				Actual:       strings.TrimSpace(safeIdx(row, 9)),
				Severity:     sev,
				Priority:     MapExcelDefectPriorityToDB(safeIdx(row, 11)),
				Status:       MapExcelDefectStatusToDB(safeIdx(row, 15)),
			})
		}
	}

	// Parse Sheet 10 Traceability Matrix.
	if rtmRows, err := f.GetRows("10 Traceability Matrix"); err == nil {
		for i := 5; i < len(rtmRows); i++ {
			row := rtmRows[i]
			if isRowEmpty(row) {
				continue
			}
			if isSampleRow(row, 12) {
				parsed.SampleRowsFound++
				continue
			}
			rowNum := i + 1
			reqID := strings.TrimSpace(safeIdx(row, 0))
			desc := strings.TrimSpace(safeIdx(row, 1))
			if reqID == "" {
				errs = append(errs, ValidationError{Sheet: "10 Traceability Matrix", Row: rowNum, Column: "A", Message: "Requirement ID is required"})
			}
			if desc == "" {
				errs = append(errs, ValidationError{Sheet: "10 Traceability Matrix", Row: rowNum, Column: "B", Message: "Requirement Description is required"})
			}

			parsed.Requirements = append(parsed.Requirements, ExportRequirement{
				Code:         reqID,
				Description:  desc,
				Module:       strings.TrimSpace(safeIdx(row, 2)),
				TestCaseCode: strings.TrimSpace(safeIdx(row, 5)),
			})
		}
	}

	return parsed, errs
}

// ImportWorkbook validates and imports non-duplicate records into PostgreSQL inside a single transaction.
func ImportWorkbook(ctx context.Context, pool *pgxpool.Pool, f *excelize.File, projectID int64, actor *auth.SessionUser) (ImportSummary, []ValidationError, error) {
	parsed, errs := ValidateWorkbook(f)
	if len(errs) > 0 {
		return ImportSummary{}, errs, ErrValidationFailed
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return ImportSummary{}, nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	summary := ImportSummary{SampleRowsIgnored: parsed.SampleRowsFound}
	tcIDByCode := make(map[string]int64)

	// 1. Import Test Cases (skip duplicates by code).
	for _, tc := range parsed.TestCases {
		var existingID int64
		err := tx.QueryRow(ctx, `SELECT id FROM test_cases WHERE code = $1`, tc.Code).Scan(&existingID)
		if err == nil {
			tcIDByCode[tc.Code] = existingID
			summary.TestCasesSkipped++
			continue
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return ImportSummary{}, nil, err
		}

		var catID int64
		if err := tx.QueryRow(ctx,
			`INSERT INTO test_categories (name, description) VALUES ($1, '')
			 ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name
			 RETURNING id`,
			tc.Category,
		).Scan(&catID); err != nil {
			return ImportSummary{}, nil, err
		}

		var tcID int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO test_cases (code, category_id, module, priority, status, current_version_number, created_by, updated_by)
			VALUES ($1, $2, $3, $4, 'Approved', 1, $5, $5)
			RETURNING id
		`, tc.Code, catID, tc.Module, tc.Priority, actor.ID).Scan(&tcID); err != nil {
			return ImportSummary{}, nil, err
		}

		stepsSlice := splitLines(tc.Steps)
		stepsJSON, _ := json.Marshal(stepsSlice)
		if _, err := tx.Exec(ctx, `
			INSERT INTO test_case_versions (test_case_id, version_number, title, description, preconditions, test_inputs, steps, expected_result, created_by)
			VALUES ($1, 1, $2, $3, $4, $5, $6, $7, $8)
		`, tcID, tc.Title, tc.Description, tc.Preconditions, tc.Inputs, stepsJSON, tc.ExpectedResult, actor.ID); err != nil {
			return ImportSummary{}, nil, err
		}

		tcIDByCode[tc.Code] = tcID
		summary.TestCasesCreated++
	}

	// 2. Import Requirements & Traceability links (skip duplicate requirement codes in project).
	for _, req := range parsed.Requirements {
		var reqID int64
		err := tx.QueryRow(ctx, `SELECT id FROM requirements WHERE project_id = $1 AND code = $2`, projectID, req.Code).Scan(&reqID)
		if err != nil {
			if !errors.Is(err, pgx.ErrNoRows) {
				return ImportSummary{}, nil, err
			}
			if err := tx.QueryRow(ctx, `
				INSERT INTO requirements (project_id, code, title, description, priority, status, created_by)
				VALUES ($1, $2, $3, $4, 'Medium', 'Active', $5)
				RETURNING id
			`, projectID, req.Code, req.Code, req.Description, actor.ID).Scan(&reqID); err != nil {
				return ImportSummary{}, nil, err
			}
			summary.RequirementsCreated++
		} else {
			summary.RequirementsSkipped++
		}

		if req.TestCaseCode != "" {
			if tcID, ok := tcIDByCode[req.TestCaseCode]; ok {
				_, _ = tx.Exec(ctx,
					`INSERT INTO requirement_test_cases (requirement_id, test_case_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`,
					reqID, tcID,
				)
			}
		}
	}

	// 3. Import Defects (skip duplicates by code).
	for _, d := range parsed.Defects {
		var existingID int64
		err := tx.QueryRow(ctx, `SELECT id FROM defects WHERE code = $1`, d.Code).Scan(&existingID)
		if err == nil {
			summary.DefectsSkipped++
			continue
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return ImportSummary{}, nil, err
		}

		var tcPtr *int64
		if id, ok := tcIDByCode[d.TestCaseCode]; ok {
			tcPtr = &id
		}
		stepsJSON, _ := json.Marshal(splitLines(d.Steps))

		if _, err := tx.Exec(ctx, `
			INSERT INTO defects (code, project_id, test_case_id, title, description, expected_behavior, actual_behavior,
			                     reproduction_steps, severity, priority, status, reported_by)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
		`, d.Code, projectID, tcPtr, d.Title, d.Description, d.Expected, d.Actual, stepsJSON, d.Severity, d.Priority, d.Status, actor.ID); err != nil {
			return ImportSummary{}, nil, err
		}
		summary.DefectsCreated++
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO audit_logs (actor_id, project_id, entity_type, entity_id, action, summary)
		 VALUES ($1, $2, 'workbook', $2, 'imported', $3)`,
		actor.ID, projectID,
		fmt.Sprintf("Imported workbook: %d test cases, %d requirements, %d defects",
			summary.TestCasesCreated, summary.RequirementsCreated, summary.DefectsCreated),
	); err != nil {
		return ImportSummary{}, nil, err
	}

	if err := tx.Commit(ctx); err != nil {
		return ImportSummary{}, nil, err
	}
	return summary, nil, nil
}

func safeIdx(row []string, idx int) string {
	if idx < 0 || idx >= len(row) {
		return ""
	}
	return row[idx]
}

func isRowEmpty(row []string) bool {
	for _, cell := range row {
		if strings.TrimSpace(cell) != "" {
			return false
		}
	}
	return true
}

func isSampleRow(row []string, flagCol int) bool {
	return strings.EqualFold(strings.TrimSpace(safeIdx(row, flagCol)), "SAMPLE / ILLUSTRATIVE")
}

func splitLines(raw string) []string {
	lines := strings.Split(raw, "\n")
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		if s := strings.TrimSpace(l); s != "" {
			out = append(out, s)
		}
	}
	return out
}
