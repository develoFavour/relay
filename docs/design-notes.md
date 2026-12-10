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

## 3. Cancellation is immediate and does not compensate

`Engine.Cancel` appends a terminal `WorkflowCancelled` event; in-flight results are
then ignored. That is honest for "stop now", but `sdk.Saga` compensation does not run
on cancellation, unlike on failure.

Planned direction: a non-terminal `cancelling` state.

1. `Cancel` appends `WorkflowCancelRequested` and wakes the workflow.
2. The SDK exposes `ctx.Cancelled()`; pending `Activity`/`Sleep`/`WaitForSignal` calls
   return `sdk.ErrCancelled`.
3. The workflow unwinds through its deferred `saga.Compensate`, whose steps are
   ordinary durable activities.
4. The engine then records `WorkflowCancelled`.

Cancellation becomes "requested → compensating → cancelled", never "stopped mid-saga".

## 4. Projection ownership and task retention (resolved)

- Activity outcomes no longer update the execution status: replay owns the status, so
  recording a fact cannot momentarily flip `waiting`/`compensating` back to `running`.
  A workflow blocked on a signal now marks the projection `waiting` explicitly.
- The reaper purges `done`/`failed` task rows older than the retention window
  (default 24h). Task rows are queue state; the event log remains the source of truth.
