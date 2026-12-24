package releases

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"verity-qa/internal/auth"
	"verity-qa/internal/executions"
	"verity-qa/internal/projects"
	"verity-qa/internal/web"
)

// ListPageData is the view model for releases.html.
type ListPageData struct {
	Shell      web.ShellData
	Releases   []Release
	Projects   []projects.Project
	Instances  []executions.Instance
	ProjectID  int64
	CanCreate  bool
	Notice     string
	Error      string
}

// DetailPageData is the view model for release_detail.html.
type DetailPageData struct {
	Shell          web.ShellData
	Release        Release
	Associated     []AssociatedInstance
	ProjectInsts   []executions.Instance
	AssociatedMap  map[int64]bool
	UserRole       string
	CanManage      bool
	Notice         string
	Error          string
}

// Handler serves /releases and /release endpoints.
type Handler struct {
	repo        Repository
	projectRepo projects.Repository
	execRepo    executions.Repository
	renderer    *web.Renderer
}

// NewHandler creates a releases Handler.
func NewHandler(repo Repository, projectRepo projects.Repository, execRepo executions.Repository, renderer *web.Renderer) *Handler {
	return &Handler{
		repo:        repo,
		projectRepo: projectRepo,
		execRepo:    execRepo,
		renderer:    renderer,
	}
}

// ListReleases handles GET /releases.
func (h *Handler) ListReleases(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	projID, _ := strconv.ParseInt(r.URL.Query().Get("project"), 10, 64)
	if !r.URL.Query().Has("project") && actor != nil && actor.ActiveProjectID > 0 {
		projID = actor.ActiveProjectID
	}

	data, err := h.buildListData(r, actor, projID, "", "")
	if err != nil {
		data.Error = "Unable to load release assessments."
		h.renderListOrTable(w, r, http.StatusInternalServerError, data)
		return
	}
	h.renderListOrTable(w, r, http.StatusOK, data)
}

// CreateRelease handles POST /releases.
func (h *Handler) CreateRelease(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	if err := r.ParseForm(); err != nil {
		h.renderListError(w, r, actor, http.StatusBadRequest, "Invalid form submission.")
		return
	}

	projID, _ := strconv.ParseInt(r.FormValue("project_id"), 10, 64)
	var instIDs []int64
	for _, s := range r.Form["instance_ids"] {
		if v, err := strconv.ParseInt(s, 10, 64); err == nil && v > 0 {
			instIDs = append(instIDs, v)
		}
	}

	input := CreateInput{
		ProjectID:   projID,
		Version:     strings.TrimSpace(r.FormValue("version")),
		Title:       strings.TrimSpace(r.FormValue("title")),
		Description: strings.TrimSpace(r.FormValue("description")),
		TargetDate:  parseDate(r.FormValue("target_date")),
		InstanceIDs: instIDs,
	}
	if input.ProjectID <= 0 || input.Version == "" {
		h.renderListError(w, r, actor, http.StatusUnprocessableEntity, "Project and release version are required.")
		return
	}

	created, err := h.repo.Create(r.Context(), input, actor)
	if err != nil {
		status := http.StatusInternalServerError
		if errors.Is(err, ErrForbidden) {
			status = http.StatusForbidden
		} else if errors.Is(err, ErrDuplicateVersion) {
			status = http.StatusUnprocessableEntity
		}
		h.renderListError(w, r, actor, status, err.Error())
		return
	}

	data, _ := h.buildListData(r, actor, 0, "Created release assessment "+created.Version+".", "")
	if web.IsHTMX(r) {
		w.Header().Set("HX-Trigger", "closeModals")
		h.renderer.RenderBlock(w, http.StatusOK, "releases.html", "releases_content", data)
		return
	}
	http.Redirect(w, r, "/releases/"+strconv.FormatInt(created.ID, 10), http.StatusSeeOther)
}

// ShowRelease handles GET /releases/{id}.
func (h *Handler) ShowRelease(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		http.NotFound(w, r)
		return
	}
	h.renderDetail(w, r, actor, id, "", "")
}

