package excel

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/xuri/excelize/v2"

	"verity-qa/internal/auth"
)

const DefaultTemplatePath = "assets/templates/Software_Testing_QA_Release_Workbook_TaskHub_Sample_Checked.xlsx"

// ExportBundle holds all scoped data needed to populate the 12-sheet workbook.
type ExportBundle struct {
	ProjectName    string
	ReleaseVersion string
	BuildVersion   string
	OwnerName      string
	TestCases      []ExportTestCase
	Executions     []ExportExecution
	Evidence       []ExportEvidence
	Defects        []ExportDefect
	Requirements   []ExportRequirement
}

type ExportTestCase struct {
	Code           string
	TestID         string
	Category       string
	Module         string
	ScenarioType   string
	Title          string
	Description    string
	Preconditions  string
	Environment    string
	Inputs         string
	Steps          string
	ExpectedResult string
	Priority       string
	Assignee       string
}

type ExportExecution struct {
	ExecutionCode string
	TestCaseCode  string
	BuildVersion  string
	Environment   string
	ExecutedAt    time.Time
	ExecutedBy    string
	ActualResult  string
	Status        string
	Notes         string
	DefectCode    string
}

type ExportEvidence struct {
	Code          string
	TestCaseCode  string
	ExecutionCode string
	FileName      string
	FileFormat    string
	StorageKey    string
	CollectedDate time.Time
	CollectedBy   string
}

type ExportDefect struct {
	Code         string
	TestCaseCode string
	ExecCode     string
	Title        string
	Description  string
	Steps        string
	Expected     string
	Actual       string
	Severity     string
	Priority     string
	ReportedBy   string
	AssignedTo   string
	ReportedDate time.Time
	Status       string
}

type ExportRequirement struct {
	Code         string
	Description  string
	Module       string
	Mandatory    string
	TestCaseCode string
}

// Exporter populates fresh copies of the original 12-sheet QA workbook template.
type Exporter struct {
	templatePath string
	pool         *pgxpool.Pool
}

// NewExporter creates an Exporter pointing to the read-only template file.
func NewExporter(templatePath string, pool *pgxpool.Pool) *Exporter {
	if templatePath == "" {
		templatePath = DefaultTemplatePath
	}
	return &Exporter{templatePath: templatePath, pool: pool}
}

