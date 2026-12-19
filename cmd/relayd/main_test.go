package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/develoFavour/relay/internal/auth"
	"github.com/develoFavour/relay/internal/domain"
	"github.com/develoFavour/relay/internal/store/memory"
	"github.com/google/uuid"
)

func TestNewLogHandlerJSON(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	handler, err := newLogHandler(&buf, "json", slog.LevelInfo)
	if err != nil {
		t.Fatalf("newLogHandler json: %v", err)
	}
	log := slog.New(handler)
	log.Debug("filtered out")
	log.Info("request", "request_id", "req-1", "status", 200)

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("JSON log lines = %d, want 1 (body %q)", len(lines), buf.String())
	}
	var entry map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &entry); err != nil {
		t.Fatalf("log line is not JSON: %v (line %q)", err, lines[0])
	}
	if entry["msg"] != "request" || entry["level"] != "INFO" {
		t.Fatalf("unexpected JSON log fields: %+v", entry)
	}
	if entry["request_id"] != "req-1" || entry["status"] != float64(200) {
		t.Fatalf("JSON log attrs = %+v, want request_id and status", entry)
	}
	if _, ok := entry["time"]; !ok {
		t.Fatalf("JSON log missing time field: %+v", entry)
	}
}

func TestNewLogHandlerTextAndUnknown(t *testing.T) {
	t.Parallel()

	var buf bytes.Buffer
	handler, err := newLogHandler(&buf, "text", slog.LevelInfo)
	if err != nil {
		t.Fatalf("newLogHandler text: %v", err)
	}
	slog.New(handler).Info("request", "request_id", "req-2")
	if out := buf.String(); !strings.Contains(out, "msg=request") || !strings.Contains(out, "request_id=req-2") {
		t.Fatalf("text log output = %q, want key=value attrs", out)
	}

	buf.Reset()
	handler, err = newLogHandler(&buf, "", slog.LevelWarn)
	if err != nil {
		t.Fatalf("newLogHandler default: %v", err)
	}
	slog.New(handler).Info("hidden")
	if buf.Len() != 0 {
		t.Fatalf("info log passed warn level filter: %q", buf.String())
	}

	if _, err := newLogHandler(&buf, "xml", slog.LevelInfo); err == nil {
		t.Fatal("newLogHandler xml succeeded, want error")
	}
}

// countingAuthStore records how many purge passes ran so the test can wait
// for the initial sweep and then for the periodic tick deterministically.
type countingAuthStore struct {
	auth.Store
	purges atomic.Int32
}

func (s *countingAuthStore) DeleteExpiredSessions(ctx context.Context, before time.Time) (int64, error) {
	s.purges.Add(1)
	return s.Store.DeleteExpiredSessions(ctx, before)
}

func TestRunSessionHousekeepingPurgesPeriodically(t *testing.T) {
	t.Parallel()

	mem := memory.New()
	now := time.Now().UTC()
	ctx := context.Background()

	user := domain.User{ID: uuid.New(), Email: "housekeeping@test.local", PasswordHash: "hash", CreatedAt: now}
	if err := mem.CreateUser(ctx, user); err != nil {
		t.Fatalf("create user: %v", err)
	}
	active := domain.Session{
		ID: uuid.New(), UserID: user.ID, TokenHash: "active-hash", UserAgent: "test",
		CreatedAt: now, LastSeenAt: now,
		ExpiresAt: now.Add(time.Hour), AbsoluteExpiresAt: now.Add(24 * time.Hour),
	}
	if err := mem.CreateSession(ctx, active); err != nil {
		t.Fatalf("create active session: %v", err)
	}

	store := &countingAuthStore{Store: mem}
	svc := auth.New(store, auth.Config{
		SessionTTL:  time.Hour,
		AbsoluteTTL: 24 * time.Hour,
		Now:         func() time.Time { return now },
	})
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	runCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		runSessionHousekeeping(runCtx, svc, log, 5*time.Millisecond)
	}()
	defer func() {
		cancel()
		select {
		case <-done:
		case <-time.After(time.Second):
			t.Error("session housekeeping did not stop after cancel")
		}
	}()

	waitFor := func(what string, cond func() bool) {
		t.Helper()
		deadline := time.Now().Add(2 * time.Second)
		for !cond() {
			if time.Now().After(deadline) {
				t.Fatalf("timed out waiting for %s (purges=%d)", what, store.purges.Load())
			}
			time.Sleep(time.Millisecond)
		}
	}

	// Wait for the initial sweep, then insert an expired session. Only the
	// periodic tick can remove it.
	waitFor("initial purge", func() bool { return store.purges.Load() >= 1 })
	expired := domain.Session{
		ID: uuid.New(), UserID: user.ID, TokenHash: "expired-hash", UserAgent: "test",
		CreatedAt: now.Add(-2 * time.Hour), LastSeenAt: now.Add(-2 * time.Hour),
		ExpiresAt: now.Add(-time.Hour), AbsoluteExpiresAt: now.Add(time.Hour),
	}
	if err := mem.CreateSession(ctx, expired); err != nil {
		t.Fatalf("create expired session: %v", err)
	}
	waitFor("periodic purge", func() bool {
		_, err := mem.GetSessionByTokenHash(ctx, "expired-hash")
		return errors.Is(err, domain.ErrNotFound)
	})
	if _, err := mem.GetSessionByTokenHash(ctx, "active-hash"); err != nil {
		t.Fatalf("active session was purged: %v", err)
	}
}
