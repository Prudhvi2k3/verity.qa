package auth

import (
	"context"
	"crypto/subtle"
	"net/http"
	"strings"
)

const (
	SessionCookieName = "verity_session"
	CSRFFormField     = "csrf_token"
	CSRFHeaderName    = "X-CSRF-Token"
)

type contextKey string

const userContextKey contextKey = "verity_session_user"

// UserFromContext retrieves the authenticated user attached by RequireAuth.
func UserFromContext(ctx context.Context) (*SessionUser, bool) {
	u, ok := ctx.Value(userContextKey).(*SessionUser)
	return u, ok && u != nil
}

// WithUser returns a child context carrying the authenticated user (useful in tests).
func WithUser(ctx context.Context, user *SessionUser) context.Context {
	return context.WithValue(ctx, userContextKey, user)
}

// RequireAuth blocks unauthenticated requests, redirecting browser/HTMX requests to /login.
func RequireAuth(store SessionStore) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if store == nil {
				redirectToLogin(w, r)
				return
			}

			cookie, err := r.Cookie(SessionCookieName)
			if err != nil || cookie.Value == "" {
				redirectToLogin(w, r)
				return
			}

			user, err := store.GetSessionUser(r.Context(), cookie.Value)
			if err != nil {
				redirectToLogin(w, r)
				return
			}

			next.ServeHTTP(w, r.WithContext(WithUser(r.Context(), user)))
		})
	}
}

// RequireAdmin ensures the authenticated user has the global admin role.
func RequireAdmin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, ok := UserFromContext(r.Context())
		if !ok {
			redirectToLogin(w, r)
			return
		}
		if user.Role != "admin" {
			http.Error(w, "forbidden: administrator access required", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// CSRFProtection validates the per-session CSRF token on state-changing requests.
func CSRFProtection(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}

		user, ok := UserFromContext(r.Context())
		if !ok || user.CSRFToken == "" {
			http.Error(w, "forbidden: missing session for CSRF check", http.StatusForbidden)
			return
		}

		token := r.Header.Get(CSRFHeaderName)
		if token == "" {
			if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
				_ = r.ParseMultipartForm(10 << 20)
			} else {
				_ = r.ParseForm()
			}
			token = r.FormValue(CSRFFormField)
		}

		if subtle.ConstantTimeCompare([]byte(token), []byte(user.CSRFToken)) != 1 {
			http.Error(w, "forbidden: invalid CSRF token", http.StatusForbidden)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func redirectToLogin(w http.ResponseWriter, r *http.Request) {
	if strings.EqualFold(r.Header.Get("HX-Request"), "true") {
		w.Header().Set("HX-Redirect", "/login")
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}
