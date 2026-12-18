package api_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/develoFavour/relay/examples/hello"
	"github.com/develoFavour/relay/internal/api"
	"github.com/develoFavour/relay/internal/auth"
	"github.com/develoFavour/relay/internal/engine"
	"github.com/develoFavour/relay/internal/store/memory"
)

const (
	adminEmail = "admin@relay.local"
	adminPass  = "secret"
	apiToken   = "cli-token"
	dashOrigin = "http://localhost:3000"
)

func newAuthHandler(t *testing.T) http.Handler {
	t.Helper()
	return newAuthHandlerWithSignup(t, true)
}

func newAuthHandlerWithSignup(t *testing.T, signup bool) http.Handler {
	t.Helper()

	st := memory.New()
	reg := engine.NewRegistry()
	if err := hello.Register(reg); err != nil {
		t.Fatalf("register example: %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := auth.New(st, auth.Config{})
	if _, err := svc.CreateUser(context.Background(), adminEmail, adminPass); err != nil {
		t.Fatalf("create user: %v", err)
	}
	return api.New(engine.New(st, reg, log, engine.Config{}), st, log, api.Config{
		Auth:           svc,
		SignupEnabled:  signup,
		APIToken:       apiToken,
		AllowedOrigins: []string{dashOrigin},
	})
}

// do serves one request, optionally mutated (headers, cookies).
func do(t *testing.T, h http.Handler, method, path, body string, mutate func(*http.Request)) *httptest.ResponseRecorder {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req := httptest.NewRequest(method, path, reader)
	if mutate != nil {
		mutate(req)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func withCookie(token string) func(*http.Request) {
	return func(r *http.Request) {
		r.AddCookie(&http.Cookie{Name: api.SessionCookieName, Value: token})
	}
}

func TestAuthRequired(t *testing.T) {
	t.Parallel()

	h := newAuthHandler(t)
	if rec := do(t, h, http.MethodGet, "/api/v1/executions", "", nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", rec.Code)
	}
	// Health stays public.
	if rec := do(t, h, http.MethodGet, "/api/v1/health", "", nil); rec.Code != http.StatusOK {
		t.Fatalf("health status = %d, want 200", rec.Code)
	}
	// The CLI authenticates with the bearer token.
	rec := do(t, h, http.MethodGet, "/api/v1/executions", "", func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+apiToken)
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("bearer status = %d, want 200", rec.Code)
	}
	// A wrong token is rejected.
	rec = do(t, h, http.MethodGet, "/api/v1/executions", "", func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer wrong")
	})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong bearer status = %d, want 401", rec.Code)
	}
}

func TestLoginSessionLifecycle(t *testing.T) {
	t.Parallel()

	h := newAuthHandler(t)
	rec := do(t, h, http.MethodPost, "/api/v1/auth/login",
		`{"email":"admin@relay.local","password":"secret"}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("login status = %d, body = %s", rec.Code, rec.Body)
	}

	var body struct {
		Data struct {
			Token string `json:"token"`
			User  struct {
				Email string `json:"email"`
			} `json:"user"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode login: %v", err)
	}
	if body.Data.Token == "" || body.Data.User.Email != adminEmail {
		t.Fatalf("unexpected login response: %+v", body.Data)
	}
	cookie := withCookie(body.Data.Token)

	if rec := do(t, h, http.MethodGet, "/api/v1/executions", "", cookie); rec.Code != http.StatusOK {
		t.Fatalf("session status = %d, want 200", rec.Code)
	}
	if rec := do(t, h, http.MethodGet, "/api/v1/auth/me", "", cookie); rec.Code != http.StatusOK {
		t.Fatalf("me status = %d, want 200", rec.Code)
	}

	if rec := do(t, h, http.MethodPost, "/api/v1/auth/logout", "", cookie); rec.Code != http.StatusNoContent {
		t.Fatalf("logout status = %d, want 204", rec.Code)
	}
	// The revoked token no longer works.
	if rec := do(t, h, http.MethodGet, "/api/v1/executions", "", cookie); rec.Code != http.StatusUnauthorized {
		t.Fatalf("after logout status = %d, want 401", rec.Code)
	}
}

func TestLoginFailures(t *testing.T) {
	t.Parallel()

	h := newAuthHandler(t)
	rec := do(t, h, http.MethodPost, "/api/v1/auth/login",
		`{"email":"admin@relay.local","password":"nope"}`, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("bad password status = %d, want 401", rec.Code)
	}
	rec = do(t, h, http.MethodPost, "/api/v1/auth/login", `{"email":`, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad body status = %d, want 400", rec.Code)
	}
}

func TestSignupCreatesAccountAndSession(t *testing.T) {
	t.Parallel()

	h := newAuthHandler(t)
	rec := do(t, h, http.MethodPost, "/api/v1/auth/signup",
		`{"email":"Reviewer@Example.com","password":"correct horse"}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("signup status = %d, body = %s", rec.Code, rec.Body)
	}
	var body struct {
		Data struct {
			Token string `json:"token"`
			User  struct {
				ID    string `json:"id"`
				Email string `json:"email"`
			} `json:"user"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode signup: %v", err)
	}
	if body.Data.Token == "" || body.Data.User.Email != "reviewer@example.com" || body.Data.User.ID == "" {
		t.Fatalf("unexpected signup response: %+v", body.Data)
	}

	cookie := withCookie(body.Data.Token)
	rec = do(t, h, http.MethodGet, "/api/v1/auth/me", "", cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("me after signup status = %d, body = %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), "reviewer@example.com") {
		t.Fatalf("me body = %s, want created account", rec.Body)
	}

	rec = do(t, h, http.MethodPost, "/api/v1/auth/signup",
		`{"email":"reviewer@example.com","password":"another password"}`, nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate signup status = %d, want 409 (body %s)", rec.Code, rec.Body)
	}
}

func TestSignupValidationRateLimitAndFlag(t *testing.T) {
	t.Parallel()

	h := newAuthHandler(t)
	cases := []string{
		`{"email":"not-an-email","password":"correct horse"}`,
		`{"email":"user@example.com","password":"short"}`,
		`{"email":"user@example.com","password":"correct horse","bogus":true}`,
	}
	for _, body := range cases {
		rec := do(t, h, http.MethodPost, "/api/v1/auth/signup", body, nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("signup %s status = %d, want 400 (body %s)", body, rec.Code, rec.Body)
		}
	}

	// A fresh email gets its own limiter bucket. Five failed signups trip it.
	for range 5 {
		rec := do(t, h, http.MethodPost, "/api/v1/auth/signup",
			`{"email":"limited@example.com","password":"short"}`, nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("limited attempt status = %d, want 400", rec.Code)
		}
	}
	rec := do(t, h, http.MethodPost, "/api/v1/auth/signup",
		`{"email":"limited@example.com","password":"correct horse"}`, nil)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("rate-limited signup status = %d, want 429 (body %s)", rec.Code, rec.Body)
	}

	disabled := newAuthHandlerWithSignup(t, false)
	rec = do(t, disabled, http.MethodPost, "/api/v1/auth/signup",
		`{"email":"new@example.com","password":"correct horse"}`, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("disabled signup status = %d, want 403 (body %s)", rec.Code, rec.Body)
	}
}

func TestSessionMutationRejectsForeignOrigin(t *testing.T) {
	t.Parallel()

	h := newAuthHandler(t)
	rec := do(t, h, http.MethodPost, "/api/v1/auth/login",
		`{"email":"admin@relay.local","password":"secret"}`, nil)
	var body struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode login: %v", err)
	}

	const startBody = `{"workflow":"hello","version":1}`
	rec = do(t, h, http.MethodPost, "/api/v1/executions", startBody, func(r *http.Request) {
		withCookie(body.Data.Token)(r)
		r.Header.Set("Origin", "http://evil.example")
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("foreign origin status = %d, want 403", rec.Code)
	}

	rec = do(t, h, http.MethodPost, "/api/v1/executions", startBody, func(r *http.Request) {
		withCookie(body.Data.Token)(r)
		r.Header.Set("Origin", dashOrigin)
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("allowed origin status = %d, want 201 (body %s)", rec.Code, rec.Body)
	}
}
