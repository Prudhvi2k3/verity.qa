package users

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"verity-qa/internal/auth"
	"verity-qa/internal/web"
)

// PageData is the view model for users.html.
type PageData struct {
	Shell      web.ShellData
	Users      []User
	Roles      []string
	Query      string
	RoleFilter string
	Status     string
	Notice     string
	Error      string
}

// Handler serves administrator user management endpoints.
type Handler struct {
	repo     Repository
	renderer *web.Renderer
}

// NewHandler creates a user management Handler.
func NewHandler(repo Repository, renderer *web.Renderer) *Handler {
	return &Handler{repo: repo, renderer: renderer}
}

// ListUsers renders GET /users (or the #users-table fragment for HTMX filter requests).
func (h *Handler) ListUsers(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	query := strings.TrimSpace(r.URL.Query().Get("q"))
	roleFilter := strings.TrimSpace(r.URL.Query().Get("role"))
	status := strings.TrimSpace(r.URL.Query().Get("status"))

	list, err := h.repo.List(r.Context(), query, roleFilter, status)
	data := PageData{
		Shell:      web.ShellDataForUser("Users & Access | Verity QA", "Users & access", "users", actor),
		Users:      list,
		Roles:      ValidRoles,
		Query:      query,
		RoleFilter: roleFilter,
		Status:     status,
	}
	if err != nil {
		data.Error = "Unable to load users from database."
		h.renderPageOrTable(w, r, http.StatusInternalServerError, data)
		return
	}

	h.renderPageOrTable(w, r, http.StatusOK, data)
}

// CreateUser handles POST /users.
func (h *Handler) CreateUser(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	if err := r.ParseForm(); err != nil {
		h.renderWithError(w, r, actor, http.StatusBadRequest, "Invalid form submission.")
		return
	}

	input := CreateInput{
		FullName:   strings.TrimSpace(r.FormValue("full_name")),
		Email:      strings.TrimSpace(r.FormValue("email")),
		Role:       strings.TrimSpace(r.FormValue("role")),
		AvatarTone: strings.TrimSpace(r.FormValue("avatar_tone")),
		Password:   r.FormValue("password"),
	}

	if input.FullName == "" || input.Email == "" || !strings.Contains(input.Email, "@") {
		h.renderWithError(w, r, actor, http.StatusUnprocessableEntity, "Valid full name and email address are required.")
		return
	}
	if !IsValidRole(input.Role) {
		h.renderWithError(w, r, actor, http.StatusUnprocessableEntity, "Please select a valid user role.")
		return
	}
	if len(input.Password) < 8 {
		h.renderWithError(w, r, actor, http.StatusUnprocessableEntity, "Password must be at least 8 characters.")
		return
	}

	created, err := h.repo.Create(r.Context(), input, actor.ID)
	if err != nil {
		status := http.StatusInternalServerError
		msg := "Failed to create user."
		if errors.Is(err, ErrDuplicateEmail) {
			status = http.StatusUnprocessableEntity
			msg = err.Error()
		}
		h.renderWithError(w, r, actor, status, msg)
		return
	}

	h.renderSuccess(w, r, actor, "User "+created.FullName+" created.")
}

