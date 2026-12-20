// Package auth implements password login and revocable sessions.
// It owns no transport: the API and the dashboard both use its Service.
package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/develoFavour/relay/internal/domain"
	"github.com/google/uuid"
)

// Sentinel errors returned to callers.
var (
	// ErrInvalidCredentials means the email or password was wrong.
	ErrInvalidCredentials = errors.New("invalid credentials")
	// ErrTooManyAttempts means the login limiter is tripped.
	ErrTooManyAttempts = errors.New("too many login attempts")
	// ErrInvalidSession means the token is unknown, expired or revoked.
	ErrInvalidSession = errors.New("invalid session")
)

// Signup password bounds. Passwords are not trimmed; spaces are allowed.
const (
	MinPasswordLength = 8
	MaxPasswordLength = 256
	maxEmailLength    = 254
)

// Store is the persistence the auth service needs. postgres.Store and
// memory.Store implement it; the engine's store.Store stays focused.
type Store interface {
	CreateUser(ctx context.Context, user domain.User) error
	GetUserByEmail(ctx context.Context, email string) (domain.User, error)
	GetUserByID(ctx context.Context, id uuid.UUID) (domain.User, error)
	CreateSession(ctx context.Context, session domain.Session) error
	GetSessionByTokenHash(ctx context.Context, tokenHash string) (domain.Session, error)
	TouchSession(ctx context.Context, id uuid.UUID, expiresAt, lastSeenAt time.Time) error
	DeleteSession(ctx context.Context, id uuid.UUID) error
	DeleteExpiredSessions(ctx context.Context, before time.Time) (int64, error)
	CreateAPIKey(ctx context.Context, key domain.APIKey) error
	GetAPIKeyByHash(ctx context.Context, keyHash string) (domain.APIKey, error)
	ListAPIKeysByUser(ctx context.Context, userID uuid.UUID) ([]domain.APIKey, error)
	TouchAPIKey(ctx context.Context, id uuid.UUID, usedAt time.Time) error
	DeleteAPIKey(ctx context.Context, id, userID uuid.UUID) error
	DeleteExpiredAPIKeys(ctx context.Context, before time.Time) (int64, error)
}

// Config tunes session lifetimes. Zero values get defaults.
type Config struct {
	// SessionTTL is the sliding idle lifetime, renewed on use.
	SessionTTL time.Duration
	// AbsoluteTTL caps a session's total life regardless of activity.
	AbsoluteTTL time.Duration
	// Now is injectable for tests.
	Now func() time.Time
}

const (
	defaultSessionTTL  = 24 * time.Hour
	defaultAbsoluteTTL = 30 * 24 * time.Hour
	maxUserAgentLen    = 255
)

// Service implements login, session validation and logout.
type Service struct {
	store   Store
	cfg     Config
	limiter *limiter
}

// New builds a Service.
func New(st Store, cfg Config) *Service {
	if cfg.SessionTTL <= 0 {
		cfg.SessionTTL = defaultSessionTTL
	}
	if cfg.AbsoluteTTL <= 0 {
		cfg.AbsoluteTTL = defaultAbsoluteTTL
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	return &Service{store: st, cfg: cfg, limiter: newLimiter(cfg.Now)}
}

// LoginResult is everything a successful login yields.
type LoginResult struct {
	Token   string
	Session domain.Session
	User    domain.User
}

// CreateUser hashes the password and stores a new user.
func (s *Service) CreateUser(ctx context.Context, email, password string) (domain.User, error) {
	if password == "" {
		return domain.User{}, fmt.Errorf("create user: password is required")
	}
	hash, err := HashPassword(password)
	if err != nil {
		return domain.User{}, err
	}
	user := domain.User{
		ID:           uuid.New(),
		Email:        normalizeEmail(email),
		PasswordHash: hash,
		CreatedAt:    s.cfg.Now().UTC(),
	}
	if err := s.store.CreateUser(ctx, user); err != nil {
		return domain.User{}, err
	}
	return user, nil
}

// EnsureUser creates the user unless the email already exists. It makes
// boot idempotent for the configured admin account.
func (s *Service) EnsureUser(ctx context.Context, email, password string) (domain.User, error) {
	existing, err := s.store.GetUserByEmail(ctx, normalizeEmail(email))
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return domain.User{}, err
	}
	return s.CreateUser(ctx, email, password)
}

// Login verifies credentials and starts a session. The returned token is
// the only copy: the store keeps its hash.
func (s *Service) Login(ctx context.Context, email, password, userAgent string) (LoginResult, error) {
	email = normalizeEmail(email)
	key := "login:" + email
	if !s.limiter.allow(key) {
		return LoginResult{}, ErrTooManyAttempts
	}

	user, err := s.store.GetUserByEmail(ctx, email)
	if errors.Is(err, domain.ErrNotFound) {
		// Spend the same hashing time as a real check to avoid leaking
		// which emails exist.
		_, _ = VerifyPassword(password, dummyHash)
		s.limiter.fail(key)
		return LoginResult{}, ErrInvalidCredentials
	}
	if err != nil {
		return LoginResult{}, err
	}

	ok, err := VerifyPassword(password, user.PasswordHash)
	if err != nil {
		return LoginResult{}, fmt.Errorf("verify password: %w", err)
	}
	if !ok {
		s.limiter.fail(key)
		return LoginResult{}, ErrInvalidCredentials
	}
	s.limiter.reset(key)
	return s.startSession(ctx, user, userAgent)
}

