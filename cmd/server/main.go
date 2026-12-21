package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"verity-qa/internal/auth"
	"verity-qa/internal/db"
	"verity-qa/internal/defects"
	"verity-qa/internal/executions"
	"verity-qa/internal/library"
	"verity-qa/internal/overview"
	"verity-qa/internal/projects"
	"verity-qa/internal/reports"
	"verity-qa/internal/users"
	"verity-qa/internal/web"
)

// AppDeps groups the dependencies wired into the HTTP router.
type AppDeps struct {
	Renderer     *web.Renderer
	Pinger       db.Pinger
	AuthStore    auth.SessionStore
	UserRepo     users.Repository
	ProjectRepo     projects.Repository
	LibraryRepo     library.Repository
	ExecutionRepo   executions.Repository
	DefectRepo      defects.Repository
	ReportRepo      reports.Repository
	EvidenceStorage *executions.LocalEvidenceStorage
	OverviewRepo    overview.Repository
}

func main() {
	if err := db.LoadDotEnv(".env"); err != nil {
		log.Fatalf("failed to load .env: %v", err)
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	dbCfg, err := db.LoadConfigFromEnv()
	if err != nil {
		log.Fatalf("invalid database configuration: %v", err)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool, err := db.Connect(ctx, dbCfg)
	if err != nil {
		log.Fatalf("database startup check failed: %v", err)
	}
	defer pool.Close()
	log.Printf("connected to PostgreSQL (%s:%d/%s)", dbCfg.Host, dbCfg.Port, dbCfg.Name)

	renderer, err := web.NewRenderer("web/templates")
	if err != nil {
		log.Fatalf("failed to load templates: %v", err)
	}

	evidenceStorage, err := executions.NewLocalEvidenceStorage(os.Getenv("UPLOAD_DIR"))
	if err != nil {
		log.Fatalf("failed to initialize evidence storage: %v", err)
	}

	router := newRouter(AppDeps{
		Renderer:        renderer,
		Pinger:          pool,
		AuthStore:       auth.NewStore(pool),
		UserRepo:        users.NewStore(pool),
		ProjectRepo:     projects.NewStore(pool),
		LibraryRepo:     library.NewStore(pool),
		ExecutionRepo:   executions.NewStore(pool),
		DefectRepo:      defects.NewStore(pool),
		ReportRepo:      reports.NewStore(pool),
		EvidenceStorage: evidenceStorage,
		OverviewRepo:    overview.NewStore(pool),
	})

	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	go func() {
		log.Printf("Verity QA server listening on http://localhost:%s", port)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server error: %v", err)
		}
	}()

	<-ctx.Done()
	log.Println("shutting down server...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := srv.Shutdown(shutdownCtx); err != nil {
		log.Fatalf("graceful shutdown failed: %v", err)
	}

	pool.Close()
	log.Println("database pool closed; server stopped cleanly")
}

// newRouter wires middleware, public endpoints, authenticated routes, and admin routes.
func newRouter(deps AppDeps) http.Handler {
	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	r.Use(middleware.Recoverer)
	r.Use(requestLogger)

	// Public operational & static routes.
	r.Get("/health", handleHealth)
	r.Get("/ready", handleReady(deps.Pinger))
	fileServer := http.FileServer(http.Dir("web/static"))
	r.Handle("/static/*", http.StripPrefix("/static/", fileServer))

	// Public authentication routes.
	authHandler := auth.NewHandler(deps.AuthStore, deps.Renderer)
	r.Get("/login", authHandler.ShowLogin)
	r.Post("/login", authHandler.HandleLogin)

	// Authenticated routes protected by session auth and CSRF validation.
	r.Group(func(protected chi.Router) {
		protected.Use(auth.RequireAuth(deps.AuthStore))
		protected.Use(auth.CSRFProtection)

		protected.Post("/logout", authHandler.HandleLogout)

		overviewHandler := overview.NewHandler(deps.OverviewRepo, deps.Renderer)
		protected.Get("/", overviewHandler.ShowOverview)

		projectHandler := projects.NewHandler(deps.ProjectRepo, deps.UserRepo, deps.Renderer)
		protected.Get("/projects", projectHandler.ListProjects)
		protected.Post("/projects", projectHandler.CreateProject)
		protected.Get("/projects/{id}", projectHandler.ShowProject)
		protected.Post("/projects/{id}/update", projectHandler.UpdateProject)
		protected.Post("/projects/{id}/archive", projectHandler.ArchiveProject)
		protected.Post("/projects/{id}/members", projectHandler.UpsertMember)
		protected.Post("/projects/{id}/members/{userID}/remove", projectHandler.RemoveMember)

		libraryHandler := library.NewHandler(deps.LibraryRepo, deps.Renderer)
		protected.Get("/library", libraryHandler.ListTestCases)
		protected.Post("/library", libraryHandler.CreateTestCase)
		protected.Post("/library/categories", libraryHandler.CreateCategory)
		protected.Get("/library/{id}", libraryHandler.ShowTestCase)
		protected.Post("/library/{id}/update", libraryHandler.UpdateTestCase)
		protected.Post("/library/{id}/archive", libraryHandler.ArchiveTestCase)

		execHandler := executions.NewHandler(deps.ExecutionRepo, deps.ProjectRepo, deps.UserRepo, deps.EvidenceStorage, deps.Renderer)
		protected.Get("/executions", execHandler.ListInstances)
		protected.Post("/executions", execHandler.CreateInstance)
		protected.Get("/executions/evidence/{evidenceID}", execHandler.DownloadEvidence)
		protected.Get("/executions/{id}", execHandler.ShowInstance)
		protected.Post("/executions/{id}/update", execHandler.UpdateInstance)
		protected.Post("/executions/{id}/transition", execHandler.TransitionInstance)
		protected.Get("/executions/{id}/library-search", execHandler.SearchLibrary)
		protected.Post("/executions/{id}/cases", execHandler.AddCases)
		protected.Post("/executions/{id}/cases/{caseItemID}/assign", execHandler.AssignCase)
		protected.Post("/executions/{id}/cases/{caseItemID}/remove", execHandler.RemoveCase)
		protected.Get("/executions/{id}/cases/{caseItemID}", execHandler.ShowCaseExecution)
		protected.Post("/executions/{id}/cases/{caseItemID}/run", execHandler.RecordExecution)

		defectHandler := defects.NewHandler(deps.DefectRepo, deps.ProjectRepo, deps.UserRepo, deps.LibraryRepo, deps.EvidenceStorage, deps.Renderer)
		protected.Get("/defects", defectHandler.ListDefects)
		protected.Post("/defects", defectHandler.CreateDefect)
		protected.Get("/defects/evidence/{evidenceID}", defectHandler.DownloadEvidence)
		protected.Get("/defects/{id}", defectHandler.ShowDefect)
		protected.Post("/defects/{id}/update", defectHandler.UpdateDefect)
		protected.Post("/defects/{id}/evidence", defectHandler.AddEvidence)

		reportHandler := reports.NewHandler(deps.ReportRepo, deps.ProjectRepo, deps.ExecutionRepo, deps.Renderer)
		protected.Get("/reports", reportHandler.ShowReports)

		// Administrator-only user management routes.
		protected.Group(func(admin chi.Router) {
			admin.Use(auth.RequireAdmin)
			userHandler := users.NewHandler(deps.UserRepo, deps.Renderer)
			admin.Get("/users", userHandler.ListUsers)
			admin.Post("/users", userHandler.CreateUser)
			admin.Post("/users/{id}/update", userHandler.UpdateUser)
			admin.Post("/users/{id}/toggle-active", userHandler.ToggleActive)
		})
	})

	return r
}

func handleHealth(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]string{
		"status": "ok",
	})
}

func handleReady(pinger db.Pinger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		if pinger == nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"status":   "unavailable",
				"database": "unconfigured",
			})
			return
		}

		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		if err := pinger.Ping(ctx); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(map[string]string{
				"status":   "unavailable",
				"database": "unreachable",
			})
			return
		}

		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(map[string]string{
			"status":   "ready",
			"database": "ok",
		})
	}
}

func requestLogger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)

		next.ServeHTTP(ww, r)

		reqID := middleware.GetReqID(r.Context())
		log.Printf("req_id=%s method=%s path=%s status=%d duration=%s",
			reqID, r.Method, r.URL.Path, ww.Status(), time.Since(start).Round(time.Millisecond))
	})
}