// BuildWorkbook opens a fresh copy of the template and populates it with bundle data,
// preserving all 12 sheets, headers, styles, merged cells, and formulas.
func BuildWorkbook(templatePath string, bundle ExportBundle) (*excelize.File, error) {
	if templatePath == "" {
		templatePath = DefaultTemplatePath
	}
	f, err := excelize.OpenFile(templatePath)
	if err != nil {
		return nil, fmt.Errorf("opening workbook template: %w", err)
	}

	// 1. Update Sheet 01 Project Information
	const s01 = "01 Overview & Instructions"
	_ = f.SetCellValue(s01, "C6", SanitizeCell(bundle.ProjectName))
	_ = f.SetCellValue(s01, "C7", SanitizeCell(bundle.ReleaseVersion))
	_ = f.SetCellValue(s01, "C8", SanitizeCell(bundle.BuildVersion))
	_ = f.SetCellValue(s01, "C10", SanitizeCell(bundle.OwnerName))
	_ = f.SetCellValue(s01, "C11", "uploads/evidence/")
	_ = f.SetCellValue(s01, "C12", time.Now().Format("2006-01-02"))

	// 2. Populate Sheet 04 Master Test Catalogue (tblCatalogue, data starts row 6)
	catRows := make([][]any, 0, len(bundle.TestCases))
	seenCat := make(map[string]bool)
	for _, tc := range bundle.TestCases {
		if seenCat[tc.TestID] {
			continue
		}
		seenCat[tc.TestID] = true
		catRows = append(catRows, []any{
			SanitizeCell(tc.TestID),
			SanitizeCell(tc.Title),
			SanitizeCell(tc.Category),
			SanitizeCell(tc.Module),
			SanitizeCell(tc.Description),
			SanitizeCell(tc.Description),
			"Manual",
			"QA Engineer",
			SanitizeCell(tc.Assignee),
			SanitizeCell(bundle.OwnerName),
			SanitizeCell(tc.Priority),
			nil, // L: formula
			nil, // M: formula
			nil, // N: formula
			nil, // O: formula
			"",
			"PROJECT RECORD",
		})
	}
	if err := writeTableRows(f, "04 Master Test Catalogue", 17, catRows); err != nil {
		_ = f.Close()
		return nil, err
	}

	// 3. Populate Sheet 05 Detailed Test Cases (tblTC, data starts row 6)
	tcRows := make([][]any, 0, len(bundle.TestCases))
	for _, tc := range bundle.TestCases {
		scenType := strings.TrimSpace(tc.ScenarioType)
		if scenType == "" {
			scenType = "Positive"
		}
		tcRows = append(tcRows, []any{
			SanitizeCell(tc.Code),
			SanitizeCell(tc.TestID),
			nil, // C: formula
			SanitizeCell(tc.Title),
			SanitizeCell(scenType),
			SanitizeCell(tc.Description),
			SanitizeCell(tc.Preconditions),
			SanitizeCell(tc.Environment),
			SanitizeCell(tc.Inputs),
			SanitizeCell(tc.Steps),
			SanitizeCell(tc.ExpectedResult),
			"All steps pass as expected",
			"Any step fails or diverges",
			"Manual",
			"Verity QA",
			SanitizeCell(tc.Assignee),
			nil, // Q: formula
			nil, // R: formula
			nil, // S: formula
			nil, // T: formula
			nil, // U: formula
			"PROJECT RECORD",
		})
	}
	if err := writeTableRows(f, "05 Detailed Test Cases", 22, tcRows); err != nil {
		_ = f.Close()
		return nil, err
	}

	// 4. Populate Sheet 06 Test Execution History (tblExec, data starts row 6)
	execRows := make([][]any, 0, len(bundle.Executions))
	for _, ex := range bundle.Executions {
		execRows = append(execRows, []any{
			SanitizeCell(ex.ExecutionCode),
			SanitizeCell(ex.TestCaseCode),
			nil, // C: formula
			SanitizeCell(ex.BuildVersion),
			SanitizeCell(ex.Environment),
			ex.ExecutedAt.Format("2006-01-02 15:04"),
			SanitizeCell(ex.ExecutedBy),
			"Manual",
			nil, // I: formula
			SanitizeCell(ex.ActualResult),
			MapExecStatusToExcel(ex.Status),
			"",
			SanitizeCell(ex.Notes),
			SanitizeCell(ex.DefectCode),
			"",
			nil, // P: formula
			nil, // Q: formula
			nil, // R: formula
			"PROJECT RECORD",
		})
	}
	if err := writeTableRows(f, "06 Test Execution History", 19, execRows); err != nil {
		_ = f.Close()
		return nil, err
	}

	// 5. Populate Sheet 07 Evidence & Log Register (tblEvidence, data starts row 6)
	evRows := make([][]any, 0, len(bundle.Evidence))
	for _, ev := range bundle.Evidence {
		evRows = append(evRows, []any{
			SanitizeCell(ev.Code),
			nil, // B: formula
			SanitizeCell(ev.TestCaseCode),
			SanitizeCell(ev.ExecutionCode),
			"Execution Evidence",
			SanitizeCell(ev.FileName),
			SanitizeCell(ev.FileFormat),
			"Uploaded via Verity QA",
			SanitizeCell(ev.StorageKey),
			ev.CollectedDate.Format("2006-01-02"),
			SanitizeCell(ev.CollectedBy),
			"Manually prepared",
			"Verified",
			SanitizeCell(bundle.OwnerName),
			nil, // O: formula
			nil, // P: formula
			"PROJECT RECORD",
		})
	}
	if err := writeTableRows(f, "07 Evidence & Log Register", 17, evRows); err != nil {
		_ = f.Close()
		return nil, err
	}

	// 6. Populate Sheet 09 Defect Register (tblDefects, data starts row 6)
	defRows := make([][]any, 0, len(bundle.Defects))
	for _, d := range bundle.Defects {
		defRows = append(defRows, []any{
			SanitizeCell(d.Code),
			nil, // B: formula
			SanitizeCell(d.TestCaseCode),
			nil, // D: formula
			SanitizeCell(d.ExecCode),
			SanitizeCell(d.Title),
			SanitizeCell(d.Description),
			SanitizeCell(d.Steps),
			SanitizeCell(d.Expected),
			SanitizeCell(d.Actual),
			SanitizeCell(d.Severity),
			MapDefectPriorityToExcel(d.Priority),
			SanitizeCell(d.ReportedBy),
			SanitizeCell(d.AssignedTo),
			d.ReportedDate.Format("2006-01-02"),
			MapDefectStatusToExcel(d.Status),
			"",
			"",
			"",
			"",
			nil, // U: formula
			"",
			nil, // W: formula
			nil, // X: formula
			"PROJECT RECORD",
		})
	}
	if err := writeTableRows(f, "09 Defect Register", 25, defRows); err != nil {
		_ = f.Close()
		return nil, err
	}

	// 7. Populate Sheet 10 Traceability Matrix (tblRTM, data starts row 6)
	rtmRows := make([][]any, 0, len(bundle.Requirements))
	for _, req := range bundle.Requirements {
		rtmRows = append(rtmRows, []any{
			SanitizeCell(req.Code),
			SanitizeCell(req.Description),
			SanitizeCell(req.Module),
			req.Mandatory,
			nil, // E: formula
			SanitizeCell(req.TestCaseCode),
			nil, // G: formula
			nil, // H: formula
			nil, // I: formula
			nil, // J: formula
			nil, // K: formula
			nil, // L: formula
			"PROJECT RECORD",
		})
	}
	if err := writeTableRows(f, "10 Traceability Matrix", 13, rtmRows); err != nil {
		_ = f.Close()
		return nil, err
	}

	_ = f.UpdateLinkedValue()
	return f, nil
}

