package engine_test

import (
	"context"
	"encoding/json"
	"sync"
	"testing"

	"github.com/develoFavour/relay/internal/domain"
	"github.com/develoFavour/relay/internal/engine"
	"github.com/google/uuid"
)

func TestStartIdempotentReturnsSameExecution(t *testing.T) {
	t.Parallel()

	eng, _ := newTestEngine(t)
	ctx := context.Background()
	req := engine.StartRequest{
		Workflow:       testWorkflowName,
		Version:        1,
		Input:          json.RawMessage(`{}`),
		IdempotencyKey: "start-once",
	}

	first, created, err := eng.StartIdempotent(ctx, req)
	if err != nil {
		t.Fatalf("first start: %v", err)
	}
	if !created || first.ID == uuid.Nil {
		t.Fatalf("first start = %+v, created=%v; want a new execution", first, created)
	}

	retry, created, err := eng.StartIdempotent(ctx, req)
	if err != nil {
		t.Fatalf("retry start: %v", err)
	}
	if created {
		t.Fatal("retry reported a new execution, want existing")
	}
	if retry.ID != first.ID {
		t.Fatalf("retry ID = %s, want %s", retry.ID, first.ID)
	}

	req.IdempotencyKey = "start-other"
	other, created, err := eng.StartIdempotent(ctx, req)
	if err != nil {
		t.Fatalf("start with another key: %v", err)
	}
	if !created || other.ID == first.ID {
		t.Fatalf("different key = %+v, created=%v; want a distinct new execution", other, created)
	}
}

func TestStartIdempotentConcurrent(t *testing.T) {
	t.Parallel()

	eng, _ := newTestEngine(t)
	ctx := context.Background()
	const workers = 16

	type result struct {
		exec    domain.Execution
		created bool
		err     error
	}
	start := make(chan struct{})
	results := make(chan result, workers)
	var wg sync.WaitGroup
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			exec, created, err := eng.StartIdempotent(ctx, engine.StartRequest{
				Workflow:       testWorkflowName,
				Version:        1,
				Input:          json.RawMessage(`{}`),
				IdempotencyKey: "concurrent-start",
			})
			results <- result{exec: exec, created: created, err: err}
		}()
	}
	close(start)
	wg.Wait()
	close(results)

	var firstID uuid.UUID
	createdCount := 0
	for res := range results {
		if res.err != nil {
			t.Fatalf("concurrent start: %v", res.err)
		}
		if res.created {
			createdCount++
		}
		if firstID == uuid.Nil {
			firstID = res.exec.ID
		} else if res.exec.ID != firstID {
			t.Fatalf("concurrent start returned ID %s, want %s", res.exec.ID, firstID)
		}
	}
	if createdCount != 1 {
		t.Fatalf("created count = %d, want 1", createdCount)
	}
}
