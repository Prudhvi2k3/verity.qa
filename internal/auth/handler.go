package auth

import (
	"errors"
	"net/http"
	"os"
	"strings"
	"time"
)

const defaultSessionTTL = 12 * time.Hour

// TemplateRenderer renders standalone HTML pages such as login.html.
type TemplateRenderer interface {
	RenderStandaloneStatus(w http.ResponseWriter, status int, page string, data any)
}

// LoginPageData is passed to login.html.
type LoginPageData struct {
	Email string
	Error string
}

// Handler handles login and logout HTTP endpoints.
type Handler struct {
	store    SessionStore
	renderer TemplateRenderer
}

// NewHandler creates an auth Handler.
func NewHandler(store SessionStore, renderer TemplateRenderer) *Handler {
	return &Handler{store: store, renderer: renderer}
}

// ShowLogin renders the login page or redirects authenticated users to /.
func (h *Handler) ShowLogin(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(SessionCookieName); err == nil && cookie.Value != "" {
		if _, err := h.store.GetSessionUser(r.Context(), cookie.Value); err == nil {
			http.Redirect(w, r, "/", http.StatusSeeOther)
			return
		}
	}
	h.renderer.RenderStandaloneStatus(w, http.StatusOK, "login.html", LoginPageData{})
}

// HandleLogin validates credentials, creates a server-side session, and sets the session cookie.
func (h *Handler) HandleLogin(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		h.renderer.RenderStandaloneStatus(w, http.StatusBadRequest, "login.html", LoginPageData{Error: "Invalid form submission."})
		return
	}

	email := strings.TrimSpace(r.FormValue("email"))
	password := r.FormValue("password")
	if email == "" || password == "" {
		h.renderer.RenderStandaloneStatus(w, http.StatusUnprocessableEntity, "login.html", LoginPageData{
			Email: email,
			Error: "Email and password are required.",
		})
		return
	}

	user, err := h.store.Authenticate(r.Context(), email, password)
	if err != nil {
		msg := "Invalid email or password."
		status := http.StatusUnauthorized
		if errors.Is(err, ErrUserInactive) {
			msg = "Your account has been deactivated. Contact an administrator."
			status = http.StatusForbidden
		}
		h.renderer.RenderStandaloneStatus(w, status, "login.html", LoginPageData{Email: email, Error: msg})
		return
	}

	rawToken, _, err := h.store.CreateSession(r.Context(), user.ID, defaultSessionTTL)
	if err != nil {
		h.renderer.RenderStandaloneStatus(w, http.StatusInternalServerError, "login.html", LoginPageData{
			Email: email,
			Error: "Unable to create session. Please try again.",
		})
		return
	}

	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    rawToken,
		Path:     "/",
		MaxAge:   int(defaultSessionTTL.Seconds()),
		HttpOnly: true,
		Secure:   isSecureRequest(r),
		SameSite: http.SameSiteLaxMode,
	})

	http.Redirect(w, r, "/", http.StatusSeeOther)
}

// HandleLogout terminates the server-side session and clears the session cookie.
func (h *Handler) HandleLogout(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(SessionCookieName); err == nil && cookie.Value != "" {
		_ = h.store.DeleteSession(r.Context(), cookie.Value)
	}

	http.SetCookie(w, &http.Cookie{
		Name:     SessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		Secure:   isSecureRequest(r),
		SameSite: http.SameSiteLaxMode,
	})

	if strings.EqualFold(r.Header.Get("HX-Request"), "true") {
		w.Header().Set("HX-Redirect", "/login")
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func isSecureRequest(r *http.Request) bool {
	if strings.EqualFold(os.Getenv("COOKIE_SECURE"), "true") {
		return true
	}
	return r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}
