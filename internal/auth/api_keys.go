package auth

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/develoFavour/relay/internal/domain"
	"github.com/google/uuid"
)

const (
	// APIKeyTokenPrefix marks tokens issued by Relay for an account so the
	// bearer middleware can route them without trying every key format.
	APIKeyTokenPrefix = "relay_ak_"
	// DefaultAPIKeyExpiryDays is used when creation omits an expiry.
	DefaultAPIKeyExpiryDays = 90
	// MinAPIKeyExpiryDays and MaxAPIKeyExpiryDays bound account key lifetimes.
	MinAPIKeyExpiryDays = 1
	MaxAPIKeyExpiryDays = 3650
	// MaxAPIKeyNameLength bounds the human label stored for display.
	MaxAPIKeyNameLength = 64

	apiKeyDisplayChars = 8
)

// ErrInvalidAPIKey means an API key is unknown, expired or revoked.
var ErrInvalidAPIKey = errors.New("invalid API key")

// IsAPIKeyToken reports whether token uses the per-account API key format.
func IsAPIKeyToken(token string) bool {
	return strings.HasPrefix(token, APIKeyTokenPrefix)
}

// NewAPIKeyToken returns a new bearer token, its display prefix and stored
// hash. The plaintext token is returned once and never persisted.
func NewAPIKeyToken() (token, prefix, hash string, err error) {
	raw, err := NewSessionToken()
	if err != nil {
		return "", "", "", fmt.Errorf("generate API key: %w", err)
	}
	token = APIKeyTokenPrefix + raw
	prefix = token[:len(APIKeyTokenPrefix)+apiKeyDisplayChars]
	return token, prefix, HashToken(token), nil
}

// CreateAPIKey issues a key for userID. expiresInDays zero uses the default;
// out-of-range values and invalid names return domain.ErrInvalid.
func (s *Service) CreateAPIKey(ctx context.Context, userID uuid.UUID, name string, expiresInDays int) (domain.APIKey, string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return domain.APIKey{}, "", fmt.Errorf("%w: API key name is required", domain.ErrInvalid)
	}
	if len(name) > MaxAPIKeyNameLength {
		return domain.APIKey{}, "", fmt.Errorf("%w: API key name must be at most %d characters", domain.ErrInvalid, MaxAPIKeyNameLength)
	}
	if expiresInDays == 0 {
		expiresInDays = DefaultAPIKeyExpiryDays
	}
	if expiresInDays < MinAPIKeyExpiryDays || expiresInDays > MaxAPIKeyExpiryDays {
		return domain.APIKey{}, "", fmt.Errorf("%w: expiresInDays must be between %d and %d", domain.ErrInvalid, MinAPIKeyExpiryDays, MaxAPIKeyExpiryDays)
	}

	token, prefix, hash, err := NewAPIKeyToken()
	if err != nil {
		return domain.APIKey{}, "", err
	}
	now := s.cfg.Now().UTC()
	key := domain.APIKey{
		ID:        uuid.New(),
		UserID:    userID,
		Name:      name,
		Prefix:    prefix,
		KeyHash:   hash,
		CreatedAt: now,
		ExpiresAt: now.Add(time.Duration(expiresInDays) * 24 * time.Hour),
	}
	if err := s.store.CreateAPIKey(ctx, key); err != nil {
		return domain.APIKey{}, "", err
	}
	return key, token, nil
}

// ListAPIKeys returns one account's keys, newest first, without token hashes.
func (s *Service) ListAPIKeys(ctx context.Context, userID uuid.UUID) ([]domain.APIKey, error) {
	keys, err := s.store.ListAPIKeysByUser(ctx, userID)
	if err != nil {
		return nil, err
	}
	if keys == nil {
		keys = []domain.APIKey{}
	}
	return keys, nil
}

// RevokeAPIKey deletes a key owned by userID. Keys belonging to another
// account are reported as domain.ErrNotFound.
func (s *Service) RevokeAPIKey(ctx context.Context, userID, id uuid.UUID) error {
	return s.store.DeleteAPIKey(ctx, id, userID)
}

// AuthenticateAPIKey resolves a bearer token to an unexpired account key and
// records its last use. Unknown, expired and revoked tokens are indistinguishable.
func (s *Service) AuthenticateAPIKey(ctx context.Context, token string) (domain.APIKey, error) {
	if !IsAPIKeyToken(token) {
		return domain.APIKey{}, ErrInvalidAPIKey
	}
	key, err := s.store.GetAPIKeyByHash(ctx, HashToken(token))
	if errors.Is(err, domain.ErrNotFound) {
		return domain.APIKey{}, ErrInvalidAPIKey
	}
	if err != nil {
		return domain.APIKey{}, err
	}

	now := s.cfg.Now().UTC()
	if now.After(key.ExpiresAt) {
		return domain.APIKey{}, ErrInvalidAPIKey
	}
	if err := s.store.TouchAPIKey(ctx, key.ID, now); err != nil {
		if errors.Is(err, domain.ErrNotFound) {
			return domain.APIKey{}, ErrInvalidAPIKey
		}
		return domain.APIKey{}, err
	}
	key.LastUsedAt = &now
	return key, nil
}
