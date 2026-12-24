package library

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"verity-qa/internal/auth"
	"verity-qa/internal/web"
)

// ListPageData is the view model for library.html.
type ListPageData struct {
	Shell      web.ShellData
	Summary    SummaryStats
	Result     ListResult
	Categories []Category
	Projects   []ProjectOption
	Priorities []string
	Statuses   []string
	Filter     ListFilter
	CanManage  bool
	Notice     string
	Error      string
}

// DetailPageData is the view model for library_detail.html.
type DetailPageData struct {
	Shell           web.ShellData
	TestCase        TestCase
	Versions        []Version
	SelectedVersion Version
	StepsText       string
	Categories      []Category
	Projects        []ProjectOption
	Priorities      []string
	Statuses        []string
	CanManage       bool
	Notice          string
	Error           string
}

// Handler serves Test Case Library HTTP endpoints.
type Handler struct {
	repo     Repository
	renderer *web.Renderer
}

// NewHandler creates a library Handler.
func NewHandler(repo Repository, renderer *web.Renderer) *Handler {
	return &Handler{repo: repo, renderer: renderer}
}

// ListTestCases handles GET /library.
func (h *Handler) ListTestCases(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	filter := parseFilter(r)

	data, err := h.buildListData(r, actor, filter, "", "")
	if err != nil {
		data.Error = "Unable to load test case library."
		h.renderListOrTable(w, r, http.StatusInternalServerError, data)
		return
	}

	h.renderListOrTable(w, r, http.StatusOK, data)
}

// CreateTestCase handles POST /library.
func (h *Handler) CreateTestCase(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	if !CanManageLibrary(actor) {
		h.renderListError(w, r, actor, http.StatusForbidden, "Only administrators and QA leads can create test cases.")
		return
	}
	if err := r.ParseForm(); err != nil {
		h.renderListError(w, r, actor, http.StatusBadRequest, "Invalid form submission.")
		return
	}

	catID, _ := strconv.ParseInt(r.FormValue("category_id"), 10, 64)
	steps := ParseSteps(r.FormValue("steps"))
	input := CreateInput{
		Code:           strings.TrimSpace(r.FormValue("code")),
		Title:          strings.TrimSpace(r.FormValue("title")),
		Description:    strings.TrimSpace(r.FormValue("description")),
		CategoryID:     catID,
		Module:         strings.TrimSpace(r.FormValue("module")),
		Priority:       strings.TrimSpace(r.FormValue("priority")),
		Status:         strings.TrimSpace(r.FormValue("status")),
		Preconditions:  strings.TrimSpace(r.FormValue("preconditions")),
		TestInputs:     strings.TrimSpace(r.FormValue("test_inputs")),
		Steps:          steps,
		ExpectedResult: strings.TrimSpace(r.FormValue("expected_result")),
	}

	if input.Title == "" || input.CategoryID <= 0 {
		h.renderListError(w, r, actor, http.StatusUnprocessableEntity, "Test case title and category are required.")
		return
	}
	if !IsValidPriority(input.Priority) {
		h.renderListError(w, r, actor, http.StatusUnprocessableEntity, "Please select a valid priority.")
		return
	}
	if len(input.Steps) == 0 || input.ExpectedResult == "" {
		h.renderListError(w, r, actor, http.StatusUnprocessableEntity, "At least one test step and an expected result are required.")
		return
	}

	created, err := h.repo.Create(r.Context(), input, actor)
	if err != nil {
		status := http.StatusInternalServerError
		msg := "Failed to create test case."
		if errors.Is(err, ErrDuplicateCode) || errors.Is(err, ErrInvalidPriority) || errors.Is(err, ErrInvalidStatus) {
			status = http.StatusUnprocessableEntity
			msg = err.Error()
		} else if errors.Is(err, ErrForbidden) {
			status = http.StatusForbidden
			msg = err.Error()
		}
		h.renderListError(w, r, actor, status, msg)
		return
	}

	data, _ := h.buildListData(r, actor, ListFilter{Page: 1, PageSize: 10}, created.Code+" · "+created.Title+" added to the library.", "")
	if web.IsHTMX(r) {
		w.Header().Set("HX-Trigger", "closeModals")
		h.renderer.RenderBlock(w, http.StatusOK, "library.html", "library_content", data)
		return
	}
	http.Redirect(w, r, "/library", http.StatusSeeOther)
}

