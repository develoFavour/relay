package api_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/develoFavour/relay/examples/hello"
	"github.com/develoFavour/relay/internal/api"
	"github.com/develoFavour/relay/internal/auth"
	"github.com/develoFavour/relay/internal/engine"
	"github.com/develoFavour/relay/internal/store/memory"
)

type createdKeyResponse struct {
	Data struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		Prefix    string `json:"prefix"`
		Token     string `json:"token"`
		ExpiresAt string `json:"expiresAt"`
	} `json:"data"`
}

func createKey(t *testing.T, h http.Handler, token, name string, days int) createdKeyResponse {
	t.Helper()
	body, err := json.Marshal(map[string]any{"name": name, "expiresInDays": days})
	if err != nil {
		t.Fatalf("marshal create key: %v", err)
	}
	rec := do(t, h, http.MethodPost, "/api/v1/auth/api-keys", string(body), func(r *http.Request) {
		withCookie(token)(r)
		r.Header.Set("Origin", dashOrigin)
	})
	if rec.Code != http.StatusCreated {
		t.Fatalf("create key status = %d, body = %s", rec.Code, rec.Body)
	}
	var out createdKeyResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode create key: %v", err)
	}
	if out.Data.ID == "" || out.Data.Token == "" || out.Data.Prefix == "" {
		t.Fatalf("incomplete created key response: %s", rec.Body)
	}
	return out
}

func withBearer(token string) func(*http.Request) {
	return func(r *http.Request) {
		r.Header.Set("Authorization", "Bearer "+token)
	}
}

