package reports

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"verity-qa/internal/auth"
	"verity-qa/internal/executions"
	"verity-qa/internal/projects"
	"verity-qa/internal/web"
)

// PageData is the view model for reports.html.
type PageData struct {
	Shell     web.ShellData
	Report    ReportData
	Projects  []projects.Project
	Instances []executions.Instance
	Filter    Filter
	FromStr   string
	ToStr     string
	Error     string
}

// Handler serves /reports.
type Handler struct {
	repo        Repository
	projectRepo projects.Repository
	execRepo    executions.Repository
	renderer    *web.Renderer
}

// NewHandler creates a reports Handler.
func NewHandler(repo Repository, projectRepo projects.Repository, execRepo executions.Repository, renderer *web.Renderer) *Handler {
	return &Handler{
		repo:        repo,
		projectRepo: projectRepo,
		execRepo:    execRepo,
		renderer:    renderer,
	}
}

// ShowReports handles GET /reports.
func (h *Handler) ShowReports(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())

	projID, _ := strconv.ParseInt(r.URL.Query().Get("project"), 10, 64)
	if !r.URL.Query().Has("project") && actor != nil && actor.ActiveProjectID > 0 {
		projID = actor.ActiveProjectID
	}
	instID, _ := strconv.ParseInt(r.URL.Query().Get("instance"), 10, 64)
	fromStr := strings.TrimSpace(r.URL.Query().Get("from"))
	toStr := strings.TrimSpace(r.URL.Query().Get("to"))

	filter := Filter{
		ProjectID:  projID,
		InstanceID: instID,
		FromDate:   parseDate(fromStr),
		ToDate:     parseDate(toStr),
	}

	report, err := h.repo.Generate(r.Context(), actor, filter)
	projs, _ := h.projectRepo.List(r.Context(), actor, "", "", "name")
	insts, _ := h.execRepo.List(r.Context(), actor, executions.ListFilter{ProjectID: projID})

	data := PageData{
		Shell:     web.ShellDataForUser("Reports & Analytics | Verity QA", "Reports & exports", "reports", actor),
		Report:    report,
		Projects:  projs,
		Instances: insts,
		Filter:    filter,
		FromStr:   fromStr,
		ToStr:     toStr,
	}
	if err != nil {
		data.Error = "Unable to generate report from database."
	}

	if web.IsHTMX(r) && r.Header.Get("HX-Target") == "reports-body" {
		h.renderer.RenderBlock(w, http.StatusOK, "reports.html", "reports_body", data)
		return
	}
	h.renderer.RenderStatus(w, r, http.StatusOK, "reports.html", data)
}

func parseDate(raw string) *time.Time {
	if raw == "" {
		return nil
	}
	t, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return nil
	}
	return &t
}
