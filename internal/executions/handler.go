package executions

import (
	"errors"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"verity-qa/internal/auth"
	"verity-qa/internal/projects"
	"verity-qa/internal/users"
	"verity-qa/internal/web"
)

// ListPageData is the view model for executions.html.
type ListPageData struct {
	Shell      web.ShellData
	Instances  []Instance
	Projects   []projects.Project
	Categories []CategoryOption
	AllUsers   []users.User
	Statuses   []string
	Filter     ListFilter
	CanCreate  bool
	Notice     string
	Error      string
}

// DetailPageData is the view model for execution_detail.html.
type DetailPageData struct {
	Shell       web.ShellData
	Instance    Instance
	Cases       []InstanceCase
	Dashboard   InstanceDashboard
	LibraryOpts []LibraryCaseOption
	Categories  []CategoryOption
	AllUsers    []users.User
	UserRole    string
	CanManage   bool
	Notice      string
	Error       string
}

// CaseRunPageData is the view model for execution_run.html.
type CaseRunPageData struct {
	Shell       web.ShellData
	Instance    Instance
	CaseItem    InstanceCase
	History     []ExecutionRecord
	ExecStatues []string
	UserRole    string
	CanExecute  bool
	PrevCase    *InstanceCase
	NextCase    *InstanceCase
	CaseIndex   int
	TotalCases  int
	Notice      string
	Error       string
}

// Handler serves testing instance, assignment, execution, and evidence endpoints.
type Handler struct {
	repo        Repository
	projectRepo projects.Repository
	userRepo    users.Repository
	storage     *LocalEvidenceStorage
	renderer    *web.Renderer
}

// NewHandler creates an executions Handler.
func NewHandler(repo Repository, projectRepo projects.Repository, userRepo users.Repository, storage *LocalEvidenceStorage, renderer *web.Renderer) *Handler {
	return &Handler{
		repo:        repo,
		projectRepo: projectRepo,
		userRepo:    userRepo,
		storage:     storage,
		renderer:    renderer,
	}
}

// ListInstances handles GET /executions.
func (h *Handler) ListInstances(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	filter := parseListFilter(r)

	data, err := h.buildListData(r, actor, filter, "", "")
	if err != nil {
		data.Error = "Unable to load testing instances."
		h.renderListOrTable(w, r, http.StatusInternalServerError, data)
		return
	}
	h.renderListOrTable(w, r, http.StatusOK, data)
}

// CreateInstance handles POST /executions.
func (h *Handler) CreateInstance(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	if err := r.ParseForm(); err != nil {
		h.renderListError(w, r, actor, http.StatusBadRequest, "Invalid form submission.")
		return
	}

	projID, _ := strconv.ParseInt(r.FormValue("project_id"), 10, 64)
	ownerID, _ := strconv.ParseInt(r.FormValue("owner_id"), 10, 64)
	targetDate := parseOptionalDate(r.FormValue("target_date"))

	var catIDs []int64
	for _, raw := range r.Form["category_ids"] {
		if cid, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64); err == nil && cid > 0 {
			catIDs = append(catIDs, cid)
		}
	}

	input := CreateInstanceInput{
		ProjectID:    projID,
		Name:         strings.TrimSpace(r.FormValue("name")),
		Description:  strings.TrimSpace(r.FormValue("description")),
		BuildVersion: strings.TrimSpace(r.FormValue("build_version")),
		Environment:  strings.TrimSpace(r.FormValue("environment")),
		CycleLabel:   strings.TrimSpace(r.FormValue("cycle_label")),
		OwnerID:      ownerID,
		TargetDate:   targetDate,
		CategoryIDs:  catIDs,
	}
	if input.ProjectID <= 0 || input.Name == "" {
		h.renderListError(w, r, actor, http.StatusUnprocessableEntity, "Project and testing instance name are required.")
		return
	}

	created, err := h.repo.CreateInstance(r.Context(), input, actor)
	if err != nil {
		status := http.StatusInternalServerError
		msg := "Failed to create testing instance."
		if errors.Is(err, ErrForbidden) {
			status = http.StatusForbidden
			msg = err.Error()
		}
		h.renderListError(w, r, actor, status, msg)
		return
	}

	data, _ := h.buildListData(r, actor, ListFilter{}, "Created testing instance "+created.Name+".", "")
	if web.IsHTMX(r) {
		w.Header().Set("HX-Trigger", "closeModals")
		h.renderer.RenderBlock(w, http.StatusOK, "executions.html", "executions_content", data)
		return
	}
	http.Redirect(w, r, "/executions/"+strconv.FormatInt(created.ID, 10), http.StatusSeeOther)
}

