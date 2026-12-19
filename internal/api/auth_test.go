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

func loginToken(t *testing.T, h http.Handler, email, password string) string {
	t.Helper()
	rec := do(t, h, http.MethodPost, "/api/v1/auth/login",
		`{"email":"`+email+`","password":"`+password+`"}`, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("login %s status = %d, body = %s", email, rec.Code, rec.Body)
	}
	var body struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode login: %v", err)
	}
	return body.Data.Token
}

func signupToken(t *testing.T, h http.Handler, email, password string) string {
	t.Helper()
	rec := do(t, h, http.MethodPost, "/api/v1/auth/signup",
		`{"email":"`+email+`","password":"`+password+`"}`, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("signup %s status = %d, body = %s", email, rec.Code, rec.Body)
	}
	var body struct {
		Data struct {
			Token string `json:"token"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode signup: %v", err)
	}
	return body.Data.Token
}

func startExecutionID(t *testing.T, h http.Handler, token, idempotencyKey string) (string, int) {
	t.Helper()
	rec := do(t, h, http.MethodPost, "/api/v1/executions",
		`{"workflow":"hello","version":1,"input":{"name":"owned"}}`,
		func(r *http.Request) {
			withCookie(token)(r)
			if idempotencyKey != "" {
				r.Header.Set("Idempotency-Key", idempotencyKey)
			}
		})
	if rec.Code != http.StatusCreated && rec.Code != http.StatusOK {
		t.Fatalf("start status = %d, body = %s", rec.Code, rec.Body)
	}
	var body struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode start: %v", err)
	}
	return body.Data.ID, rec.Code
}

func listedExecutionIDs(t *testing.T, rec *httptest.ResponseRecorder) []string {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("list status = %d, body = %s", rec.Code, rec.Body)
	}
	var body struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	ids := make([]string, len(body.Data))
	for i, e := range body.Data {
		ids[i] = e.ID
	}
	return ids
}

func containsID(ids []string, id string) bool {
	for _, candidate := range ids {
		if candidate == id {
			return true
		}
	}
	return false
}

func TestExecutionsAreIsolatedByOwner(t *testing.T) {
	t.Parallel()

	h := newAuthHandler(t)
	adminToken := loginToken(t, h, adminEmail, adminPass)
	adminID, _ := startExecutionID(t, h, adminToken, "")

	reviewerToken := signupToken(t, h, "reviewer@example.com", "correct horse")
	reviewerCookie := withCookie(reviewerToken)

	// A fresh account starts with an empty, zeroed view.
	if ids := listedExecutionIDs(t, do(t, h, http.MethodGet, "/api/v1/executions", "", reviewerCookie)); containsID(ids, adminID) || len(ids) != 0 {
		t.Fatalf("new account list = %v, want no executions", ids)
	}
	rec := do(t, h, http.MethodGet, "/api/v1/stats", "", reviewerCookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("stats status = %d, body = %s", rec.Code, rec.Body)
	}
	var stats struct {
		Data struct {
			ExecutionsByStatus map[string]int64 `json:"executionsByStatus"`
			PendingTasksByKind map[string]int64 `json:"pendingTasksByKind"`
			LeasedTasks        int64            `json:"leasedTasks"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
		t.Fatalf("decode stats: %v", err)
	}
	if len(stats.Data.ExecutionsByStatus) != 0 || len(stats.Data.PendingTasksByKind) != 0 || stats.Data.LeasedTasks != 0 {
		t.Fatalf("new account stats = %+v, want zeros", stats.Data)
	}

	// Another account's execution is indistinguishable from a missing one.
	for _, tc := range []struct {
		method, path, body string
	}{
		{http.MethodGet, "/api/v1/executions/" + adminID, ""},
		{http.MethodGet, "/api/v1/executions/" + adminID + "/events", ""},
		{http.MethodGet, "/api/v1/executions/" + adminID + "/stream", ""},
		{http.MethodPost, "/api/v1/executions/" + adminID + "/cancel", `{}`},
		{http.MethodPost, "/api/v1/executions/" + adminID + "/signals/approval", `{}`},
	} {
		rec := do(t, h, tc.method, tc.path, tc.body, reviewerCookie)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s %s as foreign account = %d, want 404 (body %s)", tc.method, tc.path, rec.Code, rec.Body)
		}
	}

	// Each account sees only what it started.
	reviewerID, _ := startExecutionID(t, h, reviewerToken, "")
	if ids := listedExecutionIDs(t, do(t, h, http.MethodGet, "/api/v1/executions", "", reviewerCookie)); len(ids) != 1 || ids[0] != reviewerID {
		t.Fatalf("reviewer list = %v, want [%s]", ids, reviewerID)
	}
	if ids := listedExecutionIDs(t, do(t, h, http.MethodGet, "/api/v1/executions", "", withCookie(adminToken))); len(ids) != 1 || ids[0] != adminID {
		t.Fatalf("admin list = %v, want [%s]", ids, adminID)
	}
	if rec := do(t, h, http.MethodGet, "/api/v1/executions/"+reviewerID, "", withCookie(adminToken)); rec.Code != http.StatusNotFound {
		t.Fatalf("admin reading reviewer execution status = %d, want 404", rec.Code)
	}

	// The operator bearer token still sees every account and can start
	// unowned executions, which no dashboard session can inspect.
	operatorIDs := listedExecutionIDs(t, do(t, h, http.MethodGet, "/api/v1/executions", "", func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+apiToken)
	}))
	if len(operatorIDs) != 2 || !containsID(operatorIDs, adminID) || !containsID(operatorIDs, reviewerID) {
		t.Fatalf("operator list = %v, want both account executions", operatorIDs)
	}
	rec = do(t, h, http.MethodPost, "/api/v1/executions",
		`{"workflow":"hello","version":1}`, func(r *http.Request) {
			r.Header.Set("Authorization", "Bearer "+apiToken)
		})
	if rec.Code != http.StatusCreated {
		t.Fatalf("operator start status = %d, body = %s", rec.Code, rec.Body)
	}
	var started struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil {
		t.Fatalf("decode operator start: %v", err)
	}
	if rec := do(t, h, http.MethodGet, "/api/v1/executions/"+started.Data.ID, "", reviewerCookie); rec.Code != http.StatusNotFound {
		t.Fatalf("session reading operator execution status = %d, want 404", rec.Code)
	}
}

