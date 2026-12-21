package overview

import "verity-qa/internal/web"

// PageHeaderData holds the title block rendered at the top of a page.
type PageHeaderData struct {
	Eyebrow     string
	Title       string
	Description string
	ActionLabel string
	ActionHref  string
}

// MetricCard represents one of the four top-level KPI cards on the overview dashboard.
type MetricCard struct {
	Label  string
	Value  string
	Note   string
	Change string
	Tone   string // neutral, pass, fail, progress, blocked
	Icon   string
	Trend  string // up, down, flat
}

// ExecutionDay represents a single day's stacked test execution breakdown.
type ExecutionDay struct {
	Day     string
	Passed  int
	Failed  int
	Blocked int
}

// ExecutionSummary holds the 7-day execution health metrics and chart bars.
type ExecutionSummary struct {
	PassRate    string
	Delta       string
	PeriodLabel string
	Days        []ExecutionDay
	Executed    int
	Passed      int
	Failed      int
	Blocked     int
}

// SeverityBar represents a row in the "Open defects by severity" panel.
type SeverityBar struct {
	Name       string
	Count      int
	WidthPct   int
	ColorClass string
}

// ActivityItem represents an entry in the "Recent activity" feed.
type ActivityItem struct {
	Initials string
	Name     string
	Action   string
	Target   string
	Detail   string
	Time     string
	Tone     string
}

// AttentionProject represents a project flagged in "Projects requiring attention".
type AttentionProject struct {
	ID       string
	Name     string
	Reason   string
	Status   string
	Progress int
	Href     string
}

// UpcomingRelease represents the next scheduled release readiness assessment.
type UpcomingRelease struct {
	Month       string
	Day         string
	Project     string
	Version     string
	Owner       string
	Environment string
	Status      string
	Href        string
}

// OverviewData is the complete view model passed to the overview template.
type OverviewData struct {
	Shell             web.ShellData
	Header            PageHeaderData
	Metrics           []MetricCard
	Execution         ExecutionSummary
	SeverityBars      []SeverityBar
	CriticalAlertText string
	Activity          []ActivityItem
	Attention         []AttentionProject
	Upcoming          UpcomingRelease
}

// SampleOverviewData returns illustrative QA portfolio data matching the design reference.
func SampleOverviewData() OverviewData {
	return OverviewData{
		Shell: web.ShellDataForUser("Overview | Verity QA", "Overview", "overview", nil),
		Header: PageHeaderData{
			Eyebrow:     "Monday, November 24, 2025",
			Title:       "Quality overview",
			Description: "A clear view of testing health across your portfolio.",
			ActionLabel: "All projects",
			ActionHref:  "/projects",
		},
		Metrics: []MetricCard{
			{Label: "Active projects", Value: "48", Note: "across 6 teams", Change: "4", Tone: "neutral", Icon: "circle-dot", Trend: "up"},
			{Label: "Testing in progress", Value: "14", Note: "across active projects", Change: "2", Tone: "progress", Icon: "clock-3", Trend: "up"},
			{Label: "Test cases", Value: "1,284", Note: "in the shared library", Change: "36", Tone: "neutral", Icon: "circle-check", Trend: "up"},
			{Label: "Open defects", Value: "37", Note: "4 critical · 8 high", Change: "3", Tone: "fail", Icon: "shield-alert", Trend: "down"},
		},
		Execution: ExecutionSummary{
			PassRate:    "91.4%",
			Delta:       "+2.6%",
			PeriodLabel: "This week",
			Days: []ExecutionDay{
				{Day: "Mon", Passed: 74, Failed: 12, Blocked: 8},
				{Day: "Tue", Passed: 82, Failed: 9, Blocked: 5},
				{Day: "Wed", Passed: 66, Failed: 18, Blocked: 9},
				{Day: "Thu", Passed: 91, Failed: 5, Blocked: 3},
				{Day: "Fri", Passed: 77, Failed: 11, Blocked: 7},
				{Day: "Sat", Passed: 43, Failed: 6, Blocked: 4},
				{Day: "Sun", Passed: 88, Failed: 8, Blocked: 3},
			},
			Executed: 862,
			Passed:   788,
			Failed:   46,
			Blocked:  28,
		},
		SeverityBars: []SeverityBar{
			{Name: "Critical", Count: 4, WidthPct: 23, ColorClass: "v-bg-fail"},
			{Name: "High", Count: 8, WidthPct: 46, ColorClass: "v-bg-blocked"},
			{Name: "Medium", Count: 16, WidthPct: 82, ColorClass: "v-bg-progress"},
			{Name: "Low", Count: 9, WidthPct: 52, ColorClass: "v-bg-neutral-muted"},
		},
		CriticalAlertText: "are open across 3 projects",
		Activity: []ActivityItem{
			{Initials: "MC", Name: "Maya Chen", Action: "completed", Target: "TC-2048 · Create a new workspace", Detail: "Passed · Staging", Time: "12 min ago", Tone: "green"},
			{Initials: "RP", Name: "Ravi Patel", Action: "reported", Target: "BUG-479 · Invite email button remains disabled", Detail: "High severity", Time: "38 min ago", Tone: "red"},
			{Initials: "AO", Name: "Amara Okafor", Action: "updated", Target: "Sprint 24 · Regression", Detail: "5 tests failed", Time: "1 hr ago", Tone: "blue"},
			{Initials: "JB", Name: "Jon Bell", Action: "attached evidence to", Target: "TC-2050 · Move a task between columns", Detail: "2 files", Time: "2 hrs ago", Tone: "violet"},
		},
		Attention: []AttentionProject{
			{ID: "PRJ-014", Name: "TaskHub", Reason: "2 critical defects open", Status: "At risk", Progress: 82, Href: "/projects/PRJ-014"},
			{ID: "PRJ-009", Name: "Northstar CRM", Reason: "Cycle is 3 days behind", Status: "At risk", Progress: 61, Href: "/projects/PRJ-009"},
			{ID: "PRJ-008", Name: "Relay Mobile", Reason: "Sign-off due tomorrow", Status: "In progress", Progress: 94, Href: "/projects/PRJ-008"},
		},
		Upcoming: UpcomingRelease{
			Month:       "Nov",
			Day:         "26",
			Project:     "TaskHub",
			Version:     "2.18.0",
			Owner:       "Maya Chen",
			Environment: "Staging",
			Status:      "In progress",
			Href:        "/release",
		},
	}
}