// ExportTestingInstance loads data belonging strictly to instanceID and populates the 12-sheet workbook.
func (e *Exporter) ExportTestingInstance(ctx context.Context, instanceID int64, actor *auth.SessionUser) (*excelize.File, string, error) {
	isAdmin := actor != nil && actor.Role == "admin"
	var actorID int64
	if actor != nil {
		actorID = actor.ID
	}

	var projID int64
	var projName, instName, buildVer, env, ownerName string
	err := e.pool.QueryRow(ctx, `
		SELECT p.id, p.name, ti.name, ti.build_version, ti.environment, u.full_name
		FROM testing_instances ti
		JOIN projects p ON p.id = ti.project_id
		JOIN users u ON u.id = ti.owner_id
		WHERE ti.id = $1
		  AND ($2 = TRUE OR p.owner_id = $3 OR EXISTS (
		      SELECT 1 FROM project_members pm WHERE pm.project_id = p.id AND pm.user_id = $3
		  ))
	`, instanceID, isAdmin, actorID).Scan(&projID, &projName, &instName, &buildVer, &env, &ownerName)
	if err != nil {
		return nil, "", fmt.Errorf("loading testing instance %d: %w", instanceID, err)
	}

	bundle := ExportBundle{
		ProjectName:    projName,
		ReleaseVersion: instName,
		BuildVersion:   buildVer,
		OwnerName:      ownerName,
	}

	// Assigned test cases (pinned versions) for this instance only.
	tcRows, err := e.pool.Query(ctx, `
		SELECT tc.code, cat.name, tc.module, COALESCE(NULLIF(v.scenario_type, ''), tc.scenario_type, 'Positive'),
		       v.title, v.description,
		       v.preconditions, v.test_inputs, v.steps, v.expected_result,
		       tc.priority, COALESCE(u.full_name, '')
		FROM test_instance_cases tic
		JOIN test_cases tc ON tc.id = tic.test_case_id
		JOIN test_categories cat ON cat.id = tc.category_id
		JOIN test_case_versions v ON v.id = tic.test_case_version_id
		LEFT JOIN users u ON u.id = tic.assignee_id
		WHERE tic.testing_instance_id = $1
		ORDER BY tic.display_order ASC, tic.id ASC
	`, instanceID)
	if err != nil {
		return nil, "", err
	}
	defer tcRows.Close()

	for tcRows.Next() {
		var tc ExportTestCase
		var stepsRaw []byte
		if err := tcRows.Scan(&tc.Code, &tc.Category, &tc.Module, &tc.ScenarioType, &tc.Title, &tc.Description,
			&tc.Preconditions, &tc.Inputs, &stepsRaw, &tc.ExpectedResult, &tc.Priority, &tc.Assignee); err != nil {
			return nil, "", err
		}
		var steps []string
		_ = json.Unmarshal(stepsRaw, &steps)
		for i, s := range steps {
			if i > 0 {
				tc.Steps += "\n"
			}
			tc.Steps += fmt.Sprintf("%d. %s", i+1, s)
		}
		tc.TestID = "TST-" + tc.Code
		tc.Environment = env
		bundle.TestCases = append(bundle.TestCases, tc)
	}
	if err := tcRows.Err(); err != nil {
		return nil, "", err
	}

	// Execution history for this instance only.
	exRows, err := e.pool.Query(ctx, `
		SELECT te.id, tc.code, u.full_name, te.status, te.actual_result, te.notes, te.executed_at
		FROM test_executions te
		JOIN test_instance_cases tic ON tic.id = te.test_instance_case_id
		JOIN test_cases tc ON tc.id = tic.test_case_id
		JOIN users u ON u.id = te.executed_by
		WHERE tic.testing_instance_id = $1
		ORDER BY te.executed_at ASC, te.id ASC
	`, instanceID)
	if err != nil {
		return nil, "", err
	}
	defer exRows.Close()

	for exRows.Next() {
		var exID int64
		var ex ExportExecution
		if err := exRows.Scan(&exID, &ex.TestCaseCode, &ex.ExecutedBy, &ex.Status, &ex.ActualResult, &ex.Notes, &ex.ExecutedAt); err != nil {
			return nil, "", err
		}
		ex.ExecutionCode = fmt.Sprintf("EXE-%s-%03d", ex.ExecutedAt.Format("20060102"), exID)
		ex.BuildVersion = buildVer
		ex.Environment = env
		bundle.Executions = append(bundle.Executions, ex)
	}
	if err := exRows.Err(); err != nil {
		return nil, "", err
	}

	// Evidence attached to executions in this instance only.
	evRows, err := e.pool.Query(ctx, `
		SELECT ea.code, tc.code, te.id, te.executed_at, ea.file_name, ea.content_type, ea.storage_key, u.full_name, ea.created_at
		FROM evidence_attachments ea
		JOIN test_executions te ON te.id = ea.test_execution_id
		JOIN test_instance_cases tic ON tic.id = te.test_instance_case_id
		JOIN test_cases tc ON tc.id = tic.test_case_id
		JOIN users u ON u.id = ea.uploaded_by
		WHERE tic.testing_instance_id = $1
		ORDER BY ea.created_at ASC
	`, instanceID)
	if err != nil {
		return nil, "", err
	}
	defer evRows.Close()

	for evRows.Next() {
		var ev ExportEvidence
		var exID int64
		var exAt time.Time
		if err := evRows.Scan(&ev.Code, &ev.TestCaseCode, &exID, &exAt, &ev.FileName, &ev.FileFormat, &ev.StorageKey, &ev.CollectedBy, &ev.CollectedDate); err != nil {
			return nil, "", err
		}
		ev.ExecutionCode = fmt.Sprintf("EXE-%s-%03d", exAt.Format("20060102"), exID)
		bundle.Evidence = append(bundle.Evidence, ev)
	}
	if err := evRows.Err(); err != nil {
		return nil, "", err
	}

	// Defects linked to executions in this instance (or test cases in this instance within this project).
	defRows, err := e.pool.Query(ctx, `
		SELECT DISTINCT d.code, COALESCE(tc.code, ''), COALESCE(te.id, 0), COALESCE(te.executed_at, d.created_at),
		       d.title, d.description, d.reproduction_steps, d.expected_behavior, d.actual_behavior,
		       d.severity, d.priority, ru.full_name, COALESCE(au.full_name, ''), d.created_at, d.status
		FROM defects d
		JOIN users ru ON ru.id = d.reported_by
		LEFT JOIN users au ON au.id = d.assignee_id
		LEFT JOIN test_cases tc ON tc.id = d.test_case_id
		LEFT JOIN test_executions te ON te.id = d.test_execution_id
		LEFT JOIN test_instance_cases tic_exec ON tic_exec.id = te.test_instance_case_id
		WHERE d.project_id = $1
		  AND (tic_exec.testing_instance_id = $2 OR d.test_case_id IN (
		      SELECT test_case_id FROM test_instance_cases WHERE testing_instance_id = $2
		  ))
		ORDER BY d.code ASC
	`, projID, instanceID)
	if err != nil {
		return nil, "", err
	}
	defer defRows.Close()

	for defRows.Next() {
		var d ExportDefect
		var exID int64
		var exAt time.Time
		var stepsRaw []byte
		if err := defRows.Scan(&d.Code, &d.TestCaseCode, &exID, &exAt,
			&d.Title, &d.Description, &stepsRaw, &d.Expected, &d.Actual,
			&d.Severity, &d.Priority, &d.ReportedBy, &d.AssignedTo, &d.ReportedDate, &d.Status); err != nil {
			return nil, "", err
		}
		if exID > 0 {
			d.ExecCode = fmt.Sprintf("EXE-%s-%03d", exAt.Format("20060102"), exID)
		}
		var steps []string
		_ = json.Unmarshal(stepsRaw, &steps)
		d.Steps = strings.Join(steps, "\n")
		bundle.Defects = append(bundle.Defects, d)
	}
	if err := defRows.Err(); err != nil {
		return nil, "", err
	}

	// Requirements linked to test cases in this instance.
	reqRows, err := e.pool.Query(ctx, `
		SELECT DISTINCT r.code, r.description, COALESCE(tc.module, ''), COALESCE(tc.code, '')
		FROM requirements r
		LEFT JOIN requirement_test_cases rtc ON rtc.requirement_id = r.id
		LEFT JOIN test_cases tc ON tc.id = rtc.test_case_id
		WHERE r.project_id = $1
		ORDER BY r.code ASC
	`, projID)
	if err != nil {
		return nil, "", err
	}
	defer reqRows.Close()

	for reqRows.Next() {
		var req ExportRequirement
		if err := reqRows.Scan(&req.Code, &req.Description, &req.Module, &req.TestCaseCode); err != nil {
			return nil, "", err
		}
		req.Mandatory = "Yes"
		bundle.Requirements = append(bundle.Requirements, req)
	}
	if err := reqRows.Err(); err != nil {
		return nil, "", err
	}

	f, err := BuildWorkbook(e.templatePath, bundle)
	if err != nil {
		return nil, "", err
	}
	filename := fmt.Sprintf("verity-qa-instance-%d.xlsx", instanceID)
	return f, filename, nil
}

