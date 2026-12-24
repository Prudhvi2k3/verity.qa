package traceability

import (
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"verity-qa/internal/auth"
	"verity-qa/internal/library"
	"verity-qa/internal/projects"
	"verity-qa/internal/web"
)

// ListPageData is the view model for traceability.html.
type ListPageData struct {
	Shell        web.ShellData
	Requirements []Requirement
	Summary      Summary
	Projects     []projects.Project
	TestCases    []library.TestCase
	Priorities   []string
	Statuses     []string
	Filter       Filter
	CanCreate    bool
	Notice       string
	Error        string
}

// DetailPageData is the view model for traceability_detail.html.
type DetailPageData struct {
	Shell       web.ShellData
	Requirement Requirement
	LinkedCases []LinkedTestCase
	AllCases    []library.TestCase
	Priorities  []string
	Statuses    []string
	UserRole    string
	CanManage   bool
	Notice      string
	Error       string
}

// Handler serves /traceability routes.
type Handler struct {
	repo        Repository
	projectRepo projects.Repository
	libraryRepo library.Repository
	renderer    *web.Renderer
}

// NewHandler creates a traceability Handler.
func NewHandler(repo Repository, projectRepo projects.Repository, libraryRepo library.Repository, renderer *web.Renderer) *Handler {
	return &Handler{
		repo:        repo,
		projectRepo: projectRepo,
		libraryRepo: libraryRepo,
		renderer:    renderer,
	}
}

// ListRequirements handles GET /traceability.
func (h *Handler) ListRequirements(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	filter := parseFilter(r)

	data, err := h.buildListData(r, actor, filter, "", "")
	if err != nil {
		data.Error = "Unable to load traceability matrix."
		h.renderListOrTable(w, r, http.StatusInternalServerError, data)
		return
	}
	h.renderListOrTable(w, r, http.StatusOK, data)
}

// CreateRequirement handles POST /traceability.
func (h *Handler) CreateRequirement(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	if err := r.ParseForm(); err != nil {
		h.renderListError(w, r, actor, http.StatusBadRequest, "Invalid form submission.")
		return
	}

	projID, _ := strconv.ParseInt(r.FormValue("project_id"), 10, 64)
	var tcIDs []int64
	for _, s := range r.Form["test_case_ids"] {
		if v, err := strconv.ParseInt(s, 10, 64); err == nil && v > 0 {
			tcIDs = append(tcIDs, v)
		}
	}

	input := CreateInput{
		ProjectID:   projID,
		Code:        strings.TrimSpace(r.FormValue("code")),
		Title:       strings.TrimSpace(r.FormValue("title")),
		Description: strings.TrimSpace(r.FormValue("description")),
		Priority:    strings.TrimSpace(r.FormValue("priority")),
		Status:      strings.TrimSpace(r.FormValue("status")),
		TestCaseIDs: tcIDs,
	}
	if input.ProjectID <= 0 || input.Title == "" {
		h.renderListError(w, r, actor, http.StatusUnprocessableEntity, "Project and requirement title are required.")
		return
	}

	created, err := h.repo.Create(r.Context(), input, actor)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrForbidden) {
			status = http.StatusForbidden
		} else if errors.Is(err, ErrDuplicateCode) {
			status = http.StatusUnprocessableEntity
		}
		h.renderListError(w, r, actor, status, err.Error())
		return
	}

	data, _ := h.buildListData(r, actor, Filter{ProjectID: input.ProjectID}, "Created "+created.Code+" · "+created.Title+".", "")
	if web.IsHTMX(r) {
		w.Header().Set("HX-Trigger", "closeModals")
		h.renderer.RenderBlock(w, http.StatusOK, "traceability.html", "traceability_content", data)
		return
	}
	http.Redirect(w, r, "/traceability/"+strconv.FormatInt(created.ID, 10), http.StatusSeeOther)
}

// ShowRequirement handles GET /traceability/{id}.
func (h *Handler) ShowRequirement(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	h.renderDetail(w, r, actor, id, "", "")
}

