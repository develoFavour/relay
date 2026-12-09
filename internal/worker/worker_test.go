package worker_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/develoFavour/relay/examples/hello"
	"github.com/develoFavour/relay/internal/domain"
	"github.com/develoFavour/relay/internal/engine"
	"github.com/develoFavour/relay/internal/store/memory"
	"github.com/develoFavour/relay/internal/worker"
)

// TestPoolCompletesWorkflow runs the real worker loops against the
// in-memory store and waits for the execution to finish.
func TestPoolCompletesWorkflow(t *testing.T) {
	t.Parallel()

	st := memory.New()
	reg := engine.NewRegistry()
	if err := hello.Register(reg); err != nil {
		t.Fatalf("register example: %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng := engine.New(st, reg, log, engine.Config{})

	pool := worker.New(st, eng, log, worker.Config{
		WorkerID:     "test-worker",
		Concurrency:  2,
		Lease:        5 * time.Second,
		PollInterval: 5 * time.Millisecond,
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		pool.Run(ctx)
	}()
	t.Cleanup(func() {
		cancel()
		<-done
	})

	exec, err := eng.Start(ctx, engine.StartRequest{
		Workflow: hello.WorkflowName,
		Version:  hello.WorkflowVersion,
		Input:    json.RawMessage(`{"name":"worker"}`),
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		got, err := st.GetExecution(ctx, exec.ID)
		if err != nil {
			t.Fatalf("get execution: %v", err)
		}
		if got.Status == domain.StatusCompleted {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("execution did not complete within the deadline")
}