// ShowInstance handles GET /executions/{id}.
func (h *Handler) ShowInstance(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	h.renderDetail(w, r, actor, id, "", "")
}

// UpdateInstance handles POST /executions/{id}/update.
func (h *Handler) UpdateInstance(w http.ResponseWriter, r *http.Request) {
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

	ownerID, _ := strconv.ParseInt(r.FormValue("owner_id"), 10, 64)
	input := UpdateInstanceInput{
		Name:         strings.TrimSpace(r.FormValue("name")),
		Description:  strings.TrimSpace(r.FormValue("description")),
		BuildVersion: strings.TrimSpace(r.FormValue("build_version")),
		Environment:  strings.TrimSpace(r.FormValue("environment")),
		CycleLabel:   strings.TrimSpace(r.FormValue("cycle_label")),
		OwnerID:      ownerID,
		TargetDate:   parseOptionalDate(r.FormValue("target_date")),
	}
	if input.Name == "" || input.OwnerID <= 0 {
		h.renderDetail(w, r, actor, id, "", "Instance name and owner are required.")
		return
	}

	if _, err := h.repo.UpdateInstance(r.Context(), id, input, actor); err != nil {
		h.handleDetailErr(w, r, actor, id, err)
		return
	}

	if web.IsHTMX(r) {
		w.Header().Set("HX-Trigger", "closeModals")
		h.renderDetail(w, r, actor, id, "Testing instance updated.", "")
		return
	}
	http.Redirect(w, r, "/executions/"+strconv.FormatInt(id, 10), http.StatusSeeOther)
}

// TransitionInstance handles POST /executions/{id}/transition.
func (h *Handler) TransitionInstance(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	action := strings.TrimSpace(r.FormValue("action"))

	updated, err := h.repo.TransitionStatus(r.Context(), id, action, actor)
	if err != nil {
		h.handleDetailErr(w, r, actor, id, err)
		return
	}

	if web.IsHTMX(r) {
		h.renderDetail(w, r, actor, id, "Instance status updated to "+updated.Status+".", "")
		return
	}
	http.Redirect(w, r, "/executions/"+strconv.FormatInt(id, 10), http.StatusSeeOther)
}