// CreateCategory handles POST /library/categories.
func (h *Handler) CreateCategory(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	if !CanManageLibrary(actor) {
		h.renderListError(w, r, actor, http.StatusForbidden, "Only administrators and QA leads can create categories.")
		return
	}
	if err := r.ParseForm(); err != nil {
		h.renderListError(w, r, actor, http.StatusBadRequest, "Invalid form submission.")
		return
	}

	name := strings.TrimSpace(r.FormValue("name"))
	desc := strings.TrimSpace(r.FormValue("description"))
	if name == "" {
		h.renderListError(w, r, actor, http.StatusUnprocessableEntity, "Category name is required.")
		return
	}

	cat, err := h.repo.CreateCategory(r.Context(), name, desc, actor)
	if err != nil {
		status := http.StatusInternalServerError
		msg := "Failed to create category."
		if errors.Is(err, ErrDuplicateCat) {
			status = http.StatusUnprocessableEntity
			msg = err.Error()
		}
		h.renderListError(w, r, actor, status, msg)
		return
	}

	data, _ := h.buildListData(r, actor, ListFilter{Page: 1, PageSize: 10}, "Category \""+cat.Name+"\" created.", "")
	if web.IsHTMX(r) {
		w.Header().Set("HX-Trigger", "closeModals")
		h.renderer.RenderBlock(w, http.StatusOK, "library.html", "library_content", data)
		return
	}
	http.Redirect(w, r, "/library", http.StatusSeeOther)
}

// ShowTestCase handles GET /library/{id} (with optional ?version=N).
func (h *Handler) ShowTestCase(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}

	verNum, _ := strconv.Atoi(r.URL.Query().Get("version"))
	h.renderDetail(w, r, actor, id, verNum, "", "")
}

// UpdateTestCase handles POST /library/{id}/update (creates a new immutable version).
func (h *Handler) UpdateTestCase(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	if !CanManageLibrary(actor) {
		http.Error(w, ErrForbidden.Error(), http.StatusForbidden)
		return
	}

	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		h.renderDetail(w, r, actor, id, 0, "", "Invalid form submission.")
		return
	}

	catID, _ := strconv.ParseInt(r.FormValue("category_id"), 10, 64)
	var projPtr *int64
	if r.Form.Has("project_id") {
		pid, _ := strconv.ParseInt(r.FormValue("project_id"), 10, 64)
		projPtr = &pid
	}
	steps := ParseSteps(r.FormValue("steps"))
	input := UpdateInput{
		Code:           strings.TrimSpace(r.FormValue("code")),
		ProjectID:      projPtr,
		Title:          strings.TrimSpace(r.FormValue("title")),
		Description:    strings.TrimSpace(r.FormValue("description")),
		CategoryID:     catID,
		Module:         strings.TrimSpace(r.FormValue("module")),
		Priority:       strings.TrimSpace(r.FormValue("priority")),
		Status:         strings.TrimSpace(r.FormValue("status")),
		Preconditions:  strings.TrimSpace(r.FormValue("preconditions")),
		TestInputs:     strings.TrimSpace(r.FormValue("test_inputs")),
		Steps:          steps,
		ExpectedResult: strings.TrimSpace(r.FormValue("expected_result")),
	}
	if input.Title == "" || input.CategoryID <= 0 || len(input.Steps) == 0 || input.ExpectedResult == "" {
		h.renderDetail(w, r, actor, id, 0, "", "Title, category, steps, and expected result are required.")
		return
	}

	updated, err := h.repo.Update(r.Context(), id, input, actor)
	if err != nil {
		if errors.Is(err, ErrTestCaseNotFound) {
			http.NotFound(w, r)
			return
		}
		if errors.Is(err, ErrForbidden) {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		h.renderDetail(w, r, actor, id, 0, "", err.Error())
		return
	}

	if web.IsHTMX(r) {
		w.Header().Set("HX-Trigger", "closeModals")
		h.renderDetail(w, r, actor, id, 0, "Saved new revision v"+strconv.Itoa(updated.CurrentVersionNumber)+".", "")
		return
	}
	http.Redirect(w, r, "/library/"+strconv.FormatInt(id, 10), http.StatusSeeOther)
}

// ArchiveTestCase handles POST /library/{id}/archive.
func (h *Handler) ArchiveTestCase(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	if !CanManageLibrary(actor) {
		http.Error(w, ErrForbidden.Error(), http.StatusForbidden)
		return
	}

	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}

	if _, err := h.repo.Archive(r.Context(), id, actor); err != nil {
		if errors.Is(err, ErrTestCaseNotFound) {
			http.NotFound(w, r)
			return
		}
		h.renderDetail(w, r, actor, id, 0, "", "Failed to archive test case.")
		return
	}

	if web.IsHTMX(r) {
		h.renderDetail(w, r, actor, id, 0, "Test case archived. Historical versions remain preserved.", "")
		return
	}
	http.Redirect(w, r, "/library/"+strconv.FormatInt(id, 10), http.StatusSeeOther)
}

