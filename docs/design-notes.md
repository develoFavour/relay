# Design notes: known constraints

Deliberate constraints of the current design, recorded during an engineering review.
Each has a trigger and a planned direction so it stays a decision instead of an
accident.

## 1. Replay matching is sequential

`newReplay` pairs events in order: `lastOpenRecord` assumes the most recently
scheduled activity is the only open one, and `TimerFired` attaches to the last open
timer. This is safe because `ctx.Activity` and `ctx.Sleep` block the workflow
immediately: at most one step is unresolved at a time.

- **Trigger to change:** parallel steps (`WaitAll`, `Select`, racing activities).
- **Direction:** put the step sequence (or the idempotency key) into outcome payloads
  and match by it instead of by order. Payloads are JSON with `omitempty`, so this is
  backward compatible with recorded history.

## 2. Signals are a mailbox: delivery is recorded, consumption is not

`SignalReceived` means "delivered to the execution", not "consumed by a
`WaitForSignal`". Replay builds a per-name queue and the workflow consumes in order; a
signal sent before the wait is buffered, which is exactly what makes early approvals
safe. The log and dashboard show delivery order, not the point of consumption.

- **Trigger to change:** a UI or audit requirement to show "buffered" versus
  "consumed at step X".
- **Direction:** emit an explicit `SignalConsumed` event as a replay command, or index
  consumption in the projection.

## 3. Cancellation runs compensation (implemented, see ADR 0006)

Cancellation is a durable request: `Cancel` appends `WorkflowCancelRequested`, the
workflow wakes, a signal wait returns `ErrCancelled`, and the saga compensates before
the engine records `WorkflowCancelled` (`cancelling → compensating → cancelled`).

Remaining constraint: activities and timers that are already scheduled are awaited, not
aborted. Interrupting them would require recording an explicit step-cancellation event
so replay stays deterministic.

## 4. Projection ownership and task retention (resolved)

- Activity outcomes no longer update the execution status: replay owns the status, so
  recording a fact cannot momentarily flip `waiting`/`compensating` back to `running`.
  A workflow blocked on a signal now marks the projection `waiting` explicitly.
- The reaper purges `done`/`failed` task rows older than the retention window
  (default 24h). Task rows are queue state; the event log remains the source of truth.