// UpdateRequirement handles POST /traceability/{id}/update.
func (h *Handler) UpdateRequirement(w http.ResponseWriter, r *http.Request) {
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

	input := UpdateInput{
		Title:       strings.TrimSpace(r.FormValue("title")),
		Description: strings.TrimSpace(r.FormValue("description")),
		Priority:    strings.TrimSpace(r.FormValue("priority")),
		Status:      strings.TrimSpace(r.FormValue("status")),
	}
	if input.Title == "" {
		h.renderDetail(w, r, actor, id, "", "Requirement title is required.")
		return
	}

	if _, err := h.repo.Update(r.Context(), id, input, actor); err != nil {
		if errors.Is(err, ErrForbidden) {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		h.renderDetail(w, r, actor, id, "", err.Error())
		return
	}

	if web.IsHTMX(r) {
		w.Header().Set("HX-Trigger", "closeModals")
		h.renderDetail(w, r, actor, id, "Requirement updated.", "")
		return
	}
	http.Redirect(w, r, "/traceability/"+strconv.FormatInt(id, 10), http.StatusSeeOther)
}

// LinkCases handles POST /traceability/{id}/cases.
func (h *Handler) LinkCases(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	_ = r.ParseForm()
	var ids []int64
	for _, s := range r.Form["test_case_ids"] {
		if v, err := strconv.ParseInt(s, 10, 64); err == nil && v > 0 {
			ids = append(ids, v)
		}
	}
	if len(ids) == 0 {
		h.renderDetail(w, r, actor, id, "", "Select at least one test case to link.")
		return
	}

	added, err := h.repo.LinkTestCases(r.Context(), id, ids, actor)
	if err != nil {
		if errors.Is(err, ErrForbidden) {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		h.renderDetail(w, r, actor, id, "", err.Error())
		return
	}

	if web.IsHTMX(r) {
		w.Header().Set("HX-Trigger", "closeModals")
		h.renderDetail(w, r, actor, id, fmt.Sprintf("Linked %d test case(s).", added), "")
		return
	}
	http.Redirect(w, r, "/traceability/"+strconv.FormatInt(id, 10), http.StatusSeeOther)
}

// UnlinkCase handles POST /traceability/{id}/cases/{tcID}/unlink.
func (h *Handler) UnlinkCase(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	id, _ := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	tcID, _ := strconv.ParseInt(chi.URLParam(r, "tcID"), 10, 64)
	if id <= 0 || tcID <= 0 {
		http.NotFound(w, r)
		return
	}

	if err := h.repo.UnlinkTestCase(r.Context(), id, tcID, actor); err != nil {
		if errors.Is(err, ErrForbidden) {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		h.renderDetail(w, r, actor, id, "", err.Error())
		return
	}

	if web.IsHTMX(r) {
		h.renderDetail(w, r, actor, id, "Test case unlinked.", "")
		return
	}
	http.Redirect(w, r, "/traceability/"+strconv.FormatInt(id, 10), http.StatusSeeOther)
}

// AutoLink handles POST /traceability/auto-link.
func (h *Handler) AutoLink(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	if err := r.ParseForm(); err != nil {
		h.renderListError(w, r, actor, http.StatusBadRequest, "Invalid form submission.")
		return
	}
	projectID, _ := strconv.ParseInt(r.FormValue("project_id"), 10, 64)
	linked, err := h.repo.AutoLink(r.Context(), projectID, actor)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrForbidden) {
			status = http.StatusForbidden
		}
		h.renderListError(w, r, actor, status, err.Error())
		return
	}

	notice := fmt.Sprintf("Auto-linked %d new requirement-test case relationship(s).", linked)
	data, _ := h.buildListData(r, actor, Filter{ProjectID: projectID}, notice, "")
	if web.IsHTMX(r) {
		h.renderer.RenderBlock(w, http.StatusOK, "traceability.html", "traceability_content", data)
		return
	}
	http.Redirect(w, r, "/traceability", http.StatusSeeOther)
}

func (h *Handler) buildListData(r *http.Request, actor *auth.SessionUser, filter Filter, notice, errMsg string) (ListPageData, error) {
	list, sum, err := h.repo.List(r.Context(), actor, filter)
	if err != nil {
		return ListPageData{}, err
	}
	projs, _ := h.projectRepo.List(r.Context(), actor, "", "", "name")
	var tcs []library.TestCase
	if h.libraryRepo != nil {
		res, _ := h.libraryRepo.List(r.Context(), library.ListFilter{Page: 1, PageSize: 100, SortBy: "name", ProjectID: filter.ProjectID})
		tcs = res.Items
	}
	canCreate := actor != nil && (actor.Role == "admin" || actor.Role == "qa_lead")
	return ListPageData{
		Shell:        web.ShellDataForUser("Traceability | Verity QA", "Traceability", "traceability", actor),
		Requirements: list,
		Summary:      sum,
		Projects:     projs,
		TestCases:    tcs,
		Priorities:   ValidPriorities,
		Statuses:     ValidStatuses,
		Filter:       filter,
		CanCreate:    canCreate,
		Notice:       notice,
		Error:        errMsg,
	}, nil
}

func (h *Handler) renderDetail(w http.ResponseWriter, r *http.Request, actor *auth.SessionUser, id int64, notice, errMsg string) {
	req, linked, role, err := h.repo.GetDetail(r.Context(), id, actor)
	if err != nil {
		if errors.Is(err, ErrReqNotFound) {
			http.NotFound(w, r)
			return
		}
		if errors.Is(err, ErrForbidden) {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		http.Error(w, "Failed to load requirement.", http.StatusInternalServerError)
		return
	}

	var allCases []library.TestCase
	if h.libraryRepo != nil {
		res, _ := h.libraryRepo.List(r.Context(), library.ListFilter{Page: 1, PageSize: 50, SortBy: "name"})
		allCases = res.Items
	}

	data := DetailPageData{
		Shell:       web.ShellDataForUser(req.Code+" | Verity QA", req.Code, "traceability", actor),
		Requirement: req,
		LinkedCases: linked,
		AllCases:    allCases,
		Priorities:  ValidPriorities,
		Statuses:    ValidStatuses,
		UserRole:    role,
		CanManage:   CanManageRequirements(actor, role),
		Notice:      notice,
		Error:       errMsg,
	}

	if web.IsHTMX(r) && r.Header.Get("HX-Target") == "traceability-detail-content" {
		h.renderer.RenderBlock(w, http.StatusOK, "traceability_detail.html", "traceability_detail_content", data)
		return
	}
	h.renderer.RenderStatus(w, r, http.StatusOK, "traceability_detail.html", data)
}

func (h *Handler) renderListOrTable(w http.ResponseWriter, r *http.Request, status int, data ListPageData) {
	if web.IsHTMX(r) {
		switch r.Header.Get("HX-Target") {
		case "traceability-table":
			h.renderer.RenderBlock(w, status, "traceability.html", "traceability_table", data)
			return
		case "traceability-content":
			h.renderer.RenderBlock(w, status, "traceability.html", "traceability_content", data)
			return
		}
	}
	h.renderer.RenderStatus(w, r, status, "traceability.html", data)
}

func (h *Handler) renderListError(w http.ResponseWriter, r *http.Request, actor *auth.SessionUser, status int, msg string) {
	data, _ := h.buildListData(r, actor, Filter{}, "", msg)
	if web.IsHTMX(r) {
		w.Header().Set("HX-Trigger", "closeModals")
		h.renderer.RenderBlock(w, status, "traceability.html", "traceability_content", data)
		return
	}
	h.renderer.RenderStatus(w, r, status, "traceability.html", data)
}

func parseFilter(r *http.Request) Filter {
	projID, _ := strconv.ParseInt(r.URL.Query().Get("project"), 10, 64)
	if !r.URL.Query().Has("project") {
		if actor, ok := auth.UserFromContext(r.Context()); ok && actor.ActiveProjectID > 0 {
			projID = actor.ActiveProjectID
		}
	}
	return Filter{
		Query:     strings.TrimSpace(r.URL.Query().Get("q")),
		ProjectID: projID,
		Status:    strings.TrimSpace(r.URL.Query().Get("status")),
		Coverage:  strings.TrimSpace(r.URL.Query().Get("coverage")),
	}
}
