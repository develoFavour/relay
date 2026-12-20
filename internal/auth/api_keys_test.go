package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/develoFavour/relay/internal/domain"
)

func TestAPIKeyLifecycle(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	svc := newTestService(t, &now)
	ctx := context.Background()

	user, err := svc.CreateUser(ctx, "keys@example.com", "correct horse")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	other, err := svc.CreateUser(ctx, "other@example.com", "correct horse")
	if err != nil {
		t.Fatalf("CreateUser other: %v", err)
	}

	key, token, err := svc.CreateAPIKey(ctx, user.ID, "  CI deploy  ", 30)
	if err != nil {
		t.Fatalf("CreateAPIKey: %v", err)
	}
	if key.Name != "CI deploy" {
		t.Fatalf("name = %q, want trimmed", key.Name)
	}
	if !IsAPIKeyToken(token) {
		t.Fatalf("token %q missing API key prefix", token)
	}
	if !strings.HasPrefix(token, key.Prefix) {
		t.Fatalf("prefix %q is not a prefix of %q", key.Prefix, token)
	}
	if key.KeyHash == "" || key.KeyHash == token {
		t.Fatal("API key hash was not stored separately from the token")
	}
	if want := now.Add(30 * 24 * time.Hour); !key.ExpiresAt.Equal(want) {
		t.Fatalf("expiry = %v, want %v", key.ExpiresAt, want)
	}

	keys, err := svc.ListAPIKeys(ctx, user.ID)
	if err != nil {
		t.Fatalf("ListAPIKeys: %v", err)
	}
	if len(keys) != 1 || keys[0].ID != key.ID {
		t.Fatalf("keys = %+v, want the created key", keys)
	}
	if keys, err := svc.ListAPIKeys(ctx, other.ID); err != nil || len(keys) != 0 {
		t.Fatalf("other account keys = %+v, %v, want empty", keys, err)
	}

	authenticated, err := svc.AuthenticateAPIKey(ctx, token)
	if err != nil {
		t.Fatalf("AuthenticateAPIKey: %v", err)
	}
	if authenticated.ID != key.ID || authenticated.UserID != user.ID {
		t.Fatalf("authenticated key = %+v, want %s for %s", authenticated, key.ID, user.ID)
	}
	if authenticated.LastUsedAt == nil {
		t.Fatal("last used was not recorded")
	}

	if _, err := svc.AuthenticateAPIKey(ctx, "not-an-api-key"); !errors.Is(err, ErrInvalidAPIKey) {
		t.Fatalf("wrong format error = %v, want ErrInvalidAPIKey", err)
	}
	if _, err := svc.AuthenticateAPIKey(ctx, APIKeyTokenPrefix+"unknown"); !errors.Is(err, ErrInvalidAPIKey) {
		t.Fatalf("unknown key error = %v, want ErrInvalidAPIKey", err)
	}

	// A key cannot be revoked by another account.
	otherKey, otherToken, err := svc.CreateAPIKey(ctx, user.ID, "other key", 30)
	if err != nil {
		t.Fatalf("CreateAPIKey second: %v", err)
	}
	if err := svc.RevokeAPIKey(ctx, other.ID, otherKey.ID); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("foreign revoke error = %v, want ErrNotFound", err)
	}
	if _, err := svc.AuthenticateAPIKey(ctx, otherToken); err != nil {
		t.Fatalf("foreign revoke removed the key: %v", err)
	}
	if err := svc.RevokeAPIKey(ctx, user.ID, otherKey.ID); err != nil {
		t.Fatalf("RevokeAPIKey: %v", err)
	}
	if _, err := svc.AuthenticateAPIKey(ctx, otherToken); !errors.Is(err, ErrInvalidAPIKey) {
		t.Fatalf("revoked key error = %v, want ErrInvalidAPIKey", err)
	}

	// Expiry is enforced by the service clock.
	now = now.Add(31 * 24 * time.Hour)
	if _, err := svc.AuthenticateAPIKey(ctx, token); !errors.Is(err, ErrInvalidAPIKey) {
		t.Fatalf("expired key error = %v, want ErrInvalidAPIKey", err)
	}
}

func TestCreateAPIKeyValidationAndDefaults(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	svc := newTestService(t, &now)
	ctx := context.Background()
	user, err := svc.CreateUser(ctx, "validation@example.com", "correct horse")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	for _, tc := range []struct {
		name  string
		days  int
		label string
	}{
		{"empty name", 90, "API key name is required"},
		{"long name", 90, "API key name must be at most 64 characters"},
		{"negative expiry", -1, "expiresInDays must be between 1 and 3650"},
		{"too long expiry", MaxAPIKeyExpiryDays + 1, "expiresInDays must be between 1 and 3650"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			name := "valid"
			if tc.name == "empty name" {
				name = "   "
			}
			if tc.name == "long name" {
				name = strings.Repeat("a", MaxAPIKeyNameLength+1)
			}
			if _, _, err := svc.CreateAPIKey(ctx, user.ID, name, tc.days); !errors.Is(err, domain.ErrInvalid) || !strings.Contains(err.Error(), tc.label) {
				t.Fatalf("CreateAPIKey error = %v, want ErrInvalid containing %q", err, tc.label)
			}
		})
	}

	key, _, err := svc.CreateAPIKey(ctx, user.ID, "default expiry", 0)
	if err != nil {
		t.Fatalf("CreateAPIKey default: %v", err)
	}
	if want := now.Add(DefaultAPIKeyExpiryDays * 24 * time.Hour); !key.ExpiresAt.Equal(want) {
		t.Fatalf("default expiry = %v, want %v", key.ExpiresAt, want)
	}
}

func TestPurgeExpiredAPIKeys(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	svc := newTestService(t, &now)
	ctx := context.Background()
	user, err := svc.CreateUser(ctx, "purge@example.com", "correct horse")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	expired, expiredToken, err := svc.CreateAPIKey(ctx, user.ID, "expired", 1)
	if err != nil {
		t.Fatalf("CreateAPIKey expired: %v", err)
	}
	now = now.Add(48 * time.Hour)
	active, activeToken, err := svc.CreateAPIKey(ctx, user.ID, "active", 30)
	if err != nil {
		t.Fatalf("CreateAPIKey active: %v", err)
	}

	n, err := svc.PurgeExpired(ctx)
	if err != nil {
		t.Fatalf("PurgeExpired: %v", err)
	}
	if n != 1 {
		t.Fatalf("purged %d rows, want 1", n)
	}
	keys, err := svc.ListAPIKeys(ctx, user.ID)
	if err != nil {
		t.Fatalf("ListAPIKeys: %v", err)
	}
	if len(keys) != 1 || keys[0].ID != active.ID {
		t.Fatalf("keys after purge = %+v, want only %s", keys, active.ID)
	}
	if _, err := svc.AuthenticateAPIKey(ctx, expiredToken); !errors.Is(err, ErrInvalidAPIKey) {
		t.Fatalf("purged key error = %v, want ErrInvalidAPIKey", err)
	}
	if _, err := svc.AuthenticateAPIKey(ctx, activeToken); err != nil {
		t.Fatalf("active key was invalidated: %v", err)
	}
	_ = expired
}
