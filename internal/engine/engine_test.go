package engine_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/develoFavour/relay/internal/domain"
	"github.com/develoFavour/relay/internal/engine"
	"github.com/develoFavour/relay/internal/store/memory"
	"github.com/develoFavour/relay/sdk"
)

const (
	testWorkflowName = "test-workflow"
	testActivityName = "test.greet"
)

type testRequest struct {
	Name string `json:"name"`
}

type testGreeting struct {
	Message string `json:"message"`
}

// testWorkflow is a minimal workflow local to these tests, so the engine
// package is tested independently from the examples.
func testWorkflow(ctx *sdk.Context, input json.RawMessage) (any, error) {
	var req testRequest
	if len(input) > 0 {
		if err := json.Unmarshal(input, &req); err != nil {
			return nil, err
		}
	}
	var out testGreeting
	if err := ctx.Activity(testActivityName, req).Get(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func testGreet(_ context.Context, in sdk.ActivityInput) (any, error) {
	var req testRequest
	if err := json.Unmarshal(in.Payload, &req); err != nil {
		return nil, err
	}
	return testGreeting{Message: "Hello, " + req.Name + "!"}, nil
}

func newTestEngine(t *testing.T) (*engine.Engine, *memory.Store) {
	t.Helper()

	st := memory.New()
	reg := engine.NewRegistry()
	if err := reg.RegisterWorkflow(testWorkflowName, 1, testWorkflow); err != nil {
		t.Fatalf("register workflow: %v", err)
	}
	if err := reg.RegisterActivity(testActivityName, testGreet); err != nil {
		t.Fatalf("register activity: %v", err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng := engine.New(st, reg, log, engine.Config{
		Clock: func() time.Time { return time.Unix(0, 0).UTC() },
	})
	return eng, st
}

// drainTasks processes every ready task once, mirroring the worker loop
// without its timing: workflow and activity tasks until the queue is empty.
func drainTasks(t *testing.T, eng *engine.Engine, st *memory.Store) {
	t.Helper()
	ctx := context.Background()
	for range 20 {
		task, err := st.ClaimTask(ctx, domain.TaskWorkflow, "test", time.Minute)
		if err != nil {
			t.Fatalf("claim workflow task: %v", err)
		}
		if task != nil {
			if err := eng.ProcessWorkflowTask(ctx, *task); err != nil {
				t.Fatalf("process workflow task: %v", err)
			}
			if err := st.CompleteTask(ctx, task.ID); err != nil {
				t.Fatalf("complete task: %v", err)
			}
			continue
		}

		task, err = st.ClaimTask(ctx, domain.TaskActivity, "test", time.Minute)
		if err != nil {
			t.Fatalf("claim activity task: %v", err)
		}
		if task != nil {
			if err := eng.ProcessActivityTask(ctx, *task); err != nil {
				t.Fatalf("process activity task: %v", err)
			}
			if err := st.CompleteTask(ctx, task.ID); err != nil {
				t.Fatalf("complete task: %v", err)
			}
			continue
		}
		return // queue empty
	}
	t.Fatal("task queue did not drain")
}

func TestWorkflowRunsEndToEnd(t *testing.T) {
	t.Parallel()

	eng, st := newTestEngine(t)
	ctx := context.Background()

	exec, err := eng.Start(ctx, engine.StartRequest{
		Workflow: testWorkflowName,
		Version:  1,
		Input:    json.RawMessage(`{"name":"relay"}`),
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	drainTasks(t, eng, st)

	got, err := st.GetExecution(ctx, exec.ID)
	if err != nil {
		t.Fatalf("get execution: %v", err)
	}
	if got.Status != domain.StatusCompleted {
		t.Fatalf("status = %s, want completed (error: %s)", got.Status, got.Error)
	}

	var greeting testGreeting
	if err := json.Unmarshal(got.Output, &greeting); err != nil {
		t.Fatalf("decode output: %v", err)
	}
	if greeting.Message != "Hello, relay!" {
		t.Fatalf("unexpected greeting: %q", greeting.Message)
	}

	events, err := st.LoadEvents(ctx, exec.ID)
	if err != nil {
		t.Fatalf("load events: %v", err)
	}
	want := []domain.EventType{
		domain.EventExecutionStarted,
		domain.EventActivityScheduled,
		domain.EventActivityCompleted,
		domain.EventWorkflowCompleted,
	}
	if len(events) != len(want) {
		t.Fatalf("got %d events, want %d", len(events), len(want))
	}
	for i, typ := range want {
		if events[i].Type != typ {
			t.Errorf("event %d = %s, want %s", i+1, events[i].Type, typ)
		}
		if events[i].Seq != int64(i+1) {
			t.Errorf("event %d has seq %d, want %d", i, events[i].Seq, i+1)
		}
	}
}

func TestDuplicateActivityResultIsRecordedOnce(t *testing.T) {
	t.Parallel()

	eng, st := newTestEngine(t)
	ctx := context.Background()
	exec, err := eng.Start(ctx, engine.StartRequest{
		Workflow: testWorkflowName, Version: 1, Input: json.RawMessage(`{"name":"relay"}`),
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	// The first workflow task schedules the activity.
	wfTask, err := st.ClaimTask(ctx, domain.TaskWorkflow, "test", time.Minute)
	if err != nil || wfTask == nil {
		t.Fatalf("claim workflow task: %v, %v", wfTask, err)
	}
	if err := eng.ProcessWorkflowTask(ctx, *wfTask); err != nil {
		t.Fatalf("process workflow task: %v", err)
	}
	if err := st.CompleteTask(ctx, wfTask.ID); err != nil {
		t.Fatalf("complete task: %v", err)
	}

	// Process the same activity task twice, as two workers could after a
	// lease expiry. The outcome must land in the log exactly once.
	actTask, err := st.ClaimTask(ctx, domain.TaskActivity, "test", time.Minute)
	if err != nil || actTask == nil {
		t.Fatalf("claim activity task: %v, %v", actTask, err)
	}
	for i := range 2 {
		if err := eng.ProcessActivityTask(ctx, *actTask); err != nil {
			t.Fatalf("activity attempt %d: %v", i+1, err)
		}
	}

	events, err := st.LoadEvents(ctx, exec.ID)
	if err != nil {
		t.Fatalf("load events: %v", err)
	}
	var completions int
	for _, ev := range events {
		if ev.Type == domain.EventActivityCompleted {
			completions++
		}
	}
	if completions != 1 {
		t.Fatalf("recorded %d activity completions, want 1", completions)
	}
}

func TestCancelStopsExecution(t *testing.T) {
	t.Parallel()

	eng, st := newTestEngine(t)
	ctx := context.Background()
	exec, err := eng.Start(ctx, engine.StartRequest{
		Workflow: testWorkflowName, Version: 1, Input: json.RawMessage(`{"name":"relay"}`),
	})
	if err != nil {
		t.Fatalf("start: %v", err)
	}

	// Schedule the activity so there is in-flight work to cancel.
	wfTask, err := st.ClaimTask(ctx, domain.TaskWorkflow, "test", time.Minute)
	if err != nil || wfTask == nil {
		t.Fatalf("claim workflow task: %v, %v", wfTask, err)
	}
	if err := eng.ProcessWorkflowTask(ctx, *wfTask); err != nil {
		t.Fatalf("process workflow task: %v", err)
	}
	if err := st.CompleteTask(ctx, wfTask.ID); err != nil {
		t.Fatalf("complete task: %v", err)
	}
	actTask, err := st.ClaimTask(ctx, domain.TaskActivity, "test", time.Minute)
	if err != nil || actTask == nil {
		t.Fatalf("claim activity task: %v, %v", actTask, err)
	}

	if err := eng.Cancel(ctx, exec.ID, "user asked"); err != nil {
		t.Fatalf("cancel: %v", err)
	}

	// An activity finishing after cancellation must not change the log.
	if err := eng.ProcessActivityTask(ctx, *actTask); err != nil {
		t.Fatalf("process activity after cancel: %v", err)
	}

	got, err := st.GetExecution(ctx, exec.ID)
	if err != nil {
		t.Fatalf("get execution: %v", err)
	}
	if got.Status != domain.StatusCancelled {
		t.Fatalf("status = %s, want cancelled", got.Status)
	}

	events, err := st.LoadEvents(ctx, exec.ID)
	if err != nil {
		t.Fatalf("load events: %v", err)
	}
	for _, ev := range events {
		if ev.Type == domain.EventActivityCompleted {
			t.Fatal("activity completion was recorded after cancellation")
		}
	}

	// Cancelling again is a no-op.
	if err := eng.Cancel(ctx, exec.ID, "again"); err != nil {
		t.Fatalf("second cancel: %v", err)
	}
}

func TestStartValidatesRequest(t *testing.T) {
	t.Parallel()

	eng, _ := newTestEngine(t)
	ctx := context.Background()

	tests := []struct {
		name string
		req  engine.StartRequest
	}{
		{"missing workflow", engine.StartRequest{Version: 1}},
		{"bad version", engine.StartRequest{Workflow: testWorkflowName}},
		{"unregistered workflow", engine.StartRequest{Workflow: "nope", Version: 1}},
		{"invalid input", engine.StartRequest{Workflow: testWorkflowName, Version: 1, Input: json.RawMessage(`{`)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := eng.Start(ctx, tt.req); err == nil {
				t.Fatal("expected an error")
			} else if !errors.Is(err, domain.ErrInvalid) {
				t.Fatalf("error = %v, want ErrInvalid", err)
			}
		})
	}
}