// ExportProject exports a complete project—including its test suite, all testing instances' executions,
// evidence, defects, and requirements—into the 12-sheet workbook.
func (e *Exporter) ExportProject(ctx context.Context, projectID int64, actor *auth.SessionUser) (*excelize.File, string, error) {
	isAdmin := actor != nil && actor.Role == "admin"
	var actorID int64
	if actor != nil {
		actorID = actor.ID
	}

	var projCode, projName, ownerName string
	err := e.pool.QueryRow(ctx, `
		SELECT p.code, p.name, u.full_name
		FROM projects p
		JOIN users u ON u.id = p.owner_id
		WHERE p.id = $1
		  AND ($2 = TRUE OR p.owner_id = $3 OR EXISTS (
		      SELECT 1 FROM project_members pm WHERE pm.project_id = p.id AND pm.user_id = $3
		  ))
	`, projectID, isAdmin, actorID).Scan(&projCode, &projName, &ownerName)
	if err != nil {
		return nil, "", fmt.Errorf("loading project %d: %w", projectID, err)
	}

	bundle := ExportBundle{
		ProjectName:    projName,
		ReleaseVersion: "Complete Project Export",
		OwnerName:      ownerName,
	}

	// All test cases in the project's suite or used in any of its testing instances.
	tcRows, err := e.pool.Query(ctx, `
		SELECT DISTINCT ON (tc.code)
		       tc.code, cat.name, tc.module, COALESCE(NULLIF(v.scenario_type, ''), tc.scenario_type, 'Positive'),
		       v.title, v.description,
		       v.preconditions, v.test_inputs, v.steps, v.expected_result,
		       tc.priority, COALESCE(u.full_name, '')
		FROM test_cases tc
		JOIN test_categories cat ON cat.id = tc.category_id
		JOIN test_case_versions v ON v.test_case_id = tc.id AND v.version_number = tc.current_version_number
		LEFT JOIN project_test_cases ptc ON ptc.test_case_id = tc.id AND ptc.project_id = $1
		LEFT JOIN test_instance_cases tic ON tic.test_case_id = tc.id
		LEFT JOIN testing_instances ti ON ti.id = tic.testing_instance_id AND ti.project_id = $1
		LEFT JOIN users u ON u.id = tic.assignee_id
		WHERE tc.project_id = $1 OR ptc.project_id = $1 OR ti.id IS NOT NULL
		ORDER BY tc.code ASC
	`, projectID)
	if err != nil {
		return nil, "", err
	}
	defer tcRows.Close()

	for tcRows.Next() {
		var tc ExportTestCase
		var stepsRaw []byte
		if err := tcRows.Scan(&tc.Code, &tc.Category, &tc.Module, &tc.ScenarioType, &tc.Title, &tc.Description,
			&tc.Preconditions, &tc.Inputs, &stepsRaw, &tc.ExpectedResult, &tc.Priority, &tc.Assignee); err != nil {
			return nil, "", err
		}
		var steps []string
		_ = json.Unmarshal(stepsRaw, &steps)
		for i, s := range steps {
			if i > 0 {
				tc.Steps += "\n"
			}
			tc.Steps += fmt.Sprintf("%d. %s", i+1, s)
		}
		tc.TestID = "TST-" + tc.Code
		bundle.TestCases = append(bundle.TestCases, tc)
	}
	if err := tcRows.Err(); err != nil {
		return nil, "", err
	}

	// All executions across all testing instances of this project.
	exRows, err := e.pool.Query(ctx, `
		SELECT te.id, te.executed_at, tc.code, ti.name, ti.build_version, ti.environment,
		       COALESCE(u.full_name, ''), te.status, te.actual_result, te.notes
		FROM test_executions te
		JOIN test_instance_cases tic ON tic.id = te.test_instance_case_id
		JOIN testing_instances ti ON ti.id = tic.testing_instance_id
		JOIN test_cases tc ON tc.id = tic.test_case_id
		LEFT JOIN users u ON u.id = te.executed_by
		WHERE ti.project_id = $1
		ORDER BY ti.id ASC, te.executed_at ASC, te.id ASC
	`, projectID)
	if err != nil {
		return nil, "", err
	}
	defer exRows.Close()

	for exRows.Next() {
		var ex ExportExecution
		var exID int64
		var instName string
		if err := exRows.Scan(&exID, &ex.ExecutedAt, &ex.TestCaseCode,
			&instName, &ex.BuildVersion, &ex.Environment, &ex.ExecutedBy, &ex.Status, &ex.ActualResult, &ex.Notes); err != nil {
			return nil, "", err
		}
		ex.ExecutionCode = fmt.Sprintf("EXE-%s-%03d", ex.ExecutedAt.Format("20060102"), exID)
		if instName != "" {
			if ex.Notes != "" {
				ex.Notes = "[" + instName + "] " + ex.Notes
			} else {
				ex.Notes = "[" + instName + "]"
			}
		}
		bundle.Executions = append(bundle.Executions, ex)
	}
	if err := exRows.Err(); err != nil {
		return nil, "", err
	}

	// All evidence attachments across all testing instances of this project.
	evRows, err := e.pool.Query(ctx, `
		SELECT ea.code, tc.code, te.id, te.executed_at, ea.file_name, ea.content_type, ea.storage_key,
		       COALESCE(u.full_name, ''), ea.created_at
		FROM evidence_attachments ea
		JOIN test_executions te ON te.id = ea.test_execution_id
		JOIN test_instance_cases tic ON tic.id = te.test_instance_case_id
		JOIN testing_instances ti ON ti.id = tic.testing_instance_id
		JOIN test_cases tc ON tc.id = tic.test_case_id
		LEFT JOIN users u ON u.id = ea.uploaded_by
		WHERE ti.project_id = $1
		ORDER BY ea.created_at ASC
	`, projectID)
	if err != nil {
		return nil, "", err
	}
	defer evRows.Close()

	for evRows.Next() {
		var ev ExportEvidence
		var exID int64
		var exAt time.Time
		if err := evRows.Scan(&ev.Code, &ev.TestCaseCode, &exID, &exAt, &ev.FileName, &ev.FileFormat, &ev.StorageKey,
			&ev.CollectedBy, &ev.CollectedDate); err != nil {
			return nil, "", err
		}
		ev.ExecutionCode = fmt.Sprintf("EXE-%s-%03d", exAt.Format("20060102"), exID)
		bundle.Evidence = append(bundle.Evidence, ev)
	}
	if err := evRows.Err(); err != nil {
		return nil, "", err
	}

	// All defects in this project.
	defRows, err := e.pool.Query(ctx, `
		SELECT d.code, COALESCE(tc.code, ''), COALESCE(te.id, 0), COALESCE(te.executed_at, d.created_at),
		       d.title, d.description, d.reproduction_steps, d.expected_behavior, d.actual_behavior,
		       d.severity, d.priority, rep.full_name, COALESCE(asg.full_name, ''), d.created_at, d.status
		FROM defects d
		LEFT JOIN test_cases tc ON tc.id = d.test_case_id
		LEFT JOIN test_executions te ON te.id = d.test_execution_id
		JOIN users rep ON rep.id = d.reported_by
		LEFT JOIN users asg ON asg.id = d.assignee_id
		WHERE d.project_id = $1
		ORDER BY d.code ASC
	`, projectID)
	if err != nil {
		return nil, "", err
	}
	defer defRows.Close()

	for defRows.Next() {
		var d ExportDefect
		var exID int64
		var exAt time.Time
		var stepsRaw []byte
		if err := defRows.Scan(&d.Code, &d.TestCaseCode, &exID, &exAt,
			&d.Title, &d.Description, &stepsRaw, &d.Expected, &d.Actual,
			&d.Severity, &d.Priority, &d.ReportedBy, &d.AssignedTo, &d.ReportedDate, &d.Status); err != nil {
			return nil, "", err
		}
		if exID > 0 {
			d.ExecCode = fmt.Sprintf("EXE-%s-%03d", exAt.Format("20060102"), exID)
		}
		var steps []string
		_ = json.Unmarshal(stepsRaw, &steps)
		d.Steps = strings.Join(steps, "\n")
		bundle.Defects = append(bundle.Defects, d)
	}
	if err := defRows.Err(); err != nil {
		return nil, "", err
	}

	// All requirements for this project.
	reqRows, err := e.pool.Query(ctx, `
		SELECT DISTINCT r.code, r.description, COALESCE(tc.module, ''), COALESCE(tc.code, '')
		FROM requirements r
		LEFT JOIN requirement_test_cases rtc ON rtc.requirement_id = r.id
		LEFT JOIN test_cases tc ON tc.id = rtc.test_case_id
		WHERE r.project_id = $1
		ORDER BY r.code ASC
	`, projectID)
	if err != nil {
		return nil, "", err
	}
	defer reqRows.Close()

	for reqRows.Next() {
		var req ExportRequirement
		if err := reqRows.Scan(&req.Code, &req.Description, &req.Module, &req.TestCaseCode); err != nil {
			return nil, "", err
		}
		req.Mandatory = "Yes"
		bundle.Requirements = append(bundle.Requirements, req)
	}
	if err := reqRows.Err(); err != nil {
		return nil, "", err
	}

	f, err := BuildWorkbook(e.templatePath, bundle)
	if err != nil {
		return nil, "", err
	}
	safeCode := strings.ToLower(strings.ReplaceAll(projCode, " ", "-"))
	filename := fmt.Sprintf("verity-qa-project-%s.xlsx", safeCode)
	return f, filename, nil
}

