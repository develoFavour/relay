package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/develoFavour/relay/internal/store/memory"
)

// newTestService builds a service over the in-memory store with a
// controllable clock.
func newTestService(t *testing.T, now *time.Time) *Service {
	t.Helper()
	svc := New(memory.New(), Config{
		SessionTTL:  time.Hour,
		AbsoluteTTL: 24 * time.Hour,
		Now:         func() time.Time { return *now },
	})
	return svc
}

func TestLoginAuthenticateLogout(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	svc := newTestService(t, &now)
	ctx := context.Background()

	user, err := svc.CreateUser(ctx, "Admin@Relay.local", "secret")
	if err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	if user.Email != "admin@relay.local" {
		t.Fatalf("email = %q, want normalized", user.Email)
	}

	result, err := svc.Login(ctx, "admin@relay.local", "secret", "test-agent")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}
	if result.Token == "" {
		t.Fatal("empty session token")
	}

	session, err := svc.Authenticate(ctx, result.Token)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if session.UserID != user.ID {
		t.Fatalf("session user = %s, want %s", session.UserID, user.ID)
	}

	if err := svc.Logout(ctx, result.Token); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if _, err := svc.Authenticate(ctx, result.Token); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("revoked session error = %v, want ErrInvalidSession", err)
	}
}

func TestLoginRejectsBadCredentials(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC()
	svc := newTestService(t, &now)
	ctx := context.Background()
	if _, err := svc.CreateUser(ctx, "a@b.c", "secret"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	if _, err := svc.Login(ctx, "a@b.c", "wrong", ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password error = %v", err)
	}
	if _, err := svc.Login(ctx, "nobody@b.c", "secret", ""); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("unknown user error = %v", err)
	}
}

func TestLoginRateLimit(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC()
	svc := newTestService(t, &now)
	ctx := context.Background()
	if _, err := svc.CreateUser(ctx, "a@b.c", "secret"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}

	for range limiterMax {
		if _, err := svc.Login(ctx, "a@b.c", "wrong", ""); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt error = %v", err)
		}
	}
	// Even the right password is refused while limited.
	if _, err := svc.Login(ctx, "a@b.c", "secret", ""); !errors.Is(err, ErrTooManyAttempts) {
		t.Fatalf("limited login error = %v", err)
	}

	// The window passes.
	now = now.Add(limiterWindow + time.Minute)
	if _, err := svc.Login(ctx, "a@b.c", "secret", ""); err != nil {
		t.Fatalf("login after window: %v", err)
	}
}

func TestSessionSlidesAndExpiresAbsolutely(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 10, 10, 0, 0, 0, time.UTC)
	svc := newTestService(t, &now)
	ctx := context.Background()
	if _, err := svc.CreateUser(ctx, "a@b.c", "secret"); err != nil {
		t.Fatalf("CreateUser: %v", err)
	}
	result, err := svc.Login(ctx, "a@b.c", "secret", "")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}

	// Past half the sliding TTL: the expiry is renewed.
	now = now.Add(40 * time.Minute)
	session, err := svc.Authenticate(ctx, result.Token)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}
	if want := now.Add(time.Hour); session.ExpiresAt.Before(want.Add(-time.Minute)) {
		t.Fatalf("expiry = %v, want about %v", session.ExpiresAt, want)
	}

	// Past the absolute lifetime: invalid even if recently used.
	now = now.Add(25 * time.Hour)
	if _, err := svc.Authenticate(ctx, result.Token); !errors.Is(err, ErrInvalidSession) {
		t.Fatalf("expired session error = %v, want ErrInvalidSession", err)
	}
}