func TestIdempotencyKeysAreScopedByOwner(t *testing.T) {
	t.Parallel()

	h := newAuthHandler(t)
	adminToken := loginToken(t, h, adminEmail, adminPass)
	adminID, code := startExecutionID(t, h, adminToken, "shared-key")
	if code != http.StatusCreated {
		t.Fatalf("first start status = %d, want 201", code)
	}
	repeatID, code := startExecutionID(t, h, adminToken, "shared-key")
	if code != http.StatusOK || repeatID != adminID {
		t.Fatalf("admin retry = %s (%d), want original %s (200)", repeatID, code, adminID)
	}

	reviewerToken := signupToken(t, h, "reviewer@example.com", "correct horse")
	reviewerID, code := startExecutionID(t, h, reviewerToken, "shared-key")
	if code != http.StatusCreated || reviewerID == adminID {
		t.Fatalf("reviewer start with same key = %s (%d), want a new 201 execution", reviewerID, code)
	}
	repeatID, code = startExecutionID(t, h, reviewerToken, "shared-key")
	if code != http.StatusOK || repeatID != reviewerID {
		t.Fatalf("reviewer retry = %s (%d), want original %s (200)", repeatID, code, reviewerID)
	}
	if rec := do(t, h, http.MethodGet, "/api/v1/executions/"+adminID, "", withCookie(reviewerToken)); rec.Code != http.StatusNotFound {
		t.Fatalf("reviewer probe via idempotency key = %d, want 404", rec.Code)
	}

	// Unowned operator starts have their own key namespace too.
	operatorKey := func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+apiToken)
		r.Header.Set("Idempotency-Key", "shared-key")
	}
	rec := do(t, h, http.MethodPost, "/api/v1/executions", `{"workflow":"hello","version":1}`, operatorKey)
	if rec.Code != http.StatusCreated {
		t.Fatalf("operator start status = %d, body = %s", rec.Code, rec.Body)
	}
	var started struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil {
		t.Fatalf("decode operator start: %v", err)
	}
	if started.Data.ID == adminID || started.Data.ID == reviewerID {
		t.Fatalf("operator start reused an account execution ID: %s", started.Data.ID)
	}
	rec = do(t, h, http.MethodPost, "/api/v1/executions", `{"workflow":"hello","version":1}`, operatorKey)
	if rec.Code != http.StatusOK {
		t.Fatalf("operator retry status = %d, want 200 (body %s)", rec.Code, rec.Body)
	}
}