// Signup validates new credentials, creates the account, and starts a
// session. It is rate-limited per normalized email with the same rolling
// window as login, limiting invalid input, duplicate registrations and
// repeated attempts.
func (s *Service) Signup(ctx context.Context, email, password, userAgent string) (LoginResult, error) {
	normalized := normalizeEmail(email)
	key := "signup:" + normalized
	if !s.limiter.allow(key) {
		return LoginResult{}, ErrTooManyAttempts
	}
	if err := ValidateSignup(normalized, password); err != nil {
		s.limiter.fail(key)
		return LoginResult{}, err
	}

	user, err := s.CreateUser(ctx, normalized, password)
	if err != nil {
		if errors.Is(err, domain.ErrDuplicate) || errors.Is(err, domain.ErrInvalid) {
			s.limiter.fail(key)
		}
		return LoginResult{}, err
	}
	s.limiter.reset(key)
	return s.startSession(ctx, user, userAgent)
}

// startSession mints a token and stores only its hash.
func (s *Service) startSession(ctx context.Context, user domain.User, userAgent string) (LoginResult, error) {
	token, err := NewSessionToken()
	if err != nil {
		return LoginResult{}, err
	}
	now := s.cfg.Now().UTC()
	session := domain.Session{
		ID:                uuid.New(),
		UserID:            user.ID,
		TokenHash:         HashToken(token),
		UserAgent:         truncate(userAgent, maxUserAgentLen),
		CreatedAt:         now,
		LastSeenAt:        now,
		ExpiresAt:         now.Add(s.cfg.SessionTTL),
		AbsoluteExpiresAt: now.Add(s.cfg.AbsoluteTTL),
	}
	if err := s.store.CreateSession(ctx, session); err != nil {
		return LoginResult{}, err
	}
	return LoginResult{Token: token, Session: session, User: user}, nil
}

// Authenticate resolves a session token and renews it when half of the
// sliding lifetime has elapsed (bounded by the absolute expiry).
func (s *Service) Authenticate(ctx context.Context, token string) (domain.Session, error) {
	if token == "" {
		return domain.Session{}, ErrInvalidSession
	}
	session, err := s.store.GetSessionByTokenHash(ctx, HashToken(token))
	if errors.Is(err, domain.ErrNotFound) {
		return domain.Session{}, ErrInvalidSession
	}
	if err != nil {
		return domain.Session{}, err
	}

	now := s.cfg.Now().UTC()
	if now.After(session.ExpiresAt) || now.After(session.AbsoluteExpiresAt) {
		_ = s.store.DeleteSession(ctx, session.ID)
		return domain.Session{}, ErrInvalidSession
	}

	if session.ExpiresAt.Sub(now) < s.cfg.SessionTTL/2 {
		next := now.Add(s.cfg.SessionTTL)
		if next.After(session.AbsoluteExpiresAt) {
			next = session.AbsoluteExpiresAt
		}
		if err := s.store.TouchSession(ctx, session.ID, next, now); err != nil {
			return domain.Session{}, err
		}
		session.ExpiresAt = next
		session.LastSeenAt = now
	}
	return session, nil
}

// Logout revokes the session behind token. Unknown tokens are a no-op.
func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	session, err := s.store.GetSessionByTokenHash(ctx, HashToken(token))
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	return s.store.DeleteSession(ctx, session.ID)
}

// UserByID loads the user behind a session.
func (s *Service) UserByID(ctx context.Context, id uuid.UUID) (domain.User, error) {
	return s.store.GetUserByID(ctx, id)
}

// PurgeExpired deletes sessions and API keys that can no longer be used.
func (s *Service) PurgeExpired(ctx context.Context) (int64, error) {
	now := s.cfg.Now().UTC()
	sessions, err := s.store.DeleteExpiredSessions(ctx, now)
	if err != nil {
		return 0, err
	}
	keys, err := s.store.DeleteExpiredAPIKeys(ctx, now)
	if err != nil {
		return sessions, err
	}
	return sessions + keys, nil
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}

// dummyHash is verified against on unknown emails so timing is uniform.
// It hashes "relay-dummy-password" with the current parameters.
var dummyHash = func() string {
	hash, err := HashPassword("relay-dummy-password")
	if err != nil {
		panic("auth: cannot build dummy hash: " + err.Error())
	}
	return hash
}()

// limiter is a fixed-window login attempt counter keyed by email.
type limiter struct {
	mu       sync.Mutex
	now      func() time.Time
	attempts map[string][]time.Time
}

const (
	limiterMax    = 5
	limiterWindow = 15 * time.Minute
)

func newLimiter(now func() time.Time) *limiter {
	return &limiter{now: now, attempts: make(map[string][]time.Time)}
}

func (l *limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.recent(key)) < limiterMax
}

func (l *limiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.attempts[key] = append(l.recent(key), l.now())
}

func (l *limiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.attempts, key)
}

// recent drops attempts outside the window. Callers hold the lock.
func (l *limiter) recent(key string) []time.Time {
	cutoff := l.now().Add(-limiterWindow)
	kept := l.attempts[key][:0]
	for _, at := range l.attempts[key] {
		if at.After(cutoff) {
			kept = append(kept, at)
		}
	}
	if len(kept) == 0 {
		delete(l.attempts, key)
	} else {
		l.attempts[key] = kept
	}
	return kept
}
