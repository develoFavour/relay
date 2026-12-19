# Design notes: known constraints

Deliberate constraints of the current design, recorded during an engineering review.
Each has a trigger and a planned direction so it stays a decision instead of an
accident. Verified against the current implementation; see
[`architecture.md`](architecture.md) for the full production description.

## 1. Replay matching is sequential

`newReplay` pairs events in order: `lastOpenRecord` assumes the most recently
scheduled activity is the only open one, and `TimerFired` attaches to the last open
timer. This is safe because `ctx.Activity` and `ctx.Sleep` block the workflow
immediately: at most one step is unresolved at a time. `runWorkflow` rejects
missing, extra, or reordered recorded activity/timer calls as
`ErrNonDeterministic`.

- **Trigger to change:** parallel steps (`WaitAll`, `Select`, racing activities).
- **Direction:** put the step sequence (or the idempotency key) into outcome payloads
  and match by it instead of by order. Payloads are JSON with `omitempty`, so this is
  backward compatible with recorded history.

## 2. Signals are a mailbox: delivery is recorded, consumption is not

`SignalReceived` means "delivered to the execution", not "consumed by a
`WaitForSignal`". Replay builds a per-name queue and the workflow consumes in order; a
signal sent before the wait is buffered, which is exactly what makes early approvals
safe. The log and dashboard show delivery order, not the point of consumption.
Already queued signals for a name are consumed FIFO even after cancellation is
requested; `WaitForSignal` returns `ErrCancelled` only when that mailbox is empty.

- **Trigger to change:** a UI or audit requirement to show "buffered" versus
  "consumed at step X".
- **Direction:** emit an explicit `SignalConsumed` event as a replay command, or index
  consumption in the projection.

## 3. Cancellation runs compensation (implemented, see ADR 0006)

Cancellation is a durable request: `Cancel` appends `WorkflowCancelRequested`, wakes
the workflow with a workflow task, and moves the projection to `cancelling`. A signal
wait with no queued signal returns `ErrCancelled`; a deferred saga then runs
compensation activities (scheduled with `Compensation: true`) before the engine
records `WorkflowCancelled`. The projection path is `cancelling → cancelled`, or
`cancelling → compensating → cancelled` when undo steps run. New signal deliveries
are rejected while `cancelling`; already queued ones remain consumable.

Remaining constraint: activities and timers that are already scheduled are awaited, not
aborted. Interrupting them would require recording an explicit step-cancellation event
so replay stays deterministic.

## 4. Projection ownership and task retention (resolved)

- Activity outcomes no longer update the execution status: replay owns the status, so
  recording a fact cannot momentarily flip `waiting`/`compensating` back to `running`.
  A workflow blocked on a signal now marks the projection `waiting` explicitly
  (projection-only, legal transitions guarded).
- The reaper purges `done`/`failed` task rows created more than the retention window
  ago (default `TaskRetention` 24h, checked about hourly). Task rows are queue state;
  the event log remains the source of truth. This does not purge events or
  executions.

## 5. History growth and full replay

Every workflow task loads the execution's entire event history and folds replay state
from scratch (JSON decode plus allocation of fresh state). There is no snapshot or
cached folded state, so replay cost grows with history length; recorded benchmarks on
the development laptop are roughly 0.08 ms for 10 activities and 5.6 ms for 1,000
activities. Events and execution projections have no retention/archival policy yet.

- **Trigger to change:** long-lived executions, large histories, or replay latency
  becoming a visible share of task time.
- **Direction:** persist replay snapshots/checkpoints alongside a wrapped history
  prefix, read only post-snapshot events for wake-ups, and add explicit event
  retention/archival without breaking replay.

## 6. Single-instance operational state and polling

The task queue is multi-worker safe (`FOR UPDATE SKIP LOCKED`, lease heartbeats,
optimistic append guards, dedup ledger), but several operational pieces are
process-local or polling-based:

- Login and signup rate limiting (5 attempts per email in a rolling 15-minute
  window, separate buckets) is an in-memory map; it resets on restart and is
  not shared across replicas.
- Chaos settings live in memory in one process and reset on restart.
- Migrations are tracked in `schema_migrations` but take no advisory lock.
- SSE tails by querying Postgres every 250ms per open connection instead of using
  `LISTEN/NOTIFY`; idle latency and DB load scale with connections.
- The reaper purges finished tasks hourly and `relayd` sweeps expired sessions
  at boot and hourly; finishing a task and its event append are separate
  transactions by design (the task row is only queue state).

One `relayd` instance is the supported topology. Multiple replicas require a shared
rate limiter, a migration lock or separate migration job, and clarity about chaos
scope before scaling out. Creation idempotency, keyset pagination, and the
idempotent housekeeping deletes are already database-backed.
