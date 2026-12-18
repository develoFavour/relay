package auth

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/develoFavour/relay/internal/domain"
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

func TestSignupValidatesInput(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC()
	svc := newTestService(t, &now)
	ctx := context.Background()

	valid := []struct{ email, password string }{
		{"new.user@example.com", "correct horse"},
		{"USER+tag@sub.example.co.uk", "12345678"},
	}
	for _, tc := range valid {
		if err := ValidateSignup(tc.email, tc.password); err != nil {
			t.Errorf("ValidateSignup(%q, %q) = %v, want nil", tc.email, tc.password, err)
		}
	}

	invalid := []struct{ name, email, password string }{
		{"empty email", "", "correct horse"},
		{"no at", "plainaddress", "correct horse"},
		{"missing local", "@example.com", "correct horse"},
		{"missing host dot", "user@localhost", "correct horse"},
		{"display name", "Relay <user@example.com>", "correct horse"},
		{"space in email", "us er@example.com", "correct horse"},
		{"double dot host", "user@example..com", "correct horse"},
		{"short password", "user@example.com", "1234567"},
		{"long password", "user@example.com", string(make([]byte, MaxPasswordLength+1))},
	}
	for _, tc := range invalid {
		t.Run(tc.name, func(t *testing.T) {
			if err := ValidateSignup(tc.email, tc.password); !errors.Is(err, domain.ErrInvalid) {
				t.Fatalf("ValidateSignup error = %v, want domain.ErrInvalid", err)
			}
		})
	}

	if _, err := svc.Signup(ctx, "bad-email", "correct horse", ""); !errors.Is(err, domain.ErrInvalid) {
		t.Fatalf("Signup bad email error = %v, want ErrInvalid", err)
	}
}

func TestSignupCreatesSessionAndRejectsDuplicate(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	svc := newTestService(t, &now)
	ctx := context.Background()

	result, err := svc.Signup(ctx, "Reviewer@Example.com", "correct horse", "browser")
	if err != nil {
		t.Fatalf("Signup: %v", err)
	}
	if result.User.Email != "reviewer@example.com" {
		t.Fatalf("user email = %q, want normalized", result.User.Email)
	}
	if result.Token == "" {
		t.Fatal("empty signup session token")
	}
	session, err := svc.Authenticate(ctx, result.Token)
	if err != nil {
		t.Fatalf("Authenticate signup session: %v", err)
	}
	if session.UserID != result.User.ID {
		t.Fatalf("session user = %s, want %s", session.UserID, result.User.ID)
	}

	if _, err := svc.Signup(ctx, "reviewer@example.com", "another password", ""); !errors.Is(err, domain.ErrDuplicate) {
		t.Fatalf("duplicate Signup error = %v, want ErrDuplicate", err)
	}
}

func TestSignupRateLimited(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	svc := newTestService(t, &now)
	ctx := context.Background()

	for range limiterMax {
		if _, err := svc.Signup(ctx, "limited@example.com", "short", ""); !errors.Is(err, domain.ErrInvalid) {
			t.Fatalf("invalid signup error = %v, want ErrInvalid", err)
		}
	}
	if _, err := svc.Signup(ctx, "limited@example.com", "correct horse", ""); !errors.Is(err, ErrTooManyAttempts) {
		t.Fatalf("limited signup error = %v, want ErrTooManyAttempts", err)
	}

	now = now.Add(limiterWindow + time.Second)
	if _, err := svc.Signup(ctx, "limited@example.com", "correct horse", ""); err != nil {
		t.Fatalf("signup after window: %v", err)
	}
}
