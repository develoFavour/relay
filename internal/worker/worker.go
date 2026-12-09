// Package worker drains durable tasks from the store and executes them
// through the engine.
package worker

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand"
	"sync"
	"time"

	"github.com/develoFavour/relay/internal/domain"
	"github.com/develoFavour/relay/internal/engine"
	"github.com/develoFavour/relay/internal/store"
)

// Config tunes a worker pool.
type Config struct {
	// WorkerID identifies this process when leasing tasks.
	WorkerID     string
	Concurrency  int
	Lease        time.Duration
	PollInterval time.Duration
}

// Pool claims and executes workflow and activity tasks. Loops are
// independent: a slow activity never blocks workflow replay.
type Pool struct {
	store  store.Store
	engine *engine.Engine
	log    *slog.Logger
	cfg    Config
}

// New builds a worker pool.
func New(st store.Store, eng *engine.Engine, log *slog.Logger, cfg Config) *Pool {
	if cfg.Concurrency <= 0 {
		cfg.Concurrency = 1
	}
	if cfg.Lease <= 0 {
		cfg.Lease = 30 * time.Second
	}
	if cfg.PollInterval <= 0 {
		cfg.PollInterval = 500 * time.Millisecond
	}
	if cfg.WorkerID == "" {
		cfg.WorkerID = "worker"
	}
	return &Pool{store: st, engine: eng, log: log, cfg: cfg}
}

// Run drains tasks until ctx is cancelled, then waits for in-flight work.
func (p *Pool) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for range p.cfg.Concurrency {
		wg.Add(2)
		go func() { defer wg.Done(); p.loop(ctx, domain.TaskWorkflow) }()
		go func() { defer wg.Done(); p.loop(ctx, domain.TaskActivity) }()
	}
	wg.Add(1)
	go func() { defer wg.Done(); p.reaper(ctx) }()

	<-ctx.Done()
	wg.Wait()
}

func (p *Pool) loop(ctx context.Context, kind domain.TaskKind) {
	for ctx.Err() == nil {
		task, err := p.store.ClaimTask(ctx, kind, p.cfg.WorkerID, p.cfg.Lease)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			p.log.Error("claim task", "kind", kind, "error", err)
			p.sleep(ctx, p.cfg.PollInterval)
			continue
		}
		if task == nil {
			p.sleep(ctx, p.cfg.PollInterval)
			continue
		}
		p.handle(ctx, *task)
	}
}

func (p *Pool) handle(ctx context.Context, task domain.Task) {
	var err error
	switch task.Kind {
	case domain.TaskWorkflow:
		err = p.engine.ProcessWorkflowTask(ctx, task)
	case domain.TaskActivity:
		err = p.engine.ProcessActivityTask(ctx, task)
	default:
		err = fmt.Errorf("unknown task kind %q", task.Kind)
	}

	if err != nil {
		final := task.Attempt >= task.MaxAttempts
		if final {
			p.failExecution(ctx, task, err)
		}
		p.log.Warn("task failed",
			"kind", task.Kind, "task", task.ID, "execution", task.ExecutionID,
			"attempt", task.Attempt, "final", final, "error", err)
		p.release(ctx, task, final)
		return
	}
	if err := p.store.CompleteTask(ctx, task.ID); err != nil {
		p.log.Error("complete task", "task", task.ID, "error", err)
	}
}

// failExecution records a terminal outcome when retries are exhausted.
func (p *Pool) failExecution(ctx context.Context, task domain.Task, cause error) {
	var err error
	if task.Kind == domain.TaskActivity {
		err = p.engine.FailActivity(ctx, task, cause)
	} else {
		err = p.engine.FailExecution(ctx, task.ExecutionID, cause)
	}
	if err != nil {
		p.log.Error("record terminal failure", "task", task.ID, "error", err)
	}
}

func (p *Pool) release(ctx context.Context, task domain.Task, final bool) {
	visibleAt := time.Now().Add(backoff(task.Attempt))
	if err := p.store.ReleaseTask(ctx, task.ID, visibleAt, final); err != nil {
		p.log.Error("release task", "task", task.ID, "error", err)
	}
}

func (p *Pool) reaper(ctx context.Context) {
	ticker := time.NewTicker(p.cfg.Lease / 2)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			n, err := p.store.RequeueExpired(ctx)
			if err != nil {
				p.log.Error("requeue expired tasks", "error", err)
				continue
			}
			if n > 0 {
				p.log.Warn("requeued expired tasks", "count", n)
			}
		}
	}
}

func (p *Pool) sleep(ctx context.Context, d time.Duration) {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

// backoff returns exponential backoff with full jitter for a retry.
func backoff(attempt int) time.Duration {
	const (
		base       = 500 * time.Millisecond
		maxBackoff = 30 * time.Second
	)
	shift := min(max(attempt-1, 0), 6)
	d := base << shift
	if d > maxBackoff || d <= 0 {
		d = maxBackoff
	}
	if half := d / 2; half > 0 {
		d += time.Duration(rand.Int63n(int64(half)))
	}
	return d
}