// UpdateUser handles POST /users/{id}/update.
func (h *Handler) UpdateUser(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderWithError(w, r, actor, http.StatusBadRequest, "Invalid user ID.")
		return
	}
	if err := r.ParseForm(); err != nil {
		h.renderWithError(w, r, actor, http.StatusBadRequest, "Invalid form submission.")
		return
	}

	input := UpdateInput{
		FullName:   strings.TrimSpace(r.FormValue("full_name")),
		Email:      strings.TrimSpace(r.FormValue("email")),
		Role:       strings.TrimSpace(r.FormValue("role")),
		AvatarTone: strings.TrimSpace(r.FormValue("avatar_tone")),
		Password:   r.FormValue("password"),
	}
	if input.FullName == "" || input.Email == "" || !strings.Contains(input.Email, "@") {
		h.renderWithError(w, r, actor, http.StatusUnprocessableEntity, "Valid full name and email address are required.")
		return
	}
	if !IsValidRole(input.Role) {
		h.renderWithError(w, r, actor, http.StatusUnprocessableEntity, "Please select a valid user role.")
		return
	}
	if input.Password != "" && len(input.Password) < 8 {
		h.renderWithError(w, r, actor, http.StatusUnprocessableEntity, "New password must be at least 8 characters.")
		return
	}

	updated, err := h.repo.Update(r.Context(), id, input, actor.ID)
	if err != nil {
		status := http.StatusInternalServerError
		msg := "Failed to update user."
		if errors.Is(err, ErrDuplicateEmail) || errors.Is(err, ErrUserNotFound) {
			status = http.StatusUnprocessableEntity
			msg = err.Error()
		}
		h.renderWithError(w, r, actor, status, msg)
		return
	}

	h.renderSuccess(w, r, actor, "Updated "+updated.FullName+".")
}

// ToggleActive handles POST /users/{id}/toggle-active.
func (h *Handler) ToggleActive(w http.ResponseWriter, r *http.Request) {
	actor, _ := auth.UserFromContext(r.Context())
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || id <= 0 {
		h.renderWithError(w, r, actor, http.StatusBadRequest, "Invalid user ID.")
		return
	}
	if id == actor.ID {
		h.renderWithError(w, r, actor, http.StatusUnprocessableEntity, "You cannot deactivate your own active administrator account.")
		return
	}

	target, err := h.repo.GetByID(r.Context(), id)
	if err != nil {
		status := http.StatusInternalServerError
		msg := "Failed to look up user."
		if errors.Is(err, ErrUserNotFound) {
			status = http.StatusNotFound
			msg = err.Error()
		}
		h.renderWithError(w, r, actor, status, msg)
		return
	}

	updated, err := h.repo.SetActive(r.Context(), id, !target.IsActive, actor.ID)
	if err != nil {
		h.renderWithError(w, r, actor, http.StatusInternalServerError, "Failed to update user status.")
		return
	}

	action := "deactivated"
	if updated.IsActive {
		action = "activated"
	}
	h.renderSuccess(w, r, actor, updated.FullName+" was "+action+".")
}

func (h *Handler) renderSuccess(w http.ResponseWriter, r *http.Request, actor *auth.SessionUser, notice string) {
	list, err := h.repo.List(r.Context(), "", "", "")
	data := PageData{
		Shell:  web.ShellDataForUser("Users & Access | Verity QA", "Users & access", "users", actor),
		Users:  list,
		Roles:  ValidRoles,
		Notice: notice,
	}
	if err != nil {
		data.Error = "Action succeeded, but failed to reload users."
	}
	if web.IsHTMX(r) {
		w.Header().Set("HX-Trigger", "closeModals")
		h.renderer.RenderBlock(w, http.StatusOK, "users.html", "users_content", data)
		return
	}
	http.Redirect(w, r, "/users", http.StatusSeeOther)
}

func (h *Handler) renderWithError(w http.ResponseWriter, r *http.Request, actor *auth.SessionUser, status int, errMsg string) {
	list, _ := h.repo.List(r.Context(), "", "", "")
	data := PageData{
		Shell: web.ShellDataForUser("Users & Access | Verity QA", "Users & access", "users", actor),
		Users: list,
		Roles: ValidRoles,
		Error: errMsg,
	}
	if web.IsHTMX(r) {
		w.Header().Set("HX-Trigger", "closeModals")
		h.renderer.RenderBlock(w, status, "users.html", "users_content", data)
		return
	}
	h.renderer.RenderStatus(w, r, status, "users.html", data)
}

func (h *Handler) renderPageOrTable(w http.ResponseWriter, r *http.Request, status int, data PageData) {
	if web.IsHTMX(r) && r.Header.Get("HX-Target") == "users-table" {
		h.renderer.RenderBlock(w, status, "users.html", "users_table", data)
		return
	}
	h.renderer.RenderStatus(w, r, status, "users.html", data)
}
