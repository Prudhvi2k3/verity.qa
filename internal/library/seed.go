package library

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type starterCase struct {
	Code           string
	Title          string
	Category       string
	Module         string
	Priority       string
	Description    string
	Preconditions  string
	Inputs         string
	Steps          []string
	ExpectedResult string
}

// Generalized starter test cases distilled from common web/API/security QA patterns.
var defaultStarterCases = []starterCase{
	{
		Code:          "TC-1001",
		Title:         "Sign in with valid credentials",
		Category:      "Account security",
		Module:        "Authentication",
		Priority:      "Critical",
		Description:   "Verify an active user can authenticate with valid email and password.",
		Preconditions: "An active user account exists in the system.",
		Inputs:        "Valid email and password for an active account.",
		Steps: []string{
			"Navigate to the application login page.",
			"Enter the registered email address and valid password.",
			"Submit the login form.",
		},
		ExpectedResult: "User is authenticated, a session cookie is issued, and the user is redirected to the main workspace.",
	},
	{
		Code:          "TC-1002",
		Title:         "Reject invalid login credentials with generic error",
		Category:      "Account security",
		Module:        "Authentication",
		Priority:      "Critical",
		Description:   "Verify failed logins do not reveal whether the email or password was incorrect.",
		Preconditions: "User is on the login page.",
		Inputs:        "Registered email with an incorrect password, or an unregistered email.",
		Steps: []string{
			"Navigate to the login page.",
			"Enter invalid credentials and submit the form.",
		},
		ExpectedResult: "Authentication fails with HTTP 401 and displays a generic invalid credentials message.",
	},
	{
		Code:          "TC-1003",
		Title:         "Block deactivated user from signing in",
		Category:      "Access & permissions",
		Module:        "User Management",
		Priority:      "High",
		Description:   "Verify deactivated accounts cannot establish a new session.",
		Preconditions: "A user account exists and has been deactivated by an administrator.",
		Inputs:        "Email and previously valid password of the deactivated user.",
		Steps: []string{
			"Navigate to the login page.",
			"Enter the deactivated user's credentials and submit.",
		},
		ExpectedResult: "Login is denied with a clear account-deactivated message and no session is created.",
	},
	{
		Code:          "TC-1004",
		Title:         "Enforce role-based access control on protected routes",
		Category:      "Access & permissions",
		Module:        "Authorization",
		Priority:      "Critical",
		Description:   "Verify non-privileged users cannot access administrative or restricted project endpoints.",
		Preconditions: "User is signed in with a non-admin or read-only role.",
		Inputs:        "Direct URL or API request to an admin-only or restricted resource.",
		Steps: []string{
			"Sign in as a standard or read-only user.",
			"Attempt to navigate directly to an admin route or submit a restricted mutation.",
		},
		ExpectedResult: "Server rejects the request with HTTP 403 Forbidden and does not modify data.",
	},
	{
		Code:          "TC-1005",
		Title:         "Validate mandatory fields on entity creation forms",
		Category:      "Core workflows",
		Module:        "Forms & Validation",
		Priority:      "High",
		Description:   "Verify forms reject empty or malformed required inputs with clear feedback.",
		Preconditions: "User has permission to create a record (project, test case, or defect).",
		Inputs:        "Blank required fields or invalid email/date format.",
		Steps: []string{
			"Open a creation modal or form.",
			"Leave required fields blank or enter invalid values and submit.",
		},
		ExpectedResult: "Submission is blocked or returns HTTP 422 with a clear validation message.",
	},
	{
		Code:          "TC-1006",
		Title:         "Prevent duplicate unique identifiers on creation",
		Category:      "Core workflows",
		Module:        "Data Integrity",
		Priority:      "Medium",
		Description:   "Verify unique codes or emails cannot be duplicated across records.",
		Preconditions: "A record with a unique code or email already exists.",
		Inputs:        "New record payload reusing the existing unique identifier.",
		Steps: []string{
			"Open the creation form.",
			"Enter a code or email that already exists and submit.",
		},
		ExpectedResult: "Creation fails gracefully with a duplicate-record error and preserves the existing record.",
	},
	{
		Code:          "TC-1007",
		Title:         "Search and filter list views with matching and empty results",
		Category:      "Search & filters",
		Module:        "List Views",
		Priority:      "Medium",
		Description:   "Verify live search and dropdown filters narrow results accurately and show an empty state.",
		Preconditions: "Multiple records with distinct statuses and categories exist.",
		Inputs:        "A matching keyword, followed by a non-matching keyword.",
		Steps: []string{
			"Open a list view (Projects, Library, or Defects).",
			"Enter a matching search query and apply a status filter.",
			"Enter a non-matching query such as 'zzzz-nonexistent'.",
		},
		ExpectedResult: "Matching records are shown first; non-matching query renders a clear empty state without errors.",
	},
	{
		Code:          "TC-1008",
		Title:         "Create, edit, archive, and restore a primary record",
		Category:      "Core workflows",
		Module:        "Lifecycle Management",
		Priority:      "High",
		Description:   "Verify full lifecycle transitions including archival and restoration.",
		Preconditions: "User has manager/owner permissions.",
		Inputs:        "Valid record name and updated description.",
		Steps: []string{
			"Create a new record and confirm it appears in the list.",
			"Edit the record details and save.",
			"Archive the record and verify its status updates to Archived.",
			"Restore the archived record back to Active.",
		},
		ExpectedResult: "All state transitions persist in the database and are recorded in the audit log.",
	},
	{
		Code:          "TC-1009",
		Title:         "Preserve historical execution results when test case is revised",
		Category:      "Core workflows",
		Module:        "Versioning",
		Priority:      "High",
		Description:   "Verify editing a reusable test case creates a new version without altering past executions.",
		Preconditions: "A test case v1 has been added to a testing instance and executed.",
		Inputs:        "Updated title and steps saved as v2.",
		Steps: []string{
			"Edit the test case in the library to create v2.",
			"Open the existing testing instance and inspect the pinned test case.",
			"View v1 in the library version history.",
		},
		ExpectedResult: "The testing instance retains v1 and its execution history remains unchanged while v2 is available for new instances.",
	},
	{
		Code:          "TC-1010",
		Title:         "Reject unauthorized file types and oversized attachments",
		Category:      "Account security",
		Module:        "File Uploads",
		Priority:      "High",
		Description:   "Verify evidence and workbook upload endpoints enforce extension allowlists and size limits.",
		Preconditions: "User has permission to upload evidence or import workbooks.",
		Inputs:        "An executable (.exe) file and a file exceeding the maximum size limit.",
		Steps: []string{
			"Attempt to upload a disallowed file extension.",
			"Attempt to upload an oversized file.",
		},
		ExpectedResult: "Both uploads are rejected with clear error messages and no files are written to storage.",
	},
	{
		Code:          "TC-1011",
		Title:         "Export scoped data to Excel without formula injection",
		Category:      "Data & exports",
		Module:        "Excel Export",
		Priority:      "High",
		Description:   "Verify exported workbooks isolate instance data and neutralize leading formula characters.",
		Preconditions: "A testing instance contains a test case whose title starts with '=' or '+'.",
		Inputs:        "Export request for the testing instance.",
		Steps: []string{
			"Click Export to Excel on the testing instance detail page.",
			"Open the downloaded .xlsx file.",
		},
		ExpectedResult: "Workbook contains all 12 sheets, only the selected instance's records, and leading '=' is prefixed with a single quote.",
	},
	{
		Code:          "TC-1012",
		Title:         "Verify readiness and health endpoints",
		Category:      "Core workflows",
		Module:        "Operations",
		Priority:      "Medium",
		Description:   "Verify application liveness (/health) and database readiness (/ready) endpoints respond accurately.",
		Preconditions: "Application server and PostgreSQL database are running.",
		Inputs:        "HTTP GET requests to /health and /ready.",
		Steps: []string{
			"Send GET /health and verify status 200.",
			"Send GET /ready and verify status 200 when DB is reachable.",
		},
		ExpectedResult: "Both endpoints return HTTP 200 JSON responses indicating healthy status.",
	},
}

