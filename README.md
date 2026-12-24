# Verity QA — Production Application

Verity QA is a modular monolith QA Management System built with **Go**, **Chi**, **Go `html/template`**, **HTMX**, **Bootstrap 5**, and **PostgreSQL**. It replaces spreadsheet-based QA workflows with centralized project management, reusable versioned test cases, project-level test suite selection, execution tracking with evidence attachments, defect management, requirements traceability, release readiness assessments, and 12-sheet Excel workbook import/export.

## Tech Stack

- **Backend:** Go (`verity-qa`), [Chi](https://github.com/go-chi/chi) v5 router
- **Frontend:** Go `html/template`, HTMX 2.0.4 (local), Bootstrap 5.3.3 (local), `verity.css`, inline SVG icons (zero CDN dependencies)
- **Database:** PostgreSQL via `github.com/jackc/pgx/v5/pgxpool`
- **Migrations:** `github.com/golang-migrate/v4` (`db/migrations/`, versions `000001`–`000008`)
- **Spreadsheets:** `github.com/xuri/excelize/v2` (12-sheet QA workbook import/export + bulk CSV/XLSX import)
- **Security:** Argon2id password hashing, HTTP-only server-side session cookies, CSRF tokens on state-changing requests, server-side RBAC, formula-injection sanitization on spreadsheet exports, and path-traversal-safe local evidence storage.

## Directory Structure

```text
application/
├── assets/templates/          # Clean 12-sheet QA Excel workbook template
├── cmd/
│   ├── create-admin/          # CLI utility to create an administrator account
│   ├── migrate/               # Database migration CLI (up / down / version)
│   └── server/                # HTTP server entry point & integration tests
├── db/migrations/             # Versioned SQL migrations (000001–000008)
├── internal/
│   ├── auth/                  # Sessions, Argon2id hashing, CSRF, auth middleware
│   ├── db/                    # PostgreSQL pool configuration & .env loader
│   ├── defects/               # Defect tracking (BUG-XXXX), evidence & audit logs
│   ├── excel/                 # 12-sheet QA workbook export/import & bulk CSV/XLSX
│   ├── executions/            # Testing instances, execution history & evidence storage
│   ├── library/               # Reusable test cases, categories & immutable versions
│   ├── overview/              # Live dashboard aggregations
│   ├── projects/              # Projects, members, roles & project test case suites
│   ├── releases/              # Release readiness assessments
│   ├── reports/               # Project/instance/defect/workload reporting
│   ├── seed/                  # Default admin, starter workspace & sample test cases
│   ├── traceability/          # Requirements & test coverage matrix
│   ├── users/                 # Admin user management
│   └── web/                   # Template renderer, shell helpers & formatting funcs
└── web/
    ├── static/                # Local Bootstrap, HTMX, verity.css & tour JS
    └── templates/             # Layouts, partials & page templates
```

## Prerequisites

- **Go** 1.25+
- **PostgreSQL** (local installation; create the `qa_management` database before migrating)

## Setup & Running Locally

1. **Create the PostgreSQL database:**

   ```bash
   createdb qa_management
   ```

2. **Configure environment variables:**

   Copy `.env.example` to `.env` inside `application/` and adjust values as needed:

   ```env
   PORT=8080
   DB_HOST=localhost
   DB_PORT=5432
   DB_NAME=qa_management
   DB_USER=postgres
   DB_PASSWORD=postgres
   DB_SSLMODE=disable
   EVIDENCE_DIR=data/evidence
   ```

3. **Apply database migrations:**

   ```bash
   cd application
   go run ./cmd/migrate up
   ```

   Other migration commands:

   ```bash
   go run ./cmd/migrate version
   go run ./cmd/migrate down
   ```

4. **Create an administrator account (optional):**

   On startup, if the `users` table is empty, the server automatically seeds a default admin (`admin@verity.local`) and a starter tour workspace (`PRJ-001 · Sample Web Application (Tour)` with 12 generalized reusable test cases, sample instances, a sample defect, requirements, and a release assessment).

   To create an admin user interactively from the CLI:

   ```bash
   cd application
   go run ./cmd/create-admin
   ```

5. **Start the server:**

   ```bash
   cd application
   go run ./cmd/server
   ```

   Open `http://localhost:8080` in your browser.

## Running with Docker Compose

Docker and the Docker Compose plugin are required. From the repository root:

1. Copy `.env.example` to `.env` and set `DB_PASSWORD` to a strong password. The Compose defaults are intended only for local development.
2. Build and start the application and PostgreSQL:

   ```bash
   docker compose up --build -d
   ```

3. Open `http://localhost:8080`. The app waits for PostgreSQL, applies migrations on startup, and initializes the starter workspace.

To see the generated administrator password when `DEFAULT_ADMIN_PASSWORD` is unset, run `docker compose logs app`. Set `DEFAULT_ADMIN_PASSWORD` in `.env` to choose one explicitly.

Evidence uploads and PostgreSQL data are stored in named volumes and survive container recreation. Stop the services with `docker compose down`; remove the stored data as well only when intentionally resetting the local environment with `docker compose down -v`.

## Operational Endpoints

- `GET /health` — Application liveness check (`200 OK`)
- `GET /ready` — PostgreSQL readiness check (`200 OK` when reachable, `503 Service Unavailable` otherwise)

## Key Workflow: Project Test Cases & Testing Instances

1. **Test Case Library (`/library`):** Maintain reusable, versioned test cases across categories (Functional, Unit, Integration, Regression, Security, Performance, UI/UX, etc.).
2. **Project Suite (`/projects/{id}`):** Select test cases from the Test Case Library for a project (`project_test_cases`).
3. **Testing Instances (`/executions`):** Every time a new testing instance is created for a project, all non-archived test cases assigned to that project are automatically added to the new instance in the plain **`Not run`** state (pinned to their current library version), ready for QA engineers to execute and mark (`Passed`, `Failed`, `Blocked`, `In progress`, or `Not applicable`).

## Testing & Verification

Run the test suite, static analysis, and build checks from `application/` (unit and HTTP integration tests use in-memory repositories and do not require a live PostgreSQL instance):

```bash
cd application
go vet ./...
go test ./...
go build ./...
```

For end-to-end user instructions, see [USER_MANUAL.md](USER_MANUAL.md).
