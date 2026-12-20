// Package memory is an in-process Store used by tests. It mirrors the
// Postgres adapter's semantics, including the optimistic sequence check.
package memory

import (
	"context"
	"sort"
	"sync"
	"time"

	"github.com/develoFavour/relay/internal/domain"
	"github.com/develoFavour/relay/internal/store"
	"github.com/google/uuid"
)

// Store is a concurrency-safe in-memory implementation of store.Store.
type Store struct {
	mu              sync.Mutex
	executions      map[uuid.UUID]domain.Execution
	events          map[uuid.UUID][]domain.Event
	tasks           map[uuid.UUID]domain.Task
	activityResults map[string]struct{}
	users           map[uuid.UUID]domain.User
	sessions        map[uuid.UUID]domain.Session
	apiKeys         map[uuid.UUID]domain.APIKey
}

// New returns an empty store.
func New() *Store {
	return &Store{
		executions:      make(map[uuid.UUID]domain.Execution),
		events:          make(map[uuid.UUID][]domain.Event),
		tasks:           make(map[uuid.UUID]domain.Task),
		activityResults: make(map[string]struct{}),
		users:           make(map[uuid.UUID]domain.User),
		sessions:        make(map[uuid.UUID]domain.Session),
		apiKeys:         make(map[uuid.UUID]domain.APIKey),
	}
}

var _ store.Store = (*Store)(nil)

func (s *Store) CreateExecution(_ context.Context, exec domain.Execution, events []domain.Event, tasks []domain.Task) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, exists := s.executions[exec.ID]; exists {
		return domain.ErrDuplicate
	}
	if exec.IdempotencyKey != "" {
		for _, existing := range s.executions {
			if existing.OwnerID == exec.OwnerID && existing.IdempotencyKey == exec.IdempotencyKey {
				return domain.ErrDuplicate
			}
		}
	}
	exec.CurrentSeq = int64(len(events))
	s.executions[exec.ID] = cloneExecution(exec)
	for i, e := range events {
		e.Seq = int64(i + 1)
		s.events[exec.ID] = append(s.events[exec.ID], cloneEvent(e))
	}
	for _, t := range tasks {
		s.tasks[t.ID] = cloneTask(t)
	}
	return nil
}

func (s *Store) GetExecution(_ context.Context, id uuid.UUID) (domain.Execution, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	exec, ok := s.executions[id]
	if !ok {
		return domain.Execution{}, domain.ErrNotFound
	}
	return cloneExecution(exec), nil
}

func (s *Store) GetExecutionByIdempotencyKey(_ context.Context, key string, ownerID uuid.UUID) (domain.Execution, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, exec := range s.executions {
		if exec.IdempotencyKey == key && exec.OwnerID == ownerID {
			return cloneExecution(exec), nil
		}
	}
	return domain.Execution{}, domain.ErrNotFound
}

func (s *Store) ListExecutions(_ context.Context, q store.ListExecutionsQuery) ([]domain.Execution, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	limit := q.Limit
	if limit <= 0 || limit > 201 {
		limit = 50
	}
	hasCursor := !q.CursorCreatedAt.IsZero() && q.CursorID != uuid.Nil
	out := make([]domain.Execution, 0, len(s.executions))
	for _, exec := range s.executions {
		if q.OwnerID != nil && exec.OwnerID != *q.OwnerID {
			continue
		}
		if q.Status != "" && exec.Status != q.Status {
			continue
		}
		if hasCursor {
			if exec.CreatedAt.After(q.CursorCreatedAt) {
				continue
			}
			if exec.CreatedAt.Equal(q.CursorCreatedAt) && exec.ID.String() >= q.CursorID.String() {
				continue
			}
		}
		out = append(out, cloneExecution(exec))
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].CreatedAt.Equal(out[j].CreatedAt) {
			return out[i].CreatedAt.After(out[j].CreatedAt)
		}
		return out[i].ID.String() > out[j].ID.String()
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (s *Store) LoadEvents(_ context.Context, id uuid.UUID) ([]domain.Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	events := make([]domain.Event, len(s.events[id]))
	for i, e := range s.events[id] {
		events[i] = cloneEvent(e)
	}
	return events, nil
}

func (s *Store) EventsAfter(_ context.Context, id uuid.UUID, afterSeq int64, limit int) ([]domain.Event, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if limit <= 0 || limit > 1000 {
		limit = 500
	}
	var events []domain.Event
	for _, e := range s.events[id] {
		if e.Seq <= afterSeq {
			continue
		}
		if len(events) == limit {
			break
		}
		events = append(events, cloneEvent(e))
	}
	return events, nil
}

func (s *Store) AppendEvents(_ context.Context, req store.AppendRequest) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	exec, ok := s.executions[req.ExecutionID]
	if !ok {
		return 0, domain.ErrNotFound
	}
	if exec.CurrentSeq != req.ExpectedSeq {
		return 0, domain.ErrConcurrentUpdate
	}
	if req.DedupKey != "" {
		if _, exists := s.activityResults[req.DedupKey]; exists {
			return 0, domain.ErrDuplicate
		}
		s.activityResults[req.DedupKey] = struct{}{}
	}

	seq := exec.CurrentSeq
	for _, e := range req.Events {
		seq++
		e.Seq = seq
		s.events[req.ExecutionID] = append(s.events[req.ExecutionID], cloneEvent(e))
	}
	exec.CurrentSeq = seq
	if p := req.Projection; p != nil {
		exec.Status = p.Status
		if len(p.Output) > 0 {
			exec.Output = append([]byte(nil), p.Output...)
		}
		if p.Error != "" {
			exec.Error = p.Error
		}
	}
	exec.UpdatedAt = time.Now()
	s.executions[req.ExecutionID] = exec
	for _, t := range req.Tasks {
		s.tasks[t.ID] = cloneTask(t)
	}
	return seq, nil
}

