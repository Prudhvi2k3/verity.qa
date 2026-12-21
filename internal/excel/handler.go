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
	Summary          *ImportSummary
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

// ShowImport handles GET /import.
func (h *Handler) ShowImport(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	if actor == nil || (actor.Role != "admin" && actor.Role != "qa_lead") {
		http.Error(w, "forbidden: only administrators and QA leads can import workbooks", http.StatusForbidden)
		return
	}
	projs, _ := h.projectRepo.List(r.Context(), actor, "", "", "name")
	h.renderer.RenderStatus(w, r, http.StatusOK, "import.html", ImportPageData{
		Shell:     web.ShellDataForUser("Import Workbook | Verity QA", "Import workbook", "library", actor),
		Projects:  projs,
		CanImport: true,
	})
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
		Shell:     web.ShellDataForUser("Import Workbook | Verity QA", "Import workbook", "library", actor),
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

	summary, valErrs, err := ImportWorkbook(r.Context(), h.pool, wb, projID, actor)
	if err != nil {
		if errors.Is(err, ErrValidationFailed) {
			data.ValidationErrors = valErrs
			data.Error = fmt.Sprintf("Workbook validation failed with %d issue(s). No records were imported.", len(valErrs))
			h.renderer.RenderStatus(w, r, http.StatusUnprocessableEntity, "import.html", data)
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
