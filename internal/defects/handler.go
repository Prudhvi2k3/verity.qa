package defects

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"verity-qa/internal/auth"
	"verity-qa/internal/executions"
	"verity-qa/internal/library"
	"verity-qa/internal/projects"
	"verity-qa/internal/users"
	"verity-qa/internal/web"
)

// ListPageData is the view model for defects.html.
type ListPageData struct {
	Shell      web.ShellData
	Defects    []Defect
	Projects   []projects.Project
	AllUsers   []users.User
	TestCases  []library.TestCase
	FailedRuns []FailedExecutionOption
	Severities []string
	Priorities []string
	Statuses   []string
	Filter     ListFilter
	CanCreate  bool
	Notice     string
	Error      string
}

// DetailPageData is the view model for defect_detail.html.
type DetailPageData struct {
	Shell      web.ShellData
	Defect     Defect
	Evidence   []executions.EvidenceItem
	AuditLogs  []AuditEntry
	AllUsers   []users.User
	Severities []string
	Priorities []string
	Statuses   []string
	StepsText  string
	UserRole   string
	CanEdit    bool
	Notice     string
	Error      string
}

// Handler serves Defect Management endpoints.
type Handler struct {
	repo        Repository
	projectRepo projects.Repository
	userRepo    users.Repository
	libraryRepo library.Repository
	storage     *executions.LocalEvidenceStorage
	renderer    *web.Renderer
}

// NewHandler creates a defects Handler.
func NewHandler(
	repo Repository,
	projectRepo projects.Repository,
	userRepo users.Repository,
	libraryRepo library.Repository,
	storage *executions.LocalEvidenceStorage,
	renderer *web.Renderer,
) *Handler {
	return &Handler{
		repo:        repo,
		projectRepo: projectRepo,
		userRepo:    userRepo,
		libraryRepo: libraryRepo,
		storage:     storage,
		renderer:    renderer,
	}
}

// ListDefects handles GET /defects.
func (h *Handler) ListDefects(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	filter := parseFilter(r)

	data, err := h.buildListData(r, actor, filter, "", "")
	if err != nil {
		data.Error = "Unable to load defects."
		h.renderListOrTable(w, r, http.StatusInternalServerError, data)
		return
	}
	h.renderListOrTable(w, r, http.StatusOK, data)
}