// EnsureDefaultTestCases seeds the 12 generalized starter test cases once if the library is empty
// and at least one user exists in PostgreSQL.
func EnsureDefaultTestCases(ctx context.Context, pool *pgxpool.Pool) error {
	if pool == nil {
		return nil
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM test_cases`).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}

	var authorID int64
	err := pool.QueryRow(ctx, `SELECT id FROM users ORDER BY (role = 'admin') DESC, id ASC LIMIT 1`).Scan(&authorID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // No users created yet; will seed after first admin is created.
		}
		return err
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	for _, sc := range defaultStarterCases {
		var catID int64
		if err := tx.QueryRow(ctx,
			`INSERT INTO test_categories (name, description) VALUES ($1, '')
			 ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name
			 RETURNING id`,
			sc.Category,
		).Scan(&catID); err != nil {
			return fmt.Errorf("seeding category %s: %w", sc.Category, err)
		}

		var tcID int64
		err := tx.QueryRow(ctx, `
			INSERT INTO test_cases (code, category_id, module, priority, status, current_version_number, created_by, updated_by)
			VALUES ($1, $2, $3, $4, 'Approved', 1, $5, $5)
			ON CONFLICT (code) DO NOTHING
			RETURNING id
		`, sc.Code, catID, sc.Module, sc.Priority, authorID).Scan(&tcID)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			return fmt.Errorf("seeding test case %s: %w", sc.Code, err)
		}

		stepsJSON, _ := json.Marshal(sc.Steps)
		if _, err := tx.Exec(ctx, `
			INSERT INTO test_case_versions (test_case_id, version_number, title, description, preconditions, test_inputs, steps, expected_result, created_by)
			VALUES ($1, 1, $2, $3, $4, $5, $6, $7, $8)
		`, tcID, sc.Title, sc.Description, sc.Preconditions, sc.Inputs, stepsJSON, sc.ExpectedResult, authorID); err != nil {
			return fmt.Errorf("seeding test case version %s: %w", sc.Code, err)
		}
	}

	return tx.Commit(ctx)
}