// SearchLibrary handles GET /executions/{id}/library-search for HTMX modal filtering.
func (h *Handler) SearchLibrary(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	if _, _, _, _, err := h.repo.GetDetail(r.Context(), id, actor); err != nil {
		if errors.Is(err, ErrForbidden) {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		http.NotFound(w, r)
		return
	}

	q := strings.TrimSpace(r.URL.Query().Get("q"))
	var categoryID int64
	if value := r.URL.Query().Get("category_id"); value != "" {
		categoryID, err = strconv.ParseInt(value, 10, 64)
		if err != nil || categoryID < 0 {
			http.Error(w, "Invalid category filter.", http.StatusBadRequest)
			return
		}
	}
	availableOnly := false
	if value := r.URL.Query().Get("available_only"); value != "" {
		availableOnly, err = strconv.ParseBool(value)
		if err != nil {
			http.Error(w, "Invalid availability filter.", http.StatusBadRequest)
			return
		}
	}
	opts, err := h.repo.SearchLibraryCases(r.Context(), id, q, categoryID, availableOnly)
	if err != nil {
		http.Error(w, "Failed to search library.", http.StatusInternalServerError)
		return
	}

	h.renderer.RenderBlock(w, http.StatusOK, "execution_detail.html", "library_selector_list", DetailPageData{
		LibraryOpts: opts,
	})
}

// AddCases handles POST /executions/{id}/cases.
func (h *Handler) AddCases(w http.ResponseWriter, r *http.Request) {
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

	rawIDs := r.Form["test_case_ids"]
	var ids []int64
	for _, s := range rawIDs {
		if v, err := strconv.ParseInt(s, 10, 64); err == nil && v > 0 {
			ids = append(ids, v)
		}
	}
	if len(ids) == 0 {
		h.renderDetail(w, r, actor, id, "", "Select at least one test case to add.")
		return
	}

	var assigneePtr *int64
	if aid, err := strconv.ParseInt(r.FormValue("assignee_id"), 10, 64); err == nil && aid > 0 {
		assigneePtr = &aid
	}

	added, err := h.repo.AddCases(r.Context(), id, ids, assigneePtr, actor)
	if err != nil {
		h.handleDetailErr(w, r, actor, id, err)
		return
	}

	msg := fmt.Sprintf("Added %d test case(s) with pinned versions.", added)
	if added == 0 {
		msg = "Selected test cases are already in this testing instance."
	}

	if web.IsHTMX(r) {
		w.Header().Set("HX-Trigger", "closeModals")
		h.renderDetail(w, r, actor, id, msg, "")
		return
	}
	http.Redirect(w, r, "/executions/"+strconv.FormatInt(id, 10), http.StatusSeeOther)
}

// AssignCase handles POST /executions/{id}/cases/{caseItemID}/assign.
func (h *Handler) AssignCase(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	caseItemID, _ := strconv.ParseInt(chi.URLParam(r, "caseItemID"), 10, 64)
	if id <= 0 || caseItemID <= 0 {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()

	var assigneePtr *int64
	if aid, err := strconv.ParseInt(r.FormValue("assignee_id"), 10, 64); err == nil && aid > 0 {
		assigneePtr = &aid
	}

	if err := h.repo.AssignCase(r.Context(), id, caseItemID, assigneePtr, actor); err != nil {
		h.handleDetailErr(w, r, actor, id, err)
		return
	}

	if web.IsHTMX(r) {
		h.renderDetail(w, r, actor, id, "Test case assignment updated.", "")
		return
	}
	http.Redirect(w, r, "/executions/"+strconv.FormatInt(id, 10), http.StatusSeeOther)
}

// RemoveCase handles POST /executions/{id}/cases/{caseItemID}/remove.
func (h *Handler) RemoveCase(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	caseItemID, _ := strconv.ParseInt(chi.URLParam(r, "caseItemID"), 10, 64)
	if id <= 0 || caseItemID <= 0 {
		http.NotFound(w, r)
		return
	}

	if err := h.repo.RemoveCase(r.Context(), id, caseItemID, actor); err != nil {
		if errors.Is(err, ErrAlreadyExecuted) {
			h.renderDetail(w, r, actor, id, "", err.Error())
			return
		}
		h.handleDetailErr(w, r, actor, id, err)
		return
	}

	if web.IsHTMX(r) {
		h.renderDetail(w, r, actor, id, "Test case removed from instance.", "")
		return
	}
	http.Redirect(w, r, "/executions/"+strconv.FormatInt(id, 10), http.StatusSeeOther)
}

// ShowCaseExecution handles GET /executions/{id}/cases/{caseItemID}.
func (h *Handler) ShowCaseExecution(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	caseItemID, _ := strconv.ParseInt(chi.URLParam(r, "caseItemID"), 10, 64)
	if id <= 0 || caseItemID <= 0 {
		http.NotFound(w, r)
		return
	}
	h.renderCaseRun(w, r, actor, id, caseItemID, "", "")
}

// RecordExecution handles POST /executions/{id}/cases/{caseItemID}/run.
func (h *Handler) RecordExecution(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	caseItemID, _ := strconv.ParseInt(chi.URLParam(r, "caseItemID"), 10, 64)
	if id <= 0 || caseItemID <= 0 {
		http.NotFound(w, r)
		return
	}

	// Enforce 10 MB body limit + small form overhead.
	r.Body = http.MaxBytesReader(w, r.Body, MaxEvidenceBytes+1024*512)
	contentType := r.Header.Get("Content-Type")
	if strings.HasPrefix(contentType, "multipart/form-data") {
		if err := r.ParseMultipartForm(MaxEvidenceBytes); err != nil {
			h.renderCaseRun(w, r, actor, id, caseItemID, "", "Upload failed: file exceeds 10 MB limit or form is invalid.")
			return
		}
	} else {
		if err := r.ParseForm(); err != nil {
			h.renderCaseRun(w, r, actor, id, caseItemID, "", "Invalid form submission.")
			return
		}
	}

	input := RecordExecutionInput{
		Status:       strings.TrimSpace(r.FormValue("status")),
		ActualResult: strings.TrimSpace(r.FormValue("actual_result")),
		Notes:        strings.TrimSpace(r.FormValue("notes")),
	}
	if !isValidExecStatus(input.Status) {
		h.renderCaseRun(w, r, actor, id, caseItemID, "", "Please select a valid execution status.")
		return
	}

	var evInput *NewEvidenceInput
	if strings.HasPrefix(contentType, "multipart/form-data") && h.storage != nil {
		file, header, err := r.FormFile("evidence")
		if err == nil {
			defer file.Close()
			storageKey, safeName, mimeType, sizeBytes, saveErr := h.storage.Save(header.Filename, file)
			if saveErr != nil {
				h.renderCaseRun(w, r, actor, id, caseItemID, "", saveErr.Error())
				return
			}
			evInput = &NewEvidenceInput{
				FileName:      safeName,
				ContentType:   mimeType,
				FileSizeBytes: sizeBytes,
				StorageKey:    storageKey,
			}
		} else if !errors.Is(err, http.ErrMissingFile) {
			h.renderCaseRun(w, r, actor, id, caseItemID, "", "Unable to read uploaded evidence file.")
			return
		}
	}

	rec, err := h.repo.RecordExecution(r.Context(), id, caseItemID, input, evInput, actor)
	if err != nil {
		if evInput != nil && h.storage != nil {
			h.storage.Delete(evInput.StorageKey)
		}
		if errors.Is(err, ErrForbidden) {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		h.renderCaseRun(w, r, actor, id, caseItemID, "", err.Error())
		return
	}

	if web.IsHTMX(r) {
		h.renderCaseRun(w, r, actor, id, caseItemID, "Recorded execution #"+strconv.FormatInt(rec.ID, 10)+" ("+rec.Status+").", "")
		return
	}
	http.Redirect(w, r, fmt.Sprintf("/executions/%d/cases/%d", id, caseItemID), http.StatusSeeOther)
}

// DownloadEvidence handles GET /executions/evidence/{evidenceID} with project-level authorization.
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
	categories, _ := h.repo.ListCategories(r.Context())

	canCreate := actor != nil && (actor.Role == "admin" || actor.Role == "qa_lead" || len(projs) > 0)
	return ListPageData{
		Shell:      web.ShellDataForUser("Test Executions | Verity QA", "Test executions", "executions", actor),
		Instances:  list,
		Projects:   projs,
		Categories: categories,
		AllUsers:   allUsers,
		Statuses:   ValidInstanceStatuses,
		Filter:     filter,
		CanCreate:  canCreate,
		Notice:     notice,
		Error:      errMsg,
	}, nil
}

func (h *Handler) renderDetail(w http.ResponseWriter, r *http.Request, actor *auth.SessionUser, id int64, notice, errMsg string) {
	inst, cases, dash, role, err := h.repo.GetDetail(r.Context(), id, actor)
	if err != nil {
		h.handleDetailErr(w, r, actor, id, err)
		return
	}
	opts, _ := h.repo.SearchLibraryCases(r.Context(), id, "", 0, false)
	allUsers, _ := h.userRepo.ListActive(r.Context())
	categories, _ := h.repo.ListCategories(r.Context())

	data := DetailPageData{
		Shell:       web.ShellDataForUser(inst.Name+" | Verity QA", inst.Name, "executions", actor),
		Instance:    inst,
		Cases:       cases,
		Dashboard:   dash,
		LibraryOpts: opts,
		Categories:  categories,
		AllUsers:    allUsers,
		UserRole:    role,
		CanManage:   CanManageInstance(actor, role),
		Notice:      notice,
		Error:       errMsg,
	}

	if web.IsHTMX(r) && r.Header.Get("HX-Target") == "execution-detail-content" {
		h.renderer.RenderBlock(w, http.StatusOK, "execution_detail.html", "execution_detail_content", data)
		return
	}
	h.renderer.RenderStatus(w, r, http.StatusOK, "execution_detail.html", data)
}

func (h *Handler) renderCaseRun(w http.ResponseWriter, r *http.Request, actor *auth.SessionUser, id, caseItemID int64, notice, errMsg string) {
	inst, caseItem, history, role, err := h.repo.GetCaseDetail(r.Context(), id, caseItemID, actor)
	if err != nil {
		if errors.Is(err, ErrInstanceNotFound) || errors.Is(err, ErrCaseItemNotFound) {
			http.NotFound(w, r)
			return
		}
		if errors.Is(err, ErrForbidden) {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		http.Error(w, "Failed to load test execution.", http.StatusInternalServerError)
		return
	}

	var prevCase, nextCase *InstanceCase
	var caseIndex, totalCases int
	if _, allCases, _, _, detailErr := h.repo.GetDetail(r.Context(), id, actor); detailErr == nil && len(allCases) > 0 {
		totalCases = len(allCases)
		for i := range allCases {
			if allCases[i].ID == caseItemID {
				caseIndex = i + 1
				if i > 0 {
					c := allCases[i-1]
					prevCase = &c
				}
				if i+1 < len(allCases) {
					c := allCases[i+1]
					nextCase = &c
				}
				break
			}
		}
	}

	data := CaseRunPageData{
		Shell:       web.ShellDataForUser(caseItem.TestCaseCode+" · "+inst.Name, caseItem.TestCaseCode, "executions", actor),
		Instance:    inst,
		CaseItem:    caseItem,
		History:     history,
		ExecStatues: ValidExecutionStatus,
		UserRole:    role,
		CanExecute:  CanExecuteCase(actor, role, caseItem.AssigneeID),
		PrevCase:    prevCase,
		NextCase:    nextCase,
		CaseIndex:   caseIndex,
		TotalCases:  totalCases,
		Notice:      notice,
		Error:       errMsg,
	}

	if web.IsHTMX(r) && r.Header.Get("HX-Target") == "execution-run-content" {
		h.renderer.RenderBlock(w, http.StatusOK, "execution_run.html", "execution_run_content", data)
		return
	}
	h.renderer.RenderStatus(w, r, http.StatusOK, "execution_run.html", data)
}

func (h *Handler) handleDetailErr(w http.ResponseWriter, r *http.Request, actor *auth.SessionUser, id int64, err error) {
	if errors.Is(err, ErrInstanceNotFound) || errors.Is(err, ErrCaseItemNotFound) {
		http.NotFound(w, r)
		return
	}
	if errors.Is(err, ErrForbidden) {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	http.Error(w, "Operation failed: "+err.Error(), http.StatusInternalServerError)
}

func (h *Handler) renderListOrTable(w http.ResponseWriter, r *http.Request, status int, data ListPageData) {
	if web.IsHTMX(r) && r.Header.Get("HX-Target") == "executions-table" {
		h.renderer.RenderBlock(w, status, "executions.html", "executions_table", data)
		return
	}
	h.renderer.RenderStatus(w, r, status, "executions.html", data)
}

func (h *Handler) renderListError(w http.ResponseWriter, r *http.Request, actor *auth.SessionUser, status int, msg string) {
	data, _ := h.buildListData(r, actor, ListFilter{}, "", msg)
	if web.IsHTMX(r) {
		w.Header().Set("HX-Trigger", "closeModals")
		h.renderer.RenderBlock(w, status, "executions.html", "executions_content", data)
		return
	}
	h.renderer.RenderStatus(w, r, status, "executions.html", data)
}

func parseListFilter(r *http.Request) ListFilter {
	projID, _ := strconv.ParseInt(r.URL.Query().Get("project"), 10, 64)
	ownerID, _ := strconv.ParseInt(r.URL.Query().Get("owner"), 10, 64)
	return ListFilter{
		Query:       strings.TrimSpace(r.URL.Query().Get("q")),
		ProjectID:   projID,
		Status:      strings.TrimSpace(r.URL.Query().Get("status")),
		Environment: strings.TrimSpace(r.URL.Query().Get("environment")),
		OwnerID:     ownerID,
	}
}

func parseOptionalDate(raw string) *time.Time {
	s := strings.TrimSpace(raw)
	if s == "" {
		return nil
	}
	t, err := time.Parse("2006-01-02", s)
	if err != nil {
		return nil
	}
	return &t
}
