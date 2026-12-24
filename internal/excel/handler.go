package excel

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/xuri/excelize/v2"

	"verity-qa/internal/auth"
	"verity-qa/internal/projects"
	"verity-qa/internal/web"
)

const MaxWorkbookBytes = 15 << 20 // 15 MB

// ImportPageData is the view model for import.html.
type ImportPageData struct {
	Shell            web.ShellData
	Projects         []projects.Project
	SelectedProjID   int64
	ValidationErrors []ValidationError
	ModifiedCases    []ModifiedTestCase
	UpdateExisting   bool
	Summary          *ImportSummary
	BulkSummary      *BulkSummary
	CanImport        bool
	Error            string
}

// Handler serves Excel export and import HTTP endpoints.
type Handler struct {
	exporter    *Exporter
	pool        *pgxpool.Pool
	projectRepo projects.Repository
	renderer    *web.Renderer
}

// NewHandler creates an excel Handler.
func NewHandler(exporter *Exporter, pool *pgxpool.Pool, projectRepo projects.Repository, renderer *web.Renderer) *Handler {
	return &Handler{
		exporter:    exporter,
		pool:        pool,
		projectRepo: projectRepo,
		renderer:    renderer,
	}
}

// ExportInstance handles GET /executions/{id}/export.
func (h *Handler) ExportInstance(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}

	f, filename, err := h.exporter.ExportTestingInstance(r.Context(), id, actor)
	if err != nil {
		http.Error(w, "Unable to export testing instance: "+err.Error(), http.StatusForbidden)
		return
	}
	defer func() { _ = f.Close() }()

	writeWorkbookResponse(w, f, filename)
}

// ExportLibrary handles GET /library/export.
func (h *Handler) ExportLibrary(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	f, filename, err := h.exporter.ExportLibrary(r.Context(), actor)
	if err != nil {
		http.Error(w, "Unable to export test case library.", http.StatusInternalServerError)
		return
	}
	defer func() { _ = f.Close() }()

	writeWorkbookResponse(w, f, filename)
}

// ExportDefects handles GET /defects/export.
func (h *Handler) ExportDefects(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	projID, _ := strconv.ParseInt(r.URL.Query().Get("project"), 10, 64)
	instID, _ := strconv.ParseInt(r.URL.Query().Get("instance"), 10, 64)

	f, filename, err := h.exporter.ExportDefects(r.Context(), actor, projID, instID)
	if err != nil {
		http.Error(w, "Unable to export defects.", http.StatusInternalServerError)
		return
	}
	defer func() { _ = f.Close() }()

	writeWorkbookResponse(w, f, filename)
}

// ExportProject handles GET /projects/{id}/export.
func (h *Handler) ExportProject(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	projectID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || projectID <= 0 {
		http.NotFound(w, r)
		return
	}
	f, filename, err := h.exporter.ExportProject(r.Context(), projectID, actor)
	if err != nil {
		http.Error(w, "Unable to export project: "+err.Error(), http.StatusForbidden)
		return
	}
	writeWorkbookResponse(w, f, filename)
}

// ShowImport handles GET /import.
func (h *Handler) ShowImport(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	if actor == nil || (actor.Role != "admin" && actor.Role != "qa_lead") {
		http.Error(w, "forbidden: only administrators and QA leads can import workbooks", http.StatusForbidden)
		return
	}
	projs, _ := h.projectRepo.List(r.Context(), actor, "", "", "name")
	h.renderer.RenderStatus(w, r, http.StatusOK, "import.html", ImportPageData{
		Shell:     web.ShellDataForUser("Bulk Import | Verity QA", "Bulk import", "import", actor),
		Projects:  projs,
		CanImport: true,
	})
}

