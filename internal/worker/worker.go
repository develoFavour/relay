// Package worker drains durable tasks from the store and executes them
// through the engine.
package worker

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand"
	"runtime/debug"
	"sync"
	"time"

	"github.com/develoFavour/relay/internal/domain"
	"github.com/develoFavour/relay/internal/engine"
	"github.com/develoFavour/relay/internal/metrics"
	"github.com/develoFavour/relay/internal/store"
	"github.com/google/uuid"
)

// Config tunes a worker pool.
type Config struct {
	// WorkerID identifies this process when leasing tasks.
	WorkerID    string
	Concurrency int
	Lease       time.Duration
	// PollInterval is how often idle workers check for tasks.
	PollInterval time.Duration
	// TaskRetention is how long finished task rows are kept before the
	// reaper purges them. Zero uses 24h.
	TaskRetention time.Duration
	// Metrics records queue activity. Nil disables recording.
	Metrics *metrics.Metrics
}

// Pool claims and executes workflow and activity tasks. Loops are
// independent: a slow activity never blocks workflow replay.
type Pool struct {
	store   store.Store
	engine  *engine.Engine
	log     *slog.Logger
	cfg     Config
	metrics *metrics.Metrics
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
	if cfg.TaskRetention <= 0 {
		cfg.TaskRetention = 24 * time.Hour
	}
	return &Pool{store: st, engine: eng, log: log, cfg: cfg, metrics: cfg.Metrics}
}

// Run drains tasks until ctx is cancelled, then waits for in-flight work.
func (p *Pool) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for range p.cfg.Concurrency {
		wg.Add(3)
		go func() { defer wg.Done(); p.loop(ctx, domain.TaskWorkflow) }()
		go func() { defer wg.Done(); p.loop(ctx, domain.TaskActivity) }()
		go func() { defer wg.Done(); p.loop(ctx, domain.TaskTimer) }()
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
		p.metrics.TaskClaimed(string(kind))
		p.handle(ctx, *task)
	}
}

func (p *Pool) handle(ctx context.Context, task domain.Task) {
	started := time.Now()
	err := p.runTask(ctx, task)
	p.metrics.ObserveTaskDuration(string(task.Kind), time.Since(started))
	if err != nil {
		final := task.Attempt >= task.MaxAttempts
		if final {
			p.failExecution(ctx, task, err)
		}
		p.log.Warn("task failed",
			"kind", task.Kind, "task", task.ID, "execution", task.ExecutionID,
			"attempt", task.Attempt, "final", final, "error", err)
		if releaseErr := p.release(ctx, task, final); releaseErr != nil {
			p.log.Error("release task", "task", task.ID, "error", releaseErr)
		} else if !final {
			p.metrics.TaskRetried(string(task.Kind))
		}
		return
	}
	if err := p.store.CompleteTask(ctx, task.ID); err != nil {
		p.log.Error("complete task", "task", task.ID, "error", err)
	}
}

// runTask executes one task while a heartbeat keeps its lease alive.
// Workflow and activity code is user code; a panic is recovered here and
// turned into a task failure so one buggy workflow cannot crash the process.
func (p *Pool) runTask(ctx context.Context, task domain.Task) (err error) {
	stop := p.heartbeat(ctx, task.ID)
	defer stop()

	defer func() {
		if r := recover(); r != nil {
			p.log.Error("task panicked",
				"kind", task.Kind, "task", task.ID, "execution", task.ExecutionID,
				"panic", r, "stack", string(debug.Stack()))
			err = fmt.Errorf("panic while processing %s task: %v", task.Kind, r)
		}
	}()

	switch task.Kind {
	case domain.TaskWorkflow:
		return p.engine.ProcessWorkflowTask(ctx, task)
	case domain.TaskActivity:
		return p.engine.ProcessActivityTask(ctx, task)
	case domain.TaskTimer:
		return p.engine.ProcessTimerTask(ctx, task)
	default:
		return fmt.Errorf("unknown task kind %q", task.Kind)
	}
}

// heartbeat renews the task lease until the returned stop function is
// called. If the lease is lost (e.g. the task was requeued after a stall),
// it stops renewing and logs it; results are still recorded safely.
func (p *Pool) heartbeat(ctx context.Context, taskID uuid.UUID) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})

	go func() {
		defer close(done)
		ticker := time.NewTicker(p.cfg.Lease / 3)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				ok, err := p.store.ExtendLease(ctx, taskID, p.cfg.WorkerID, p.cfg.Lease)
				if err != nil {
					p.log.Error("extend lease", "task", taskID, "error", err)
					continue
				}
				if !ok {
					p.log.Warn("lease lost while processing task", "task", taskID)
					return
				}
			}
		}
	}()

	return func() {
		cancel()
		<-done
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

func (p *Pool) release(ctx context.Context, task domain.Task, final bool) error {
	return p.store.ReleaseTask(ctx, task.ID, backoff(task.Attempt), final)
}

func (p *Pool) reaper(ctx context.Context) {
	ticker := time.NewTicker(p.cfg.Lease / 2)
	defer ticker.Stop()
	lastPurge := time.Now()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			n, err := p.store.RequeueExpired(ctx)
			if err != nil {
				p.log.Error("requeue expired tasks", "error", err)
			} else if n > 0 {
				p.metrics.AddLeasesExpired(n)
				p.log.Warn("requeued expired tasks", "count", n)
			}

			// Retention runs at most hourly; the queue is small and
			// deleting often would be wasted work.
			if time.Since(lastPurge) >= time.Hour {
				cutoff := time.Now().Add(-p.cfg.TaskRetention)
				purged, err := p.store.PurgeFinishedTasks(ctx, cutoff)
				if err != nil {
					p.log.Error("purge finished tasks", "error", err)
				} else if purged > 0 {
					p.log.Info("purged finished tasks", "count", purged)
				}
				lastPurge = time.Now()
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
