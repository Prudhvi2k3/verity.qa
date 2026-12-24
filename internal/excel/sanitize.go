package excel

import "strings"

// RequiredSheets lists the exact 12 sheet names in the original QA workbook template.
var RequiredSheets = []string{
	"01 Overview & Instructions",
	"02 Methodology & Responsibility",
	"03 Testing Dashboard",
	"04 Master Test Catalogue",
	"05 Detailed Test Cases",
	"06 Test Execution History",
	"07 Evidence & Log Register",
	"08 Sample Reports & Templates",
	"09 Defect Register",
	"10 Traceability Matrix",
	"11 Release Readiness",
	"Lists",
}

// SanitizeCell neutralizes potential Excel formula injection on user-supplied strings.
func SanitizeCell(val string) string {
	if val == "" {
		return ""
	}
	switch val[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + val
	default:
		return val
	}
}

// MapExecStatusToExcel converts Verity QA execution statuses to workbook Lists values.
func MapExecStatusToExcel(status string) string {
	switch status {
	case "Passed":
		return "Pass"
	case "Failed":
		return "Fail"
	case "Blocked":
		return "Blocked"
	case "In progress":
		return "In Progress"
	case "Not run":
		return "Not Started"
	case "Not applicable":
		return "Not Applicable"
	default:
		return status
	}
}

// MapExcelExecStatusToDB converts workbook execution statuses back to Verity QA values.
func MapExcelExecStatusToDB(status string) string {
	switch strings.TrimSpace(status) {
	case "Pass":
		return "Passed"
	case "Fail":
		return "Failed"
	case "Blocked":
		return "Blocked"
	case "In Progress":
		return "In progress"
	case "Not Applicable":
		return "Not applicable"
	case "Not Started", "":
		return "Not run"
	default:
		return ""
	}
}

// MapDefectPriorityToExcel converts DB priority (P1..P4) to workbook Lists values.
func MapDefectPriorityToExcel(p string) string {
	switch p {
	case "P1":
		return "P1 – Urgent"
	case "P2":
		return "P2 – High"
	case "P3":
		return "P3 – Medium"
	case "P4":
		return "P4 – Low"
	default:
		return p
	}
}

// MapExcelDefectPriorityToDB converts workbook defect priorities to DB values.
func MapExcelDefectPriorityToDB(p string) string {
	s := strings.TrimSpace(p)
	switch {
	case strings.HasPrefix(s, "P1"):
		return "P1"
	case strings.HasPrefix(s, "P2"):
		return "P2"
	case strings.HasPrefix(s, "P3"):
		return "P3"
	case strings.HasPrefix(s, "P4"):
		return "P4"
	default:
		return "P2"
	}
}

// MapDefectStatusToExcel converts DB defect status to workbook Lists values.
func MapDefectStatusToExcel(s string) string {
	switch s {
	case "Open":
		return "New"
	case "In progress":
		return "In Progress"
	case "Resolved":
		return "Fixed"
	case "Ready to retest":
		return "Retested"
	case "Closed":
		return "Closed"
	case "Reopened":
		return "Reopened"
	default:
		return s
	}
}

// MapExcelDefectStatusToDB converts workbook defect status to DB values.
func MapExcelDefectStatusToDB(s string) string {
	switch strings.TrimSpace(s) {
	case "New", "Assigned":
		return "Open"
	case "In Progress":
		return "In progress"
	case "Fixed":
		return "Resolved"
	case "Retested":
		return "Ready to retest"
	case "Closed":
		return "Closed"
	case "Reopened":
		return "Reopened"
	default:
		return "Open"
	}
}