// ExportLibrary exports the global reusable test case library into the 12-sheet workbook.
func (e *Exporter) ExportLibrary(ctx context.Context, actor *auth.SessionUser) (*excelize.File, string, error) {
	bundle := ExportBundle{
		ProjectName:    "Verity QA · Global Test Case Library",
		ReleaseVersion: "Library Snapshot",
		BuildVersion:   time.Now().Format("2006-01-02"),
		OwnerName:      actor.FullName,
	}

	rows, err := e.pool.Query(ctx, `
		SELECT tc.code, cat.name, tc.module, COALESCE(NULLIF(v.scenario_type, ''), tc.scenario_type, 'Positive'),
		       v.title, v.description,
		       v.preconditions, v.test_inputs, v.steps, v.expected_result,
		       tc.priority, cu.full_name
		FROM test_cases tc
		JOIN test_categories cat ON cat.id = tc.category_id
		JOIN test_case_versions v ON v.test_case_id = tc.id AND v.version_number = tc.current_version_number
		JOIN users cu ON cu.id = tc.created_by
		WHERE tc.status <> 'Archived'
		ORDER BY tc.code ASC
	`)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()

	for rows.Next() {
		var tc ExportTestCase
		var stepsRaw []byte
		if err := rows.Scan(&tc.Code, &tc.Category, &tc.Module, &tc.ScenarioType, &tc.Title, &tc.Description,
			&tc.Preconditions, &tc.Inputs, &stepsRaw, &tc.ExpectedResult, &tc.Priority, &tc.Assignee); err != nil {
			return nil, "", err
		}
		var steps []string
		_ = json.Unmarshal(stepsRaw, &steps)
		for i, s := range steps {
			if i > 0 {
				tc.Steps += "\n"
			}
			tc.Steps += fmt.Sprintf("%d. %s", i+1, s)
		}
		tc.TestID = "TST-" + tc.Code
		bundle.TestCases = append(bundle.TestCases, tc)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}

	f, err := BuildWorkbook(e.templatePath, bundle)
	if err != nil {
		return nil, "", err
	}
	return f, "verity-qa-test-library.xlsx", nil
}

