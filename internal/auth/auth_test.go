package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

type stubSessionStore struct {
	authUser    *SessionUser
	authErr     error
	sessionUser *SessionUser
	sessionErr  error
	deleted     bool
}

func (s *stubSessionStore) Authenticate(_ context.Context, _, _ string) (*SessionUser, error) {
	return s.authUser, s.authErr
}

func (s *stubSessionStore) CreateSession(_ context.Context, _ int64, _ time.Duration) (string, string, error) {
	return "raw-session-token", "csrf-token-123", nil
}

func (s *stubSessionStore) GetSessionUser(_ context.Context, rawToken string) (*SessionUser, error) {
	if s.sessionErr != nil || s.sessionUser == nil || rawToken != "valid-token" {
		return nil, ErrSessionNotFound
	}
	return s.sessionUser, nil
}

func (s *stubSessionStore) DeleteSession(_ context.Context, _ string) error {
	s.deleted = true
	return nil
}

type stubRenderer struct {
	lastStatus int
	lastData   any
}

func (r *stubRenderer) RenderStandaloneStatus(w http.ResponseWriter, status int, _ string, data any) {
	r.lastStatus = status
	r.lastData = data
	w.WriteHeader(status)
}

func TestPasswordHashing(t *testing.T) {
	if _, err := HashPassword("short"); err == nil {
		t.Fatal("expected error for short password")
	}

	hash, err := HashPassword("StrongPass123!")
	if err != nil {
		t.Fatalf("HashPassword failed: %v", err)
	}
	if !VerifyPassword(hash, "StrongPass123!") {
		t.Fatal("expected VerifyPassword to succeed")
	}
	if VerifyPassword(hash, "WrongPass") {
		t.Fatal("expected VerifyPassword to reject wrong password")
	}
}

func TestRequireAuthMiddleware(t *testing.T) {
	store := &stubSessionStore{
		sessionUser: &SessionUser{ID: 1, Email: "a@b.com", Role: "qa_lead", IsActive: true, CSRFToken: "tok"},
	}
	protected := RequireAuth(store)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Unauthenticated browser request -> 303 redirect to /login.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rec := httptest.NewRecorder()
	protected.ServeHTTP(rec, req)
	if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != "/login" {
		t.Fatalf("expected 303 -> /login, got %d (%s)", rec.Code, rec.Header().Get("Location"))
	}

	// Unauthenticated HTMX request -> 401 with HX-Redirect.
	htmxReq := httptest.NewRequest(http.MethodGet, "/", nil)
	htmxReq.Header.Set("HX-Request", "true")
	htmxRec := httptest.NewRecorder()
	protected.ServeHTTP(htmxRec, htmxReq)
	if htmxRec.Code != http.StatusUnauthorized || htmxRec.Header().Get("HX-Redirect") != "/login" {
		t.Fatalf("expected 401 HX-Redirect /login, got %d", htmxRec.Code)
	}

	// Valid cookie -> 200.
	okReq := httptest.NewRequest(http.MethodGet, "/", nil)
	okReq.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "valid-token"})
	okRec := httptest.NewRecorder()
	protected.ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", okRec.Code)
	}
}

func TestCSRFProtectionMiddleware(t *testing.T) {
	handler := CSRFProtection(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	user := &SessionUser{ID: 1, CSRFToken: "secret-csrf"}

	// POST without token -> 403.
	reqNoTok := httptest.NewRequest(http.MethodPost, "/projects", nil)
	reqNoTok = reqNoTok.WithContext(WithUser(reqNoTok.Context(), user))
	recNoTok := httptest.NewRecorder()
	handler.ServeHTTP(recNoTok, reqNoTok)
	if recNoTok.Code != http.StatusForbidden {
		t.Fatalf("expected 403 without CSRF token, got %d", recNoTok.Code)
	}

	// POST with header token -> 200.
	reqHdr := httptest.NewRequest(http.MethodPost, "/projects", nil)
	reqHdr.Header.Set(CSRFHeaderName, "secret-csrf")
	reqHdr = reqHdr.WithContext(WithUser(reqHdr.Context(), user))
	recHdr := httptest.NewRecorder()
	handler.ServeHTTP(recHdr, reqHdr)
	if recHdr.Code != http.StatusOK {
		t.Fatalf("expected 200 with header CSRF token, got %d", recHdr.Code)
	}

	// POST with form field token -> 200.
	form := url.Values{CSRFFormField: {"secret-csrf"}}
	reqForm := httptest.NewRequest(http.MethodPost, "/projects", strings.NewReader(form.Encode()))
	reqForm.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqForm = reqForm.WithContext(WithUser(reqForm.Context(), user))
	recForm := httptest.NewRecorder()
	handler.ServeHTTP(recForm, reqForm)
	if recForm.Code != http.StatusOK {
		t.Fatalf("expected 200 with form CSRF token, got %d", recForm.Code)
	}
}

func TestLoginAndLogoutHandlers(t *testing.T) {
	renderer := &stubRenderer{}
	store := &stubSessionStore{
		authUser: &SessionUser{ID: 7, Email: "admin@verity.qa", Role: "admin", IsActive: true},
	}
	h := NewHandler(store, renderer)

	form := url.Values{"email": {"admin@verity.qa"}, "password": {"StrongPass123!"}}
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rec := httptest.NewRecorder()
	h.HandleLogin(rec, req)

	if rec.Code != http.StatusSeeOther {
		t.Fatalf("expected 303 on login success, got %d", rec.Code)
	}
	cookies := rec.Result().Cookies()
	if len(cookies) == 0 || cookies[0].Name != SessionCookieName || !cookies[0].HttpOnly {
		t.Fatalf("expected HttpOnly session cookie, got %+v", cookies)
	}

	// Inactive user -> 403.
	store.authErr = ErrUserInactive
	recInactive := httptest.NewRecorder()
	reqInactive := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	reqInactive.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	h.HandleLogin(recInactive, reqInactive)
	if recInactive.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for inactive user, got %d", recInactive.Code)
	}

	// Logout -> clears session.
	reqOut := httptest.NewRequest(http.MethodPost, "/logout", nil)
	reqOut.AddCookie(&http.Cookie{Name: SessionCookieName, Value: "valid-token"})
	recOut := httptest.NewRecorder()
	h.HandleLogout(recOut, reqOut)
	if !store.deleted || recOut.Code != http.StatusSeeOther {
		t.Fatalf("expected session deleted and 303 redirect, got deleted=%v code=%d", store.deleted, recOut.Code)
	}
}