// HandleBulkImport handles POST /import/bulk for .csv or single-sheet .xlsx test cases & projects.
func (h *Handler) HandleBulkImport(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	if actor == nil || (actor.Role != "admin" && actor.Role != "qa_lead") {
		http.Error(w, "forbidden: only administrators and QA leads can import data", http.StatusForbidden)
		return
	}

	projs, _ := h.projectRepo.List(r.Context(), actor, "", "", "name")
	data := ImportPageData{
		Shell:     web.ShellDataForUser("Bulk Import | Verity QA", "Bulk import", "import", actor),
		Projects:  projs,
		CanImport: true,
	}

	r.Body = http.MaxBytesReader(w, r.Body, MaxWorkbookBytes+1024*512)
	if err := r.ParseMultipartForm(MaxWorkbookBytes); err != nil {
		data.Error = "Upload failed: file exceeds 15 MB limit or form is invalid."
		h.renderer.RenderStatus(w, r, http.StatusBadRequest, "import.html", data)
		return
	}

	target := strings.TrimSpace(r.FormValue("target"))
	file, header, err := r.FormFile("bulk_file")
	if err != nil {
		data.Error = "Please select a .csv or .xlsx file to upload."
		h.renderer.RenderStatus(w, r, http.StatusUnprocessableEntity, "import.html", data)
		return
	}
	defer file.Close()

	rows, err := ReadTabularRows(header.Filename, file)
	if err != nil {
		data.Error = err.Error()
		h.renderer.RenderStatus(w, r, http.StatusUnprocessableEntity, "import.html", data)
		return
	}

	var sum BulkSummary
	var valErrs []ValidationError
	switch target {
	case "users":
		if actor.Role != "admin" {
			http.Error(w, "forbidden: only administrators can bulk import users", http.StatusForbidden)
			return
		}
		sum, valErrs, err = BulkImportUsers(r.Context(), h.pool, rows, actor)
	case "projects":
		sum, valErrs, err = BulkImportProjects(r.Context(), h.pool, rows, actor)
	case "members":
		sum, valErrs, err = BulkImportMembers(r.Context(), h.pool, rows)
	case "executions":
		sum, valErrs, err = BulkImportExecutions(r.Context(), h.pool, rows, actor)
	case "defects":
		sum, valErrs, err = BulkImportDefects(r.Context(), h.pool, rows, actor)
	default:
		sum, valErrs, err = BulkImportTestCases(r.Context(), h.pool, rows, actor)
	}

	if err != nil {
		if errors.Is(err, ErrValidationFailed) {
			data.ValidationErrors = valErrs
			data.Error = fmt.Sprintf("Bulk validation failed with %d issue(s). No records were imported.", len(valErrs))
			h.renderer.RenderStatus(w, r, http.StatusUnprocessableEntity, "import.html", data)
			return
		}
		data.Error = "Bulk import failed: " + err.Error()
		h.renderer.RenderStatus(w, r, http.StatusInternalServerError, "import.html", data)
		return
	}

	data.BulkSummary = &sum
	h.renderer.RenderStatus(w, r, http.StatusOK, "import.html", data)
}

// DownloadSampleCSV serves downloadable CSV templates for quick bulk import.
func (h *Handler) DownloadSampleCSV(w http.ResponseWriter, r *http.Request) {
	kind := chi.URLParam(r, "kind")
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	switch kind {
	case "users.csv":
		w.Header().Set("Content-Disposition", `attachment; filename="verity-users-template.csv"`)
		_, _ = w.Write([]byte("full_name,email,role,initial_password,avatar_tone\nMaya Chen,maya@company.com,qa_lead,StrongPass123!,violet\nRavi Patel,ravi@company.com,qa_engineer,StrongPass123!,blue\n"))
	case "projects.csv":
		w.Header().Set("Content-Disposition", `attachment; filename="verity-projects-template.csv"`)
		_, _ = w.Write([]byte("code,name,description,owner_email,status\nPRJ-101,Customer Portal,External web portal,maya@company.com,Active\nPRJ-102,Billing Service,Invoicing and payments API,maya@company.com,Active\n"))
	case "members.csv":
		w.Header().Set("Content-Disposition", `attachment; filename="verity-members-template.csv"`)
		_, _ = w.Write([]byte("project_code,user_email,project_role\nPRJ-101,ravi@company.com,qa_engineer\nPRJ-102,ravi@company.com,qa_lead\n"))
	case "executions.csv":
		w.Header().Set("Content-Disposition", `attachment; filename="verity-executions-template.csv"`)
		_, _ = w.Write([]byte("project_code,instance_name,build_version,environment,test_case_code,assignee_email,executed_by_email,status,actual_result,notes\nPRJ-101,Sprint 1 Regression,1.0.0-rc.1,Staging,TC-1001,ravi@company.com,ravi@company.com,Passed,Login succeeded,Verified on Chrome\n"))
	case "defects.csv":
		w.Header().Set("Content-Disposition", `attachment; filename="verity-defects-template.csv"`)
		_, _ = w.Write([]byte("code,project_code,test_case_code,title,description,severity,priority,status,assignee_email,expected_behavior,actual_behavior\nBUG-501,PRJ-101,TC-1001,Login timeout on slow network,Request times out after 2s,High,P1,Open,ravi@company.com,Completes within 5s,Times out at 2s\n"))
	default:
		w.Header().Set("Content-Disposition", `attachment; filename="verity-test-cases-template.csv"`)
		_, _ = w.Write([]byte("code,title,category,module,priority,status,preconditions,inputs,steps,expected_result\nTC-3001,Verify user login,Account security,Authentication,Critical,Approved,Active user exists,valid@example.com,1. Open login; 2. Submit credentials,User is signed in\n"))
	}
}