// CreateDefect handles POST /defects.
func (h *Handler) CreateDefect(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())

	r.Body = http.MaxBytesReader(w, r.Body, executions.MaxEvidenceBytes+1024*512)
	contentType := r.Header.Get("Content-Type")
	if strings.HasPrefix(contentType, "multipart/form-data") {
		if err := r.ParseMultipartForm(executions.MaxEvidenceBytes); err != nil {
			h.renderListError(w, r, actor, http.StatusBadRequest, "Upload failed: file exceeds 10 MB or form is invalid.")
			return
		}
	} else {
		if err := r.ParseForm(); err != nil {
			h.renderListError(w, r, actor, http.StatusBadRequest, "Invalid form submission.")
			return
		}
	}

	projID, _ := strconv.ParseInt(r.FormValue("project_id"), 10, 64)
	var execPtr, tcPtr, assigneePtr *int64
	if eid, err := strconv.ParseInt(r.FormValue("test_execution_id"), 10, 64); err == nil && eid > 0 {
		execPtr = &eid
	}
	if tcid, err := strconv.ParseInt(r.FormValue("test_case_id"), 10, 64); err == nil && tcid > 0 {
		tcPtr = &tcid
	}
	if aid, err := strconv.ParseInt(r.FormValue("assignee_id"), 10, 64); err == nil && aid > 0 {
		assigneePtr = &aid
	}

	input := CreateInput{
		ProjectID:         projID,
		TestExecutionID:   execPtr,
		TestCaseID:        tcPtr,
		Title:             strings.TrimSpace(r.FormValue("title")),
		Description:       strings.TrimSpace(r.FormValue("description")),
		ExpectedBehavior:  strings.TrimSpace(r.FormValue("expected_behavior")),
		ActualBehavior:    strings.TrimSpace(r.FormValue("actual_behavior")),
		ReproductionSteps: ParseSteps(r.FormValue("reproduction_steps")),
		Severity:          strings.TrimSpace(r.FormValue("severity")),
		Priority:          strings.TrimSpace(r.FormValue("priority")),
		Status:            strings.TrimSpace(r.FormValue("status")),
		AssigneeID:        assigneePtr,
	}

	if input.ProjectID <= 0 || input.Title == "" {
		h.renderListError(w, r, actor, http.StatusUnprocessableEntity, "Project and defect title are required.")
		return
	}

	var evInput *executions.NewEvidenceInput
	if strings.HasPrefix(contentType, "multipart/form-data") && h.storage != nil {
		if file, header, err := r.FormFile("evidence"); err == nil {
			defer file.Close()
			key, safeName, mime, size, saveErr := h.storage.Save(header.Filename, file)
			if saveErr != nil {
				h.renderListError(w, r, actor, http.StatusUnprocessableEntity, saveErr.Error())
				return
			}
			evInput = &executions.NewEvidenceInput{
				FileName:      safeName,
				ContentType:   mime,
				FileSizeBytes: size,
				StorageKey:    key,
			}
		}
	}

	created, err := h.repo.Create(r.Context(), input, evInput, actor)
	if err != nil {
		if evInput != nil && h.storage != nil {
			h.storage.Delete(evInput.StorageKey)
		}
		status := http.StatusInternalServerError
		if errors.Is(err, ErrForbidden) {
			status = http.StatusForbidden
		} else if errors.Is(err, ErrInvalidSeverity) || errors.Is(err, ErrInvalidPriority) || errors.Is(err, ErrInvalidStatus) {
			status = http.StatusUnprocessableEntity
		}
		h.renderListError(w, r, actor, status, err.Error())
		return
	}

	data, _ := h.buildListData(r, actor, ListFilter{}, "Reported "+created.Code+" · "+created.Title+".", "")
	if web.IsHTMX(r) {
		w.Header().Set("HX-Trigger", "closeModals")
		h.renderer.RenderBlock(w, http.StatusOK, "defects.html", "defects_content", data)
		return
	}
	http.Redirect(w, r, "/defects/"+strconv.FormatInt(created.ID, 10), http.StatusSeeOther)
}

// ShowDefect handles GET /defects/{id}.
func (h *Handler) ShowDefect(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	h.renderDetail(w, r, actor, id, "", "")
}

// UpdateDefect handles POST /defects/{id}/update.
func (h *Handler) UpdateDefect(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		h.renderDetail(w, r, actor, id, "", "Invalid form submission.")
		return
	}

	var assigneePtr *int64
	if aid, err := strconv.ParseInt(r.FormValue("assignee_id"), 10, 64); err == nil && aid > 0 {
		assigneePtr = &aid
	}

	input := UpdateInput{
		Title:             strings.TrimSpace(r.FormValue("title")),
		Description:       strings.TrimSpace(r.FormValue("description")),
		ExpectedBehavior:  strings.TrimSpace(r.FormValue("expected_behavior")),
		ActualBehavior:    strings.TrimSpace(r.FormValue("actual_behavior")),
		ReproductionSteps: ParseSteps(r.FormValue("reproduction_steps")),
		Severity:          strings.TrimSpace(r.FormValue("severity")),
		Priority:          strings.TrimSpace(r.FormValue("priority")),
		Status:            strings.TrimSpace(r.FormValue("status")),
		AssigneeID:        assigneePtr,
	}
	if input.Title == "" {
		h.renderDetail(w, r, actor, id, "", "Defect title is required.")
		return
	}

	updated, err := h.repo.Update(r.Context(), id, input, actor)
	if err != nil {
		if errors.Is(err, ErrForbidden) {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		if errors.Is(err, ErrDefectNotFound) {
			http.NotFound(w, r)
			return
		}
		h.renderDetail(w, r, actor, id, "", err.Error())
		return
	}

	if web.IsHTMX(r) {
		w.Header().Set("HX-Trigger", "closeModals")
		h.renderDetail(w, r, actor, id, "Updated "+updated.Code+" ("+updated.Status+").", "")
		return
	}
	http.Redirect(w, r, "/defects/"+strconv.FormatInt(id, 10), http.StatusSeeOther)
}