func (s *Store) ClaimTask(_ context.Context, kind domain.TaskKind, workerID string, lease time.Duration) (*domain.Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := time.Now()
	var best *domain.Task
	for id, t := range s.tasks {
		if t.Kind != kind || t.Status != domain.TaskPending || t.VisibleAt.After(now) {
			continue
		}
		if best == nil || t.VisibleAt.Before(best.VisibleAt) ||
			(t.VisibleAt.Equal(best.VisibleAt) && id.String() < best.ID.String()) {
			candidate := t
			best = &candidate
		}
	}
	if best == nil {
		return nil, nil
	}
	best.Status = domain.TaskLeased
	best.LockedBy = workerID
	best.LockedUntil = now.Add(lease)
	best.Attempt++
	s.tasks[best.ID] = *best
	return best, nil
}

func (s *Store) ExtendLease(_ context.Context, id uuid.UUID, workerID string, lease time.Duration) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	t, ok := s.tasks[id]
	if !ok || t.Status != domain.TaskLeased || t.LockedBy != workerID {
		return false, nil
	}
	t.LockedUntil = time.Now().Add(lease)
	s.tasks[id] = t
	return true, nil
}

func (s *Store) CompleteTask(_ context.Context, id uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	t, ok := s.tasks[id]
	if !ok {
		return domain.ErrNotFound
	}
	t.Status = domain.TaskDone
	s.tasks[id] = t
	return nil
}

func (s *Store) ReleaseTask(_ context.Context, id uuid.UUID, retryAfter time.Duration, final bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	t, ok := s.tasks[id]
	if !ok {
		return domain.ErrNotFound
	}
	if final {
		t.Status = domain.TaskFailed
	} else {
		t.Status = domain.TaskPending
	}
	t.VisibleAt = time.Now().Add(retryAfter)
	t.LockedBy = ""
	t.LockedUntil = time.Time{}
	s.tasks[id] = t
	return nil
}

func (s *Store) RequeueExpired(_ context.Context) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var n int64
	now := time.Now()
	for id, t := range s.tasks {
		if t.Status == domain.TaskLeased && t.LockedUntil.Before(now) {
			t.Status = domain.TaskPending
			t.LockedBy = ""
			t.LockedUntil = time.Time{}
			t.VisibleAt = now
			s.tasks[id] = t
			n++
		}
	}
	return n, nil
}

func (s *Store) PurgeFinishedTasks(_ context.Context, before time.Time) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var n int64
	for id, t := range s.tasks {
		if (t.Status == domain.TaskDone || t.Status == domain.TaskFailed) && t.CreatedAt.Before(before) {
			delete(s.tasks, id)
			n++
		}
	}
	return n, nil
}

func (s *Store) Ping(context.Context) error { return nil }

// --- auth -------------------------------------------------------------

func (s *Store) CreateUser(_ context.Context, user domain.User) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, existing := range s.users {
		if existing.Email == user.Email {
			return domain.ErrDuplicate
		}
	}
	s.users[user.ID] = user
	return nil
}

func (s *Store) GetUserByEmail(_ context.Context, email string) (domain.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, user := range s.users {
		if user.Email == email {
			return user, nil
		}
	}
	return domain.User{}, domain.ErrNotFound
}

func (s *Store) GetUserByID(_ context.Context, id uuid.UUID) (domain.User, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	user, ok := s.users[id]
	if !ok {
		return domain.User{}, domain.ErrNotFound
	}
	return user, nil
}