// HandleImport handles POST /import (validates all 12 sheets before importing in a DB transaction).
func (h *Handler) HandleImport(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	if actor == nil || (actor.Role != "admin" && actor.Role != "qa_lead") {
		http.Error(w, "forbidden: only administrators and QA leads can import workbooks", http.StatusForbidden)
		return
	}

	projs, _ := h.projectRepo.List(r.Context(), actor, "", "", "name")
	data := ImportPageData{
		Shell:     web.ShellDataForUser("Bulk Import | Verity QA", "Bulk import", "import", actor),
		Projects:  projs,
		CanImport: true,
	}

	r.Body = http.MaxBytesReader(w, r.Body, MaxWorkbookBytes+1024*512)
	if err := r.ParseMultipartForm(MaxWorkbookBytes); err != nil {
		data.Error = "Upload failed: file exceeds 15 MB limit or form is invalid."
		h.renderer.RenderStatus(w, r, http.StatusBadRequest, "import.html", data)
		return
	}

	projID, _ := strconv.ParseInt(r.FormValue("project_id"), 10, 64)
	data.SelectedProjID = projID
	if projID <= 0 {
		data.Error = "Please select a target project for imported requirements and defects."
		h.renderer.RenderStatus(w, r, http.StatusUnprocessableEntity, "import.html", data)
		return
	}

	file, header, err := r.FormFile("workbook")
	if err != nil {
		data.Error = "Please select an .xlsx workbook file to upload."
		h.renderer.RenderStatus(w, r, http.StatusUnprocessableEntity, "import.html", data)
		return
	}
	defer file.Close()

	if !strings.EqualFold(filepath.Ext(header.Filename), ".xlsx") {
		data.Error = "Only .xlsx Excel workbooks are supported."
		h.renderer.RenderStatus(w, r, http.StatusUnprocessableEntity, "import.html", data)
		return
	}

	wb, err := excelize.OpenReader(file)
	if err != nil {
		data.Error = "Unable to read .xlsx file: " + err.Error()
		h.renderer.RenderStatus(w, r, http.StatusUnprocessableEntity, "import.html", data)
		return
	}
	defer func() { _ = wb.Close() }()

	updateExisting := r.FormValue("update_existing") == "1" || r.FormValue("update_existing") == "true"
	summary, valErrs, err := ImportWorkbookWithOptions(r.Context(), h.pool, wb, projID, actor, updateExisting)
	if err != nil {
		if errors.Is(err, ErrValidationFailed) {
			data.ValidationErrors = valErrs
			data.Error = fmt.Sprintf("Workbook validation failed with %d issue(s). No records were imported.", len(valErrs))
			h.renderer.RenderStatus(w, r, http.StatusUnprocessableEntity, "import.html", data)
			return
		}
		if errors.Is(err, ErrModifiedTestCasesConfirm) {
			data.ModifiedCases = summary.ModifiedCases
			data.UpdateExisting = true
			data.Error = fmt.Sprintf("%d existing test case(s) were modified in Excel. Check 'Create new versions for modified test cases' and re-upload to create new versions.", len(summary.ModifiedCases))
			h.renderer.RenderStatus(w, r, http.StatusConflict, "import.html", data)
			return
		}
		data.Error = "Import failed: " + err.Error()
		h.renderer.RenderStatus(w, r, http.StatusInternalServerError, "import.html", data)
		return
	}

	data.Summary = &summary
	h.renderer.RenderStatus(w, r, http.StatusOK, "import.html", data)
}

func writeWorkbookResponse(w http.ResponseWriter, f *excelize.File, filename string) {
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		http.Error(w, "Failed to generate Excel file.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", filename))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = buf.WriteTo(w)
}