// UpdateRelease handles POST /releases/{id}/update.
func (h *Handler) UpdateRelease(w http.ResponseWriter, r *http.Request) {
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

	var instIDs []int64
	for _, s := range r.Form["instance_ids"] {
		if v, err := strconv.ParseInt(s, 10, 64); err == nil && v > 0 {
			instIDs = append(instIDs, v)
		}
	}

	input := UpdateInput{
		Version:     strings.TrimSpace(r.FormValue("version")),
		Title:       strings.TrimSpace(r.FormValue("title")),
		Description: strings.TrimSpace(r.FormValue("description")),
		TargetDate:  parseDate(r.FormValue("target_date")),
		InstanceIDs: instIDs,
	}
	if input.Version == "" {
		h.renderDetail(w, r, actor, id, "", "Release version is required.")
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
		h.renderDetail(w, r, actor, id, "Release assessment updated.", "")
		return
	}
	http.Redirect(w, r, "/releases/"+strconv.FormatInt(id, 10), http.StatusSeeOther)
}

func (h *Handler) buildListData(r *http.Request, actor *auth.SessionUser, projID int64, notice, errMsg string) (ListPageData, error) {
	list, err := h.repo.List(r.Context(), actor, projID)
	if err != nil {
		return ListPageData{}, err
	}
	projs, _ := h.projectRepo.List(r.Context(), actor, "", "", "name")
	insts, _ := h.execRepo.List(r.Context(), actor, executions.ListFilter{})
	canCreate := actor != nil && (actor.Role == "admin" || actor.Role == "qa_lead")
	return ListPageData{
		Shell:     web.ShellDataForUser("Release Readiness | Verity QA", "Release readiness", "release", actor),
		Releases:  list,
		Projects:  projs,
		Instances: insts,
		ProjectID: projID,
		CanCreate: canCreate,
		Notice:    notice,
		Error:     errMsg,
	}, nil
}

func (h *Handler) renderDetail(w http.ResponseWriter, r *http.Request, actor *auth.SessionUser, id int64, notice, errMsg string) {
	rel, assoc, role, err := h.repo.GetDetail(r.Context(), id, actor)
	if err != nil {
		if errors.Is(err, ErrReleaseNotFound) {
			http.NotFound(w, r)
			return
		}
		if errors.Is(err, ErrForbidden) {
			http.Error(w, err.Error(), http.StatusForbidden)
			return
		}
		http.Error(w, "Failed to load release assessment.", http.StatusInternalServerError)
		return
	}

	projInsts, _ := h.execRepo.List(r.Context(), actor, executions.ListFilter{ProjectID: rel.ProjectID})
	assocMap := make(map[int64]bool, len(assoc))
	for _, a := range assoc {
		assocMap[a.ID] = true
	}

	data := DetailPageData{
		Shell:         web.ShellDataForUser(rel.Version+" | Verity QA", rel.Version, "release", actor),
		Release:       rel,
		Associated:    assoc,
		ProjectInsts:  projInsts,
		AssociatedMap: assocMap,
		UserRole:      role,
		CanManage:     CanManageRelease(actor, role),
		Notice:        notice,
		Error:         errMsg,
	}

	if web.IsHTMX(r) && r.Header.Get("HX-Target") == "release-detail-content" {
		h.renderer.RenderBlock(w, http.StatusOK, "release_detail.html", "release_detail_content", data)
		return
	}
	h.renderer.RenderStatus(w, r, http.StatusOK, "release_detail.html", data)
}

func (h *Handler) renderListOrTable(w http.ResponseWriter, r *http.Request, status int, data ListPageData) {
	if web.IsHTMX(r) && r.Header.Get("HX-Target") == "releases-table" {
		h.renderer.RenderBlock(w, status, "releases.html", "releases_table", data)
		return
	}
	h.renderer.RenderStatus(w, r, status, "releases.html", data)
}

func (h *Handler) renderListError(w http.ResponseWriter, r *http.Request, actor *auth.SessionUser, status int, msg string) {
	data, _ := h.buildListData(r, actor, 0, "", msg)
	if web.IsHTMX(r) {
		w.Header().Set("HX-Trigger", "closeModals")
		h.renderer.RenderBlock(w, status, "releases.html", "releases_content", data)
		return
	}
	h.renderer.RenderStatus(w, r, status, "releases.html", data)
}

func parseDate(raw string) *time.Time {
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
