package domain

import (
	"time"

	"github.com/google/uuid"
)

// User is a dashboard account. Passwords are stored as argon2id PHC hashes.
type User struct {
	ID           uuid.UUID
	Email        string
	PasswordHash string
	CreatedAt    time.Time
}

// Session is a revocable login. Only the hash of the bearer token is stored.
type Session struct {
	ID                uuid.UUID
	UserID            uuid.UUID
	TokenHash         string
	UserAgent         string
	CreatedAt         time.Time
	LastSeenAt        time.Time
	ExpiresAt         time.Time
	AbsoluteExpiresAt time.Time
}

// APIKey is a per-account machine credential. Only the SHA-256 hash of the
// bearer token is stored; Prefix is a safe display fragment for the dashboard.
type APIKey struct {
	ID         uuid.UUID
	UserID     uuid.UUID
	Name       string
	Prefix     string
	KeyHash    string
	CreatedAt  time.Time
	ExpiresAt  time.Time
	LastUsedAt *time.Time
}