func (s *Store) CreateSession(_ context.Context, session domain.Session) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, existing := range s.sessions {
		if existing.TokenHash == session.TokenHash {
			return domain.ErrDuplicate
		}
	}
	s.sessions[session.ID] = session
	return nil
}

func (s *Store) GetSessionByTokenHash(_ context.Context, tokenHash string) (domain.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, session := range s.sessions {
		if session.TokenHash == tokenHash {
			return session, nil
		}
	}
	return domain.Session{}, domain.ErrNotFound
}

func (s *Store) TouchSession(_ context.Context, id uuid.UUID, expiresAt, lastSeenAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	session, ok := s.sessions[id]
	if !ok {
		return domain.ErrNotFound
	}
	session.ExpiresAt = expiresAt
	session.LastSeenAt = lastSeenAt
	s.sessions[id] = session
	return nil
}

func (s *Store) DeleteSession(_ context.Context, id uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.sessions, id)
	return nil
}

func (s *Store) DeleteExpiredSessions(_ context.Context, before time.Time) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var n int64
	for id, session := range s.sessions {
		if session.ExpiresAt.Before(before) || session.AbsoluteExpiresAt.Before(before) {
			delete(s.sessions, id)
			n++
		}
	}
	return n, nil
}

func (s *Store) CreateAPIKey(_ context.Context, key domain.APIKey) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, existing := range s.apiKeys {
		if existing.KeyHash == key.KeyHash {
			return domain.ErrDuplicate
		}
	}
	s.apiKeys[key.ID] = cloneAPIKey(key)
	return nil
}

func (s *Store) GetAPIKeyByHash(_ context.Context, keyHash string) (domain.APIKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	for _, key := range s.apiKeys {
		if key.KeyHash == keyHash {
			return cloneAPIKey(key), nil
		}
	}
	return domain.APIKey{}, domain.ErrNotFound
}

func (s *Store) ListAPIKeysByUser(_ context.Context, userID uuid.UUID) ([]domain.APIKey, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	keys := make([]domain.APIKey, 0)
	for _, key := range s.apiKeys {
		if key.UserID == userID {
			keys = append(keys, cloneAPIKey(key))
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if !keys[i].CreatedAt.Equal(keys[j].CreatedAt) {
			return keys[i].CreatedAt.After(keys[j].CreatedAt)
		}
		return keys[i].ID.String() > keys[j].ID.String()
	})
	return keys, nil
}

func (s *Store) TouchAPIKey(_ context.Context, id uuid.UUID, usedAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, ok := s.apiKeys[id]
	if !ok {
		return domain.ErrNotFound
	}
	used := usedAt
	key.LastUsedAt = &used
	s.apiKeys[id] = key
	return nil
}

func (s *Store) DeleteAPIKey(_ context.Context, id, userID uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	key, ok := s.apiKeys[id]
	if !ok || key.UserID != userID {
		return domain.ErrNotFound
	}
	delete(s.apiKeys, id)
	return nil
}

func (s *Store) DeleteExpiredAPIKeys(_ context.Context, before time.Time) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	var n int64
	for id, key := range s.apiKeys {
		if key.ExpiresAt.Before(before) {
			delete(s.apiKeys, id)
			n++
		}
	}
	return n, nil
}

func (s *Store) Stats(_ context.Context, ownerID *uuid.UUID) (domain.Stats, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	stats := domain.Stats{
		ExecutionsByStatus: make(map[string]int64),
		PendingTasksByKind: make(map[string]int64),
	}
	for _, exec := range s.executions {
		if ownerID != nil && exec.OwnerID != *ownerID {
			continue
		}
		stats.ExecutionsByStatus[string(exec.Status)]++
	}
	for _, task := range s.tasks {
		if ownerID != nil {
			exec, ok := s.executions[task.ExecutionID]
			if !ok || exec.OwnerID != *ownerID {
				continue
			}
		}
		switch task.Status {
		case domain.TaskPending:
			stats.PendingTasksByKind[string(task.Kind)]++
		case domain.TaskLeased:
			stats.LeasedTasks++
		}
	}
	return stats, nil
}

func cloneExecution(e domain.Execution) domain.Execution {
	e.Input = append([]byte(nil), e.Input...)
	e.Output = append([]byte(nil), e.Output...)
	return e
}

func cloneEvent(e domain.Event) domain.Event {
	e.Payload = append([]byte(nil), e.Payload...)
	return e
}

func cloneAPIKey(k domain.APIKey) domain.APIKey {
	if k.LastUsedAt != nil {
		used := *k.LastUsedAt
		k.LastUsedAt = &used
	}
	return k
}

func cloneTask(t domain.Task) domain.Task {
	t.Payload = append([]byte(nil), t.Payload...)
	return t
}