// ExportDefects exports defects filtered by project and optional testing instance.
func (e *Exporter) ExportDefects(ctx context.Context, actor *auth.SessionUser, projectID, instanceID int64) (*excelize.File, string, error) {
	isAdmin := actor != nil && actor.Role == "admin"
	var actorID int64
	if actor != nil {
		actorID = actor.ID
	}

	bundle := ExportBundle{
		ProjectName:    "Verity QA · Defect Export",
		ReleaseVersion: "Defect Register",
		BuildVersion:   time.Now().Format("2006-01-02"),
		OwnerName:      actor.FullName,
	}

	rows, err := e.pool.Query(ctx, `
		SELECT DISTINCT d.code, COALESCE(tc.code, ''), COALESCE(te.id, 0), COALESCE(te.executed_at, d.created_at),
		       d.title, d.description, d.reproduction_steps, d.expected_behavior, d.actual_behavior,
		       d.severity, d.priority, ru.full_name, COALESCE(au.full_name, ''), d.created_at, d.status
		FROM defects d
		JOIN projects p ON p.id = d.project_id
		JOIN users ru ON ru.id = d.reported_by
		LEFT JOIN users au ON au.id = d.assignee_id
		LEFT JOIN test_cases tc ON tc.id = d.test_case_id
		LEFT JOIN test_executions te ON te.id = d.test_execution_id
		LEFT JOIN test_instance_cases tic ON tic.id = te.test_instance_case_id
		WHERE ($1 = TRUE OR p.owner_id = $2 OR EXISTS (
		          SELECT 1 FROM project_members pm WHERE pm.project_id = p.id AND pm.user_id = $2
		      ))
		  AND ($3 = 0 OR d.project_id = $3)
		  AND ($4 = 0 OR tic.testing_instance_id = $4)
		ORDER BY d.code ASC
	`, isAdmin, actorID, projectID, instanceID)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()

	for rows.Next() {
		var d ExportDefect
		var exID int64
		var exAt time.Time
		var stepsRaw []byte
		if err := rows.Scan(&d.Code, &d.TestCaseCode, &exID, &exAt,
			&d.Title, &d.Description, &stepsRaw, &d.Expected, &d.Actual,
			&d.Severity, &d.Priority, &d.ReportedBy, &d.AssignedTo, &d.ReportedDate, &d.Status); err != nil {
			return nil, "", err
		}
		if exID > 0 {
			d.ExecCode = fmt.Sprintf("EXE-%s-%03d", exAt.Format("20060102"), exID)
		}
		var steps []string
		_ = json.Unmarshal(stepsRaw, &steps)
		d.Steps = strings.Join(steps, "\n")
		bundle.Defects = append(bundle.Defects, d)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}

	f, err := BuildWorkbook(e.templatePath, bundle)
	if err != nil {
		return nil, "", err
	}
	return f, "verity-qa-defects.xlsx", nil
}