// DeleteCategory handles POST /library/categories/{id}/delete.
func (h *Handler) DeleteCategory(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	if !CanManageLibrary(actor) {
		h.renderListError(w, r, actor, http.StatusForbidden, "Only administrators and QA leads can manage categories.")
		return
	}
	catID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || catID <= 0 {
		http.NotFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		h.renderListError(w, r, actor, http.StatusBadRequest, "Invalid form submission.")
		return
	}
	migrateToID, _ := strconv.ParseInt(r.FormValue("migrate_to_category_id"), 10, 64)

	if err := h.repo.DeleteCategory(r.Context(), catID, migrateToID, actor); err != nil {
		h.renderListError(w, r, actor, http.StatusUnprocessableEntity, err.Error())
		return
	}

	data, _ := h.buildListData(r, actor, ListFilter{Page: 1, PageSize: 10}, "Category deleted.", "")
	if web.IsHTMX(r) {
		w.Header().Set("HX-Trigger", "closeModals")
		h.renderer.RenderBlock(w, http.StatusOK, "library.html", "library_content", data)
		return
	}
	http.Redirect(w, r, "/library", http.StatusSeeOther)
}

func (h *Handler) buildListData(r *http.Request, actor *auth.SessionUser, filter ListFilter, notice, errMsg string) (ListPageData, error) {
	if actor != nil {
		filter.VisibleToUserID = actor.ID
		filter.VisibleIsAdmin = actor.Role == "admin"
	}
	cats, err := h.repo.ListCategories(r.Context())
	if err != nil {
		return ListPageData{}, err
	}
	projs, _ := h.repo.ListVisibleProjects(r.Context(), actor)
	summary, err := h.repo.Summary(r.Context())
	if err != nil {
		return ListPageData{}, err
	}
	result, err := h.repo.List(r.Context(), filter)
	if err != nil {
		return ListPageData{}, err
	}
	return ListPageData{
		Shell:      web.ShellDataForUser("Test Case Library | Verity QA", "Test case library", "library", actor),
		Summary:    summary,
		Result:     result,
		Categories: cats,
		Projects:   projs,
		Priorities: ValidPriorities,
		Statuses:   ValidStatuses,
		Filter:     filter,
		CanManage:  CanManageLibrary(actor),
		Notice:     notice,
		Error:      errMsg,
	}, nil
}

func (h *Handler) renderDetail(w http.ResponseWriter, r *http.Request, actor *auth.SessionUser, id int64, verNum int, notice, errMsg string) {
	tc, versions, selected, err := h.repo.GetByID(r.Context(), id, verNum)
	if err != nil {
		if errors.Is(err, ErrTestCaseNotFound) || errors.Is(err, ErrVersionNotFound) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "Failed to load test case.", http.StatusInternalServerError)
		return
	}

	cats, _ := h.repo.ListCategories(r.Context())
	projs, _ := h.repo.ListVisibleProjects(r.Context(), actor)
	data := DetailPageData{
		Shell:           web.ShellDataForUser(tc.Code+" | Verity QA", tc.Code, "library", actor),
		TestCase:        tc,
		Versions:        versions,
		SelectedVersion: selected,
		StepsText:       strings.Join(tc.Steps, "\n"),
		Categories:      cats,
		Projects:        projs,
		Priorities:      ValidPriorities,
		Statuses:        ValidStatuses,
		CanManage:       CanManageLibrary(actor),
		Notice:          notice,
		Error:           errMsg,
	}

	if web.IsHTMX(r) && r.Header.Get("HX-Target") == "library-detail-content" {
		h.renderer.RenderBlock(w, http.StatusOK, "library_detail.html", "library_detail_content", data)
		return
	}
	h.renderer.RenderStatus(w, r, http.StatusOK, "library_detail.html", data)
}

func (h *Handler) renderListOrTable(w http.ResponseWriter, r *http.Request, status int, data ListPageData) {
	if web.IsHTMX(r) && r.Header.Get("HX-Target") == "library-table" {
		h.renderer.RenderBlock(w, status, "library.html", "library_table", data)
		return
	}
	h.renderer.RenderStatus(w, r, status, "library.html", data)
}

func (h *Handler) renderListError(w http.ResponseWriter, r *http.Request, actor *auth.SessionUser, status int, msg string) {
	data, _ := h.buildListData(r, actor, ListFilter{Page: 1, PageSize: 10}, "", msg)
	if web.IsHTMX(r) {
		w.Header().Set("HX-Trigger", "closeModals")
		h.renderer.RenderBlock(w, status, "library.html", "library_content", data)
		return
	}
	h.renderer.RenderStatus(w, r, status, "library.html", data)
}

func parseFilter(r *http.Request) ListFilter {
	catID, _ := strconv.ParseInt(r.URL.Query().Get("category"), 10, 64)
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if page < 1 {
		page = 1
	}
	return ListFilter{
		Query:      strings.TrimSpace(r.URL.Query().Get("q")),
		CategoryID: catID,
		Priority:   strings.TrimSpace(r.URL.Query().Get("priority")),
		Status:     strings.TrimSpace(r.URL.Query().Get("status")),
		SortBy:     strings.TrimSpace(r.URL.Query().Get("sort")),
		Page:       page,
		PageSize:   10,
	}
}
