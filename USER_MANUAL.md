# Verity QA — User Manual

Welcome to **Verity QA**, an internal Quality Assurance Management System for organizing reusable test cases, running testing cycles, tracking defects, verifying requirements coverage, assessing release readiness, and importing/exporting QA workbooks.

---

## 1. Getting Started & Signing In

1. Open `http://localhost:8080` in your browser.
2. Sign in with the administrator account (or the account created for you by your administrator).
   - If you are starting from a fresh database with no users, Verity QA automatically creates a default admin account (`admin@verity.local`) and a starter workspace (`PRJ-001 · Sample Web Application (Tour)`) so you can explore immediately.
3. **Interactive Web Tour:** Click **Start Tour** in the top navigation bar (or **Take a quick tour** on the overview dashboard) for a guided step-by-step walkthrough of every module.

### User Roles & Permissions

| Role | Capabilities |
| :--- | :--- |
| **Admin** | Full access across all projects, users, test case library, imports, and settings. |
| **QA Lead** | Manage assigned projects, project test suites, test case library, testing instances, defects, traceability, releases, and imports. |
| **QA Engineer** | View assigned projects and library test cases; execute assigned tests, upload evidence, and log/update defects. |
| **Developer** | Read-only access to test cases and execution results; view and update defects. |
| **Viewer** | Read-only access to assigned projects, executions, defects, traceability, releases, and reports. |

---

## 2. Overview Dashboard (`/`)

The Overview page provides a live snapshot of your QA operations:
- **Metrics:** Active projects, total reusable test cases, open defects, and active testing instances.
- **Execution Health:** Pass/fail/blocked/in-progress/not-run breakdown across active testing cycles.
- **Open Defects by Severity:** Distribution across Critical, High, Medium, and Low.
- **Projects Requiring Attention & Upcoming Release Assessments:** Quick links into active work and release readiness pulses.

---

## 3. Projects & Project Test Suites (`/projects`)

1. **Create a Project:** Click **New project**, provide a project code (e.g., `PRJ-002`), name, description, and owner.
2. **Manage Members:** Open a project (`/projects/{id}`) and click **+ Add / update** under **Project members** to grant team members project-level roles.
3. **Archive & Restore:** Click **Archive** to retire a completed project, or **Restore to Active** on an archived project to reactivate it.
4. **Select Project Test Cases (Important):**
   - On the project detail page, scroll to **Project test cases** and click **Select test cases**.
   - Check the reusable test cases from the Test Case Library that belong to this project's test suite and click **Add selected to project**.
   - **Automatic Plain-State Population:** Every time you create a new **Testing Instance** for this project, all test cases selected for the project are automatically added to that new instance in the plain **`Not run`** state so QA engineers can immediately start marking results.

---

## 4. Test Case Library (`/library`)

The Test Case Library stores reusable, versioned test cases shared across projects:
- **Search & Filter:** Search by test case code (`TC-XXXX`), title, or module; filter by category (including Unit, Integration, Functional, Regression, Security, Performance, UI/UX, etc.), priority, or status (`Active`, `Draft`, `Archived`).
- **Create & Edit:** Click **New test case** to define preconditions, test inputs, ordered test steps, and expected results.
- **Automatic Versioning:** Editing an existing test case creates a new immutable version (`v2`, `v3`, ...). You can also change its optional code; leave the code blank to keep the current one. Previous specification versions remain preserved so historical testing instances and execution records are never altered.
- **Archive:** Archiving hides a test case from future selections without deleting past execution history.

---

## 5. Testing Instances & Test Execution (`/executions`)

A **Testing Instance** represents a concrete test run for a project (for example, *Sprint 1 · Smoke* or *v1.2.0-rc.1 Regression*):

1. **Create an Instance:** Click **New testing instance**, choose the project, enter the cycle name, build version, environment, owner, and optional target date.
   - All test cases assigned to the chosen project are automatically populated into the instance in the **`Not run`** state.
2. **Manage Instance Cases:** Inside the instance (`/executions/{id}`), you can assign cases to QA engineers, add extra library test cases if needed, or remove unexecuted cases. The add-cases picker can filter by category and show only cases not already in that instance.
3. **Lifecycle Transitions:** Move an instance through **Start**, **Pause**, **Complete**, or **Reopen**.
4. **Execute a Test Case:** Click a test case row to open the execution view (`/executions/{id}/cases/{caseItemID}`):
   - Review preconditions, test inputs, ordered steps, and expected result.
   - Select the status: **Not run**, **Not applicable**, **In progress**, **Passed**, **Failed**, or **Blocked**. **Not applicable** cases are excluded from completion and coverage totals.
   - Enter **Actual result** and **Execution notes**.
   - Optionally attach **Evidence** (screenshots, images, PDFs, logs).
   - Click **Record execution**. Re-running a test creates a new execution record while preserving all previous attempts in the execution history.
5. **Export Instance Workbook:** Click **Export to Excel** on the testing instance page to download a populated 12-sheet `.xlsx` QA workbook for that instance.

---

## 6. Defect Management (`/defects`)

- **Log a Defect:** Click **New defect** on `/defects` (or log directly from a failed test execution). Verity QA automatically generates a unique `BUG-XXXX` identifier.
- **Track & Update:** Filter by project, severity, priority, status (`Open`, `In Progress`, `Resolved`, `Closed`, `Reopened`), or search text.
- **Evidence & Audit Trail:** Attach screenshots/files and review the full change history on each defect detail page (`/defects/{id}`).

---

## 7. Traceability Matrix (`/traceability`)

- **Requirements Management:** Create requirements (`REQ-XXX`) per project with title, description, priority, and status.
- **Link Test Cases:** Link one or more library test cases to each requirement.
- **Coverage Tracking:** View coverage percentage, requirements missing test coverage, and the latest execution status of linked test cases.

---

## 8. Release Readiness (`/releases`)

- **Create a Release Assessment:** Define a release name/version, project, target date, and description, and associate one or more testing instances.
- **Readiness Rules:** Verity QA computes testing completion (`Passed`, `Failed`, `Blocked`, `Not run`) and unresolved defects by severity to classify each release transparently (`Ready`, `At Risk`, or `Blocked`—for example, open Critical defects or failed tests block readiness). **Not applicable** executions are excluded from completion totals.

---

## 9. Reports (`/reports`)

View live PostgreSQL-backed analytics across:
- Project-wise testing summaries
- Testing-instance execution progress
- Defect statistics by severity and status
- QA engineer workload
- Direct Excel export shortcuts for testing instances, the test case library, and defects

---

## 10. Bulk & Workbook Import (`/import`)

Administrators and QA Leads can onboard existing spreadsheets and teams in bulk at `/import`:
- **12-Sheet QA Workbook (`.xlsx`):** Upload an existing QA workbook matching the 12-sheet template structure. Verity QA validates all required sheets and columns, reports any row-level errors before committing, and imports test cases, testing instances, executions, evidence metadata, requirements, and defects inside a single database transaction.
- **Bulk CSV / XLSX Importers:** Upload CSV or Excel files for **Users**, **Projects**, **Test Cases**, and **Requirements** using downloadable sample templates directly on the `/import` page.

---

## 11. User Management (`/users`)

Administrators can create new users, update roles and display names, reset passwords, and activate/deactivate accounts. Deactivated users are immediately blocked from signing in while preserving their historical audit and execution records.