func TestAPIKeyManagementAndScoping(t *testing.T) {
	t.Parallel()

	h := newAuthHandler(t)
	adminToken := loginToken(t, h, adminEmail, adminPass)
	reviewerToken := signupToken(t, h, "reviewer@example.com", "correct horse")

	created := createKey(t, h, adminToken, "  CI deploy  ", 30)
	if created.Data.Name != "CI deploy" {
		t.Fatalf("name = %q, want trimmed", created.Data.Name)
	}
	if !strings.HasPrefix(created.Data.Token, auth.APIKeyTokenPrefix) {
		t.Fatalf("token %q does not carry the API key prefix", created.Data.Token)
	}
	if !strings.HasPrefix(created.Data.Token, created.Data.Prefix) {
		t.Fatalf("prefix %q is not a prefix of the token", created.Data.Prefix)
	}
	if strings.Contains(created.Data.Token, created.Data.ID) {
		t.Fatal("token should not embed the key ID")
	}
	if created.Data.ExpiresAt == "" {
		t.Fatal("created key is missing expiresAt")
	}

	// The listing belongs to the owning session only and never leaks the
	// token or its hash.
	rec := do(t, h, http.MethodGet, "/api/v1/auth/api-keys", "", withCookie(adminToken))
	if rec.Code != http.StatusOK {
		t.Fatalf("list keys status = %d, body = %s", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), created.Data.Token) || strings.Contains(rec.Body.String(), "keyHash") {
		t.Fatalf("list keys leaked secret material: %s", rec.Body)
	}
	var listed struct {
		Data []struct {
			ID         string  `json:"id"`
			Name       string  `json:"name"`
			Prefix     string  `json:"prefix"`
			LastUsedAt *string `json:"lastUsedAt"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode list keys: %v", err)
	}
	if len(listed.Data) != 1 || listed.Data[0].ID != created.Data.ID || listed.Data[0].LastUsedAt != nil {
		t.Fatalf("listed keys = %+v, want the unused created key", listed.Data)
	}

	rec = do(t, h, http.MethodGet, "/api/v1/auth/api-keys", "", withCookie(reviewerToken))
	if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"data":[]}` {
		t.Fatalf("reviewer keys = %d %s, want empty list", rec.Code, rec.Body)
	}

	// A key authenticates as its owning account.
	rec = do(t, h, http.MethodGet, "/api/v1/auth/me", "", withBearer(created.Data.Token))
	if rec.Code != http.StatusOK {
		t.Fatalf("me with key status = %d, body = %s", rec.Code, rec.Body)
	}
	var me struct {
		Data struct {
			Kind string `json:"kind"`
			User struct {
				Email string `json:"email"`
			} `json:"user"`
			APIKey struct {
				ID string `json:"id"`
			} `json:"apiKey"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil {
		t.Fatalf("decode me: %v", err)
	}
	if me.Data.Kind != "api_key" || me.Data.User.Email != adminEmail || me.Data.APIKey.ID != created.Data.ID {
		t.Fatalf("me with key = %+v", me.Data)
	}

	// An execution started with the key belongs to the key's account.
	rec = do(t, h, http.MethodPost, "/api/v1/executions",
		`{"workflow":"hello","version":1,"input":{"name":"api-key"}}`, withBearer(created.Data.Token))
	if rec.Code != http.StatusCreated {
		t.Fatalf("start with key status = %d, body = %s", rec.Code, rec.Body)
	}
	var started struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &started); err != nil {
		t.Fatalf("decode start: %v", err)
	}
	keyIDs := listedExecutionIDs(t, do(t, h, http.MethodGet, "/api/v1/executions", "", withBearer(created.Data.Token)))
	if len(keyIDs) != 1 || keyIDs[0] != started.Data.ID {
		t.Fatalf("key list = %v, want [%s]", keyIDs, started.Data.ID)
	}
	adminIDs := listedExecutionIDs(t, do(t, h, http.MethodGet, "/api/v1/executions", "", withCookie(adminToken)))
	if len(adminIDs) != 1 || adminIDs[0] != started.Data.ID {
		t.Fatalf("admin session list = %v, want the key-started execution", adminIDs)
	}
	reviewerIDs := listedExecutionIDs(t, do(t, h, http.MethodGet, "/api/v1/executions", "", withCookie(reviewerToken)))
	if len(reviewerIDs) != 0 {
		t.Fatalf("reviewer list = %v, want none", reviewerIDs)
	}
	if rec := do(t, h, http.MethodGet, "/api/v1/executions/"+started.Data.ID, "", withCookie(reviewerToken)); rec.Code != http.StatusNotFound {
		t.Fatalf("reviewer reading key execution status = %d, want 404", rec.Code)
	}

	// Another account's key cannot be revoked, and management is closed to
	// non-session principals.
	rec = do(t, h, http.MethodDelete, "/api/v1/auth/api-keys/"+created.Data.ID, "", func(r *http.Request) {
		withCookie(reviewerToken)(r)
		r.Header.Set("Origin", dashOrigin)
	})
	if rec.Code != http.StatusNotFound {
		t.Fatalf("foreign revoke status = %d, want 404 (body %s)", rec.Code, rec.Body)
	}
	for _, tc := range []struct {
		label  string
		mutate func(*http.Request)
	}{
		{"api key", withBearer(created.Data.Token)},
		{"operator token", withBearer(apiToken)},
	} {
		rec := do(t, h, http.MethodPost, "/api/v1/auth/api-keys", `{"name":"nope"}`, tc.mutate)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s create key status = %d, want 403 (body %s)", tc.label, rec.Code, rec.Body)
		}
		rec = do(t, h, http.MethodGet, "/api/v1/auth/api-keys", "", tc.mutate)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s list keys status = %d, want 403 (body %s)", tc.label, rec.Code, rec.Body)
		}
	}

	// Creation requires an allowed origin and valid fields.
	rec = do(t, h, http.MethodPost, "/api/v1/auth/api-keys", `{"name":"csrf"}`, func(r *http.Request) {
		withCookie(adminToken)(r)
		r.Header.Set("Origin", "http://evil.example")
	})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("foreign origin create status = %d, want 403", rec.Code)
	}
	for _, body := range []string{`{"name":""}`, `{"name":"x","expiresInDays":-1}`, `{"name":"x","bogus":true}`, `{`} {
		rec = do(t, h, http.MethodPost, "/api/v1/auth/api-keys", body, func(r *http.Request) {
			withCookie(adminToken)(r)
			r.Header.Set("Origin", dashOrigin)
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("create with %s status = %d, want 400 (body %s)", body, rec.Code, rec.Body)
		}
	}

	// Revocation removes access immediately.
	rec = do(t, h, http.MethodDelete, "/api/v1/auth/api-keys/"+created.Data.ID, "", func(r *http.Request) {
		withCookie(adminToken)(r)
		r.Header.Set("Origin", dashOrigin)
	})
	if rec.Code != http.StatusNoContent {
		t.Fatalf("revoke status = %d, want 204 (body %s)", rec.Code, rec.Body)
	}
	if rec := do(t, h, http.MethodGet, "/api/v1/executions", "", withBearer(created.Data.Token)); rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked key status = %d, want 401 (body %s)", rec.Code, rec.Body)
	}
	if rec := do(t, h, http.MethodDelete, "/api/v1/auth/api-keys/"+created.Data.ID, "", func(r *http.Request) {
		withCookie(adminToken)(r)
		r.Header.Set("Origin", dashOrigin)
	}); rec.Code != http.StatusNotFound {
		t.Fatalf("second revoke status = %d, want 404", rec.Code)
	}
	for _, bad := range []string{"not-a-token", auth.APIKeyTokenPrefix + "unknown"} {
		rec := do(t, h, http.MethodGet, "/api/v1/executions", "", withBearer(bad))
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("bad bearer %q status = %d, want 401", bad, rec.Code)
		}
	}
}

func TestExpiredAPIKeyIsRejected(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	st := memory.New()
	reg := engine.NewRegistry()
	if err := hello.Register(reg); err != nil {
		t.Fatalf("register example: %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	svc := auth.New(st, auth.Config{Now: func() time.Time { return now }})
	if _, err := svc.CreateUser(context.Background(), adminEmail, adminPass); err != nil {
		t.Fatalf("create user: %v", err)
	}
	h := api.New(engine.New(st, reg, log, engine.Config{}), st, log, api.Config{
		Auth:           svc,
		APIToken:       apiToken,
		AllowedOrigins: []string{dashOrigin},
	})

	token := loginToken(t, h, adminEmail, adminPass)
	created := createKey(t, h, token, "short-lived", 1)
	if rec := do(t, h, http.MethodGet, "/api/v1/auth/me", "", withBearer(created.Data.Token)); rec.Code != http.StatusOK {
		t.Fatalf("fresh key status = %d, body = %s", rec.Code, rec.Body)
	}

	now = now.Add(25 * time.Hour)
	rec := do(t, h, http.MethodGet, "/api/v1/auth/me", "", withBearer(created.Data.Token))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expired key status = %d, want 401 (body %s)", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), "invalid API token") {
		t.Fatalf("expired key body = %s, want invalid API token", rec.Body)
	}
}
