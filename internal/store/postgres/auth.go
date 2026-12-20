package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/develoFavour/relay/internal/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// CreateUser inserts a user. Duplicate emails return domain.ErrDuplicate.
func (s *Store) CreateUser(ctx context.Context, user domain.User) error {
	_, err := s.pool.Exec(ctx, `
		insert into users (id, email, password_hash, created_at)
		values ($1, $2, $3, $4)`,
		user.ID, user.Email, user.PasswordHash, user.CreatedAt)
	if isUniqueViolation(err) {
		return domain.ErrDuplicate
	}
	if err != nil {
		return fmt.Errorf("create user: %w", err)
	}
	return nil
}

// GetUserByEmail loads a user by its normalized email.
func (s *Store) GetUserByEmail(ctx context.Context, email string) (domain.User, error) {
	return scanUser(s.pool.QueryRow(ctx,
		`select id, email, password_hash, created_at from users where email = $1`, email))
}

// GetUserByID loads a user by ID.
func (s *Store) GetUserByID(ctx context.Context, id uuid.UUID) (domain.User, error) {
	return scanUser(s.pool.QueryRow(ctx,
		`select id, email, password_hash, created_at from users where id = $1`, id))
}

func scanUser(row pgx.Row) (domain.User, error) {
	var user domain.User
	if err := row.Scan(&user.ID, &user.Email, &user.PasswordHash, &user.CreatedAt); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return user, domain.ErrNotFound
		}
		return user, fmt.Errorf("get user: %w", err)
	}
	return user, nil
}

// CreateSession inserts a session (token hash only).
func (s *Store) CreateSession(ctx context.Context, session domain.Session) error {
	_, err := s.pool.Exec(ctx, `
		insert into sessions (id, user_id, token_hash, user_agent, created_at,
		                      last_seen_at, expires_at, absolute_expires_at)
		values ($1, $2, $3, $4, $5, $6, $7, $8)`,
		session.ID, session.UserID, session.TokenHash, session.UserAgent,
		session.CreatedAt, session.LastSeenAt, session.ExpiresAt, session.AbsoluteExpiresAt)
	if isUniqueViolation(err) {
		return domain.ErrDuplicate
	}
	if err != nil {
		return fmt.Errorf("create session: %w", err)
	}
	return nil
}

// GetSessionByTokenHash resolves a session by the hash of its token.
func (s *Store) GetSessionByTokenHash(ctx context.Context, tokenHash string) (domain.Session, error) {
	var session domain.Session
	err := s.pool.QueryRow(ctx, `
		select id, user_id, token_hash, user_agent, created_at,
		       last_seen_at, expires_at, absolute_expires_at
		from sessions where token_hash = $1`, tokenHash).
		Scan(&session.ID, &session.UserID, &session.TokenHash, &session.UserAgent,
			&session.CreatedAt, &session.LastSeenAt, &session.ExpiresAt, &session.AbsoluteExpiresAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return session, domain.ErrNotFound
	}
	if err != nil {
		return session, fmt.Errorf("get session: %w", err)
	}
	return session, nil
}

// TouchSession renews a session's sliding expiry.
func (s *Store) TouchSession(ctx context.Context, id uuid.UUID, expiresAt, lastSeenAt time.Time) error {
	if _, err := s.pool.Exec(ctx,
		`update sessions set expires_at = $2, last_seen_at = $3 where id = $1`,
		id, expiresAt, lastSeenAt); err != nil {
		return fmt.Errorf("touch session: %w", err)
	}
	return nil
}

// DeleteSession revokes one session.
func (s *Store) DeleteSession(ctx context.Context, id uuid.UUID) error {
	if _, err := s.pool.Exec(ctx, `delete from sessions where id = $1`, id); err != nil {
		return fmt.Errorf("delete session: %w", err)
	}
	return nil
}