// AddEvidence handles POST /defects/{id}/evidence.
func (h *Handler) AddEvidence(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, executions.MaxEvidenceBytes+1024*512)
	if err := r.ParseMultipartForm(executions.MaxEvidenceBytes); err != nil {
		h.renderDetail(w, r, actor, id, "", "Upload failed: file exceeds 10 MB limit or form is invalid.")
		return
	}
	if h.storage == nil {
		h.renderDetail(w, r, actor, id, "", "Evidence storage is not configured.")
		return
	}

	file, header, err := r.FormFile("evidence")
	if err != nil {
		h.renderDetail(w, r, actor, id, "", "Please select a file to upload.")
		return
	}
	defer file.Close()

	key, safeName, mime, size, err := h.storage.Save(header.Filename, file)
	if err != nil {
		h.renderDetail(w, r, actor, id, "", err.Error())
		return
	}

	ev := executions.NewEvidenceInput{
		FileName:      safeName,
		ContentType:   mime,
		FileSizeBytes: size,
		StorageKey:    key,
	}
	if err := h.repo.AddEvidence(r.Context(), id, ev, actor); err != nil {
		h.storage.Delete(key)
		if errors.Is(err, ErrForbidden) {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		h.renderDetail(w, r, actor, id, "", err.Error())
		return
	}

	if web.IsHTMX(r) {
		h.renderDetail(w, r, actor, id, "Attached "+safeName+".", "")
		return
	}
	http.Redirect(w, r, "/defects/"+strconv.FormatInt(id, 10), http.StatusSeeOther)
}

