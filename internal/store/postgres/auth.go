package postgres

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/develoFavour/relay/internal/domain"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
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
