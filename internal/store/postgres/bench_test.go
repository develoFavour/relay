package postgres_test

import (
	"context"
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/develoFavour/relay/internal/domain"
	"github.com/develoFavour/relay/internal/store"
	"github.com/google/uuid"
)

func benchSignalPayload(b *testing.B) json.RawMessage {
	b.Helper()
	payload, err := domain.EncodePayload(domain.SignalReceived{
		Name: "bench", Payload: json.RawMessage(`{"n":1}`),
	})
	if err != nil {
		b.Fatalf("encode payload: %v", err)
	}
	return payload
}

// BenchmarkStoreAppendEvent measures one optimistic event append transaction
// (sequence guard + event insert) with no projection or task work.
func BenchmarkStoreAppendEvent(b *testing.B) {
	st := newTestStore(b)
	ctx := context.Background()
	exec, events := newExecution(b)
	if err := st.CreateExecution(ctx, exec, events, nil); err != nil {
		b.Fatalf("create execution: %v", err)
	}

	payload := benchSignalPayload(b)
	req := store.AppendRequest{
		ExecutionID: exec.ID,
		Events: []domain.Event{{
			ExecutionID: exec.ID, Type: domain.EventSignalReceived,
			Payload: payload, CreatedAt: time.Now(),
		}},
	}
	seq := int64(len(events))

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		req.ExpectedSeq = seq
		var err error
		seq, err = st.AppendEvents(ctx, req)
		if err != nil {
			b.Fatalf("append event: %v", err)
		}
	}
}

// BenchmarkStoreAppendEventWithProjection adds the cached-row projection
// update to the append transaction.
func BenchmarkStoreAppendEventWithProjection(b *testing.B) {
	st := newTestStore(b)
	ctx := context.Background()
	exec, events := newExecution(b)
	if err := st.CreateExecution(ctx, exec, events, nil); err != nil {
		b.Fatalf("create execution: %v", err)
	}

	payload := benchSignalPayload(b)
	req := store.AppendRequest{
		ExecutionID: exec.ID,
		Events: []domain.Event{{
			ExecutionID: exec.ID, Type: domain.EventSignalReceived,
			Payload: payload, CreatedAt: time.Now(),
		}},
		Projection: &store.ExecutionProjection{Status: domain.StatusRunning},
	}
	seq := int64(len(events))

	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		req.ExpectedSeq = seq
		var err error
		seq, err = st.AppendEvents(ctx, req)
		if err != nil {
			b.Fatalf("append event: %v", err)
		}
	}
}

// BenchmarkStoreLoadEvents measures reading a full history of a fixed size.
func BenchmarkStoreLoadEvents(b *testing.B) {
	sizes := []int{10, 100, 1000}
	for _, size := range sizes {
		b.Run("events="+strconv.Itoa(size), func(b *testing.B) {
			st := newTestStore(b)
			ctx := context.Background()
			now := time.Now().UTC()
			exec := domain.Execution{
				ID:              uuid.New(),
				WorkflowName:    "bench",
				WorkflowVersion: 1,
				Status:          domain.StatusPending,
				Input:           json.RawMessage(`{}`),
				CreatedAt:       now,
				UpdatedAt:       now,
			}
			payload := benchSignalPayload(b)
			history := make([]domain.Event, size)
			for i := range history {
				history[i] = domain.Event{
					ExecutionID: exec.ID, Seq: int64(i + 1),
					Type: domain.EventSignalReceived, Payload: payload, CreatedAt: now,
				}
			}
			if err := st.CreateExecution(ctx, exec, history, nil); err != nil {
				b.Fatalf("create execution with history: %v", err)
			}

			b.ReportAllocs()
			b.ResetTimer()
			for range b.N {
				got, err := st.LoadEvents(ctx, exec.ID)
				if err != nil {
					b.Fatalf("load events: %v", err)
				}
				if len(got) != size {
					b.Fatalf("loaded %d events, want %d", len(got), size)
				}
			}
		})
	}
}

// BenchmarkStoreTaskLifecycle measures enqueueing a task through the
// optimistic append transaction, claiming it with SKIP LOCKED, and marking it
// complete, all through the Store port.
func BenchmarkStoreTaskLifecycle(b *testing.B) {
	st := newTestStore(b)
	ctx := context.Background()
	now := time.Now().UTC()
	exec := domain.Execution{
		ID:              uuid.New(),
		WorkflowName:    "bench",
		WorkflowVersion: 1,
		Status:          domain.StatusPending,
		Input:           json.RawMessage(`{}`),
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	if err := st.CreateExecution(ctx, exec, nil, nil); err != nil {
		b.Fatalf("create execution: %v", err)
	}

	var seq int64
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		task := domain.Task{
			ID: uuid.New(), ExecutionID: exec.ID, Kind: domain.TaskActivity,
			Status: domain.TaskPending, MaxAttempts: 5, CreatedAt: now,
		}
		var err error
		seq, err = st.AppendEvents(ctx, store.AppendRequest{
			ExecutionID: exec.ID, ExpectedSeq: seq, Tasks: []domain.Task{task},
		})
		if err != nil {
			b.Fatalf("enqueue task: %v", err)
		}
		leased, err := st.ClaimTask(ctx, domain.TaskActivity, "bench-worker", time.Minute)
		if err != nil {
			b.Fatalf("claim task: %v", err)
		}
		if leased == nil || leased.ID != task.ID {
			b.Fatalf("claimed task = %+v, want %s", leased, task.ID)
		}
		if err := st.CompleteTask(ctx, leased.ID); err != nil {
			b.Fatalf("complete task: %v", err)
		}
	}
}