// writeTableRows clears template sample rows starting at row 6 while preserving row 6 styles & formulas,
// then writes the provided rows starting at row 6.
func writeTableRows(f *excelize.File, sheet string, numCols int, rows [][]any) error {
	existing, err := f.GetRows(sheet)
	if err != nil {
		return fmt.Errorf("reading %s: %w", sheet, err)
	}

	// Capture row 6 formulas and styles before clearing.
	formulas := make([]string, numCols)
	styles := make([]int, numCols)
	for c := 1; c <= numCols; c++ {
		cell, _ := excelize.CoordinatesToCellName(c, 6)
		formulas[c-1], _ = f.GetCellFormula(sheet, cell)
		styles[c-1], _ = f.GetCellStyle(sheet, cell)
	}

	// Clear existing sample data rows (6..len(existing)).
	for r := 6; r <= len(existing); r++ {
		for c := 1; c <= numCols; c++ {
			cell, _ := excelize.CoordinatesToCellName(c, r)
			_ = f.SetCellValue(sheet, cell, nil)
		}
	}

	// Write new rows starting at row 6, cloning formulas and styles.
	for i, row := range rows {
		rNum := 6 + i
		for c := 1; c <= numCols; c++ {
			cell, _ := excelize.CoordinatesToCellName(c, rNum)
			if styles[c-1] != 0 {
				_ = f.SetCellStyle(sheet, cell, cell, styles[c-1])
			}
			if formulas[c-1] != "" {
				adjusted := shiftFormulaRow(formulas[c-1], 6, rNum)
				_ = f.SetCellFormula(sheet, cell, adjusted)
				continue
			}
			if c-1 < len(row) && row[c-1] != nil {
				_ = f.SetCellValue(sheet, cell, row[c-1])
			}
		}
	}
	return nil
}

var cellRowRefRe = regexp.MustCompile(`(\$?[A-Z]{1,3})(\$?)(\d+)`)

// shiftFormulaRow updates relative row references (e.g. A6 -> A7, keeping $A$6 anchored).
func shiftFormulaRow(formula string, fromRow, toRow int) string {
	if fromRow == toRow {
		return formula
	}
	fromStr := strconv.Itoa(fromRow)
	toStr := strconv.Itoa(toRow)
	return cellRowRefRe.ReplaceAllStringFunc(formula, func(match string) string {
		parts := cellRowRefRe.FindStringSubmatch(match)
		if len(parts) == 4 && parts[2] == "" && parts[3] == fromStr {
			return parts[1] + toStr
		}
		return match
	})
}
