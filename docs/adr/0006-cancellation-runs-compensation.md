# ADR 0006: Cancellation is a request that runs compensation

- **Status:** accepted
- **Date:** 2026-12-10

## Context

`Cancel` originally appended a terminal `WorkflowCancelled` event immediately. That
ignored in-flight work and skipped `sdk.Saga` compensation: a cancelled booking could
leave a charged card behind, contradicting the reason sagas exist.

## Decision

- `Cancel` appends a **non-terminal** `WorkflowCancelRequested` event, wakes the
  workflow, and sets the projection to `cancelling`.
- Replay exposes `ctx.Cancelled()`. A `WaitForSignal` with no queued signal returns
  `sdk.ErrCancelled` instead of blocking.
- Activities and timers that are already scheduled still complete and are recorded:
  their outcomes are facts, and dropping them would make replay non-deterministic.
- Saga compensation runs as ordinary activities on the workflow's error path; the
  projection moves through `compensating` to `cancelled`.
- The engine finalizes a workflow that finishes after a cancel request as
  `WorkflowCancelled` (carrying any error in the payload), never as
  `WorkflowCompleted`/`WorkflowFailed`. Retry exhaustion of a workflow or timer
  task while cancellation is active follows the same rule, recording
  `WorkflowCancelled` with the failure.
- New signals are rejected while `cancelling`, so a late signal cannot rewind a
  recorded compensation path.

## Consequences

- Cancellation is **cooperative**: it interrupts at signal waits and wherever workflow
  code checks `Cancelled()`. A long in-flight activity is awaited, not aborted.
- Durable cleanup is the default: `cancelling → compensating → cancelled`.
- Interrupting a pending activity or timer would require recording an explicit
  step-cancellation event and is future work (see `docs/design-notes.md`).
