package overview

import (
	"fmt"
	"net/http"
	"time"

	"verity-qa/internal/auth"
	"verity-qa/internal/web"
)

// Handler serves the Quality Overview dashboard page.
type Handler struct {
	repo     Repository
	renderer *web.Renderer
}

// NewHandler creates an overview Handler backed by the database repository and template renderer.
func NewHandler(repo Repository, renderer *web.Renderer) *Handler {
	return &Handler{repo: repo, renderer: renderer}
}

// ShowOverview handles GET / and renders the quality overview dashboard.
func (h *Handler) ShowOverview(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	data := SampleOverviewData()
	data.Shell = web.ShellDataForUser("Overview | Verity QA", "Overview", "overview", actor)
	data.Header.Eyebrow = time.Now().Format("Monday, January 2, 2006")
	if actor != nil && actor.ActiveProjectID > 0 {
		data.Header.Title = actor.ActiveProjectName + " · Overview"
		data.Header.Description = "Project-scoped quality metrics, execution health, defects, and release readiness for " + actor.ActiveProjectCode + "."
		data.Header.ActionHref = fmt.Sprintf("/projects/%d", actor.ActiveProjectID)
		data.Header.ActionLabel = "Manage project"
	}

	if h.repo != nil {
		if stats, err := h.repo.LoadDashboard(r.Context(), actor); err == nil {
			data.Metrics = []MetricCard{
				{
					Label:  "Accessible projects",
					Value:  fmt.Sprintf("%d", stats.ActiveProjects),
					Note:   fmt.Sprintf("%d active team members", stats.ActiveUsers),
					Change: "",
					Tone:   "neutral",
					Icon:   "circle-dot",
					Trend:  "flat",
				},
				{
					Label: "Testing in progress",
					Value: fmt.Sprintf("%d", stats.InProgressRuns),
					Note:  "active testing instances",
					Tone:  "progress",
					Icon:  "clock-3",
					Trend: "flat",
				},
				{
					Label: "Test cases",
					Value: fmt.Sprintf("%d", stats.TestCasesCount),
					Note:  "in the shared library",
					Tone:  "neutral",
					Icon:  "circle-check",
					Trend: "flat",
				},
				{
					Label: "Open defects",
					Value: fmt.Sprintf("%d", stats.OpenDefectsCount),
					Note:  fmt.Sprintf("%d critical · %d high", stats.CriticalDefects, stats.HighDefects),
					Tone:  "fail",
					Icon:  "shield-alert",
					Trend: "flat",
				},
			}
			data.SeverityBars = []SeverityBar{
				{Name: "Critical", Count: stats.CriticalDefects, WidthPct: pct(stats.CriticalDefects, stats.OpenDefectsCount), ColorClass: "v-bg-fail"},
				{Name: "High", Count: stats.HighDefects, WidthPct: pct(stats.HighDefects, stats.OpenDefectsCount), ColorClass: "v-bg-blocked"},
				{Name: "Medium", Count: stats.MediumDefects, WidthPct: pct(stats.MediumDefects, stats.OpenDefectsCount), ColorClass: "v-bg-progress"},
				{Name: "Low", Count: stats.LowDefects, WidthPct: pct(stats.LowDefects, stats.OpenDefectsCount), ColorClass: "v-bg-neutral-muted"},
			}
			data.CriticalAlertText = fmt.Sprintf("%d critical defects are open across active projects", stats.CriticalDefects)
			data.Attention = stats.AttentionProjects
			data.Activity = stats.RecentActivity
			if len(stats.ExecutionDays) > 0 {
				data.Execution.Days = stats.ExecutionDays
				data.Execution.Executed = stats.ExecutedTotal
				data.Execution.Passed = stats.PassedTotal
				data.Execution.Failed = stats.FailedTotal
				data.Execution.Blocked = stats.BlockedTotal
				data.Execution.PassRate = stats.PassRatePct
				data.Execution.Delta = "Last 7 days"
			}
			if stats.Upcoming != nil {
				data.Upcoming = *stats.Upcoming
			} else {
				data.Upcoming = UpcomingRelease{
					Month:       "—",
					Day:         "—",
					Project:     "No upcoming cycles",
					Version:     "No target date set",
					Owner:       "—",
					Environment: "QA",
					Status:      "Not started",
					Href:        "/executions",
				}
			}
		}
	}

	h.renderer.Render(w, r, "overview.html", data)
}

func pct(part, total int) int {
	if total <= 0 || part <= 0 {
		return 0
	}
	return (part * 100) / total
}