// DeleteExpiredSessions removes sessions that cannot be used anymore.
func (s *Store) DeleteExpiredSessions(ctx context.Context, before time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx,
		`delete from sessions where absolute_expires_at < $1 or expires_at < $1`, before)
	if err != nil {
		return 0, fmt.Errorf("delete expired sessions: %w", err)
	}
	return tag.RowsAffected(), nil
}

// CreateAPIKey inserts a per-account machine credential.
func (s *Store) CreateAPIKey(ctx context.Context, key domain.APIKey) error {
	_, err := s.pool.Exec(ctx, `
		insert into api_keys (id, user_id, name, prefix, key_hash, created_at,
		                      expires_at, last_used_at)
		values ($1, $2, $3, $4, $5, $6, $7, $8)`,
		key.ID, key.UserID, key.Name, key.Prefix, key.KeyHash,
		key.CreatedAt, key.ExpiresAt, key.LastUsedAt)
	if isUniqueViolation(err) {
		return domain.ErrDuplicate
	}
	if err != nil {
		return fmt.Errorf("create api key: %w", err)
	}
	return nil
}

// GetAPIKeyByHash resolves an API key by the hash of its bearer token.
func (s *Store) GetAPIKeyByHash(ctx context.Context, keyHash string) (domain.APIKey, error) {
	return scanAPIKey(s.pool.QueryRow(ctx, `
		select id, user_id, name, prefix, key_hash, created_at, expires_at, last_used_at
		from api_keys where key_hash = $1`, keyHash))
}

// ListAPIKeysByUser returns one account's keys, newest first.
func (s *Store) ListAPIKeysByUser(ctx context.Context, userID uuid.UUID) ([]domain.APIKey, error) {
	rows, err := s.pool.Query(ctx, `
		select id, user_id, name, prefix, key_hash, created_at, expires_at, last_used_at
		from api_keys where user_id = $1
		order by created_at desc, id desc`, userID)
	if err != nil {
		return nil, fmt.Errorf("list api keys: %w", err)
	}
	defer rows.Close()

	keys := make([]domain.APIKey, 0)
	for rows.Next() {
		key, err := scanAPIKey(rows)
		if err != nil {
			return nil, err
		}
		keys = append(keys, key)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list api keys: %w", err)
	}
	return keys, nil
}

// TouchAPIKey records the last successful use of a key.
func (s *Store) TouchAPIKey(ctx context.Context, id uuid.UUID, usedAt time.Time) error {
	tag, err := s.pool.Exec(ctx, `update api_keys set last_used_at = $2 where id = $1`, id, usedAt)
	if err != nil {
		return fmt.Errorf("touch api key: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// DeleteAPIKey revokes a key only when it belongs to userID.
func (s *Store) DeleteAPIKey(ctx context.Context, id, userID uuid.UUID) error {
	tag, err := s.pool.Exec(ctx, `delete from api_keys where id = $1 and user_id = $2`, id, userID)
	if err != nil {
		return fmt.Errorf("delete api key: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// DeleteExpiredAPIKeys removes keys whose expiry has passed.
func (s *Store) DeleteExpiredAPIKeys(ctx context.Context, before time.Time) (int64, error) {
	tag, err := s.pool.Exec(ctx, `delete from api_keys where expires_at < $1`, before)
	if err != nil {
		return 0, fmt.Errorf("delete expired api keys: %w", err)
	}
	return tag.RowsAffected(), nil
}

type apiKeyScanner interface {
	Scan(dest ...any) error
}

func scanAPIKey(row apiKeyScanner) (domain.APIKey, error) {
	var (
		key      domain.APIKey
		lastUsed pgtype.Timestamptz
	)
	if err := row.Scan(&key.ID, &key.UserID, &key.Name, &key.Prefix, &key.KeyHash,
		&key.CreatedAt, &key.ExpiresAt, &lastUsed); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return key, domain.ErrNotFound
		}
		return key, fmt.Errorf("get api key: %w", err)
	}
	if lastUsed.Valid {
		used := lastUsed.Time
		key.LastUsedAt = &used
	}
	return key, nil
}