// DownloadEvidence handles GET /defects/evidence/{evidenceID}.
func (h *Handler) DownloadEvidence(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	evID, err := strconv.ParseInt(chi.URLParam(r, "evidenceID"), 10, 64)
	if err != nil || evID <= 0 {
		http.NotFound(w, r)
		return
	}

	ev, err := h.repo.GetEvidenceForDownload(r.Context(), evID, actor)
	if err != nil {
		if errors.Is(err, ErrEvidenceNotFound) {
			http.NotFound(w, r)
			return
		}
		if errors.Is(err, ErrForbidden) {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		http.Error(w, "Unable to retrieve evidence.", http.StatusInternalServerError)
		return
	}

	if h.storage == nil {
		http.NotFound(w, r)
		return
	}
	fullPath, err := h.storage.ResolvePath(ev.StorageKey)
	if err != nil {
		http.Error(w, "Invalid evidence path.", http.StatusBadRequest)
		return
	}
	if _, err := os.Stat(fullPath); err != nil {
		http.NotFound(w, r)
		return
	}

	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", ev.FileName))
	if ev.ContentType != "" {
		w.Header().Set("Content-Type", ev.ContentType)
	}
	http.ServeFile(w, r, fullPath)
}

func (h *Handler) buildListData(r *http.Request, actor *auth.SessionUser, filter ListFilter, notice, errMsg string) (ListPageData, error) {
	list, err := h.repo.List(r.Context(), actor, filter)
	if err != nil {
		return ListPageData{}, err
	}
	projs, _ := h.projectRepo.List(r.Context(), actor, "", "", "name")
	allUsers, _ := h.userRepo.ListActive(r.Context())
	var tcs []library.TestCase
	if h.libraryRepo != nil {
		res, _ := h.libraryRepo.List(r.Context(), library.ListFilter{Page: 1, PageSize: 50, SortBy: "name"})
		tcs = res.Items
	}
	failedRuns, _ := h.repo.ListFailedExecutions(r.Context(), actor)

	canCreate := actor != nil && actor.Role != "viewer" && (actor.Role == "admin" || len(projs) > 0)
	return ListPageData{
		Shell:      web.ShellDataForUser("Defects | Verity QA", "Defects", "defects", actor),
		Defects:    list,
		Projects:   projs,
		AllUsers:   allUsers,
		TestCases:  tcs,
		FailedRuns: failedRuns,
		Severities: ValidSeverities,
		Priorities: ValidPriorities,
		Statuses:   ValidStatuses,
		Filter:     filter,
		CanCreate:  canCreate,
		Notice:     notice,
		Error:      errMsg,
	}, nil
}

func (h *Handler) renderDetail(w http.ResponseWriter, r *http.Request, actor *auth.SessionUser, id int64, notice, errMsg string) {
	d, evs, logs, role, err := h.repo.GetDetail(r.Context(), id, actor)
	if err != nil {
		if errors.Is(err, ErrDefectNotFound) {
			http.NotFound(w, r)
			return
		}
		if errors.Is(err, ErrForbidden) {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		http.Error(w, "Failed to load defect.", http.StatusInternalServerError)
		return
	}

	allUsers, _ := h.userRepo.ListActive(r.Context())
	data := DetailPageData{
		Shell:      web.ShellDataForUser(d.Code+" | Verity QA", d.Code, "defects", actor),
		Defect:     d,
		Evidence:   evs,
		AuditLogs:  logs,
		AllUsers:   allUsers,
		Severities: ValidSeverities,
		Priorities: ValidPriorities,
		Statuses:   ValidStatuses,
		StepsText:  strings.Join(d.ReproductionSteps, "\n"),
		UserRole:   role,
		CanEdit:    CanEditDefect(actor, role),
		Notice:     notice,
		Error:      errMsg,
	}

	if web.IsHTMX(r) && r.Header.Get("HX-Target") == "defect-detail-content" {
		h.renderer.RenderBlock(w, http.StatusOK, "defect_detail.html", "defect_detail_content", data)
		return
	}
	h.renderer.RenderStatus(w, r, http.StatusOK, "defect_detail.html", data)
}

func (h *Handler) renderListOrTable(w http.ResponseWriter, r *http.Request, status int, data ListPageData) {
	if web.IsHTMX(r) && r.Header.Get("HX-Target") == "defects-table" {
		h.renderer.RenderBlock(w, status, "defects.html", "defects_table", data)
		return
	}
	h.renderer.RenderStatus(w, r, status, "defects.html", data)
}

func (h *Handler) renderListError(w http.ResponseWriter, r *http.Request, actor *auth.SessionUser, status int, msg string) {
	data, _ := h.buildListData(r, actor, ListFilter{}, "", msg)
	if web.IsHTMX(r) {
		w.Header().Set("HX-Trigger", "closeModals")
		h.renderer.RenderBlock(w, status, "defects.html", "defects_content", data)
		return
	}
	h.renderer.RenderStatus(w, r, status, "defects.html", data)
}

func parseFilter(r *http.Request) ListFilter {
	projID, _ := strconv.ParseInt(r.URL.Query().Get("project"), 10, 64)
	assigneeID, _ := strconv.ParseInt(r.URL.Query().Get("assignee"), 10, 64)
	return ListFilter{
		Query:      strings.TrimSpace(r.URL.Query().Get("q")),
		ProjectID:  projID,
		Severity:   strings.TrimSpace(r.URL.Query().Get("severity")),
		Status:     strings.TrimSpace(r.URL.Query().Get("status")),
		AssigneeID: assigneeID,
		SortBy:     strings.TrimSpace(r.URL.Query().Get("sort")),
	}
}
