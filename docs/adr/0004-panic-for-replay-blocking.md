# ADR 0004: Panic/recover unwinds a blocked replay

- **Status:** accepted
- **Date:** 2026-12-09

## Context

When a workflow calls an activity whose result is not yet in history, the replay must
stop immediately and persist the decision. Error-based unwinding is fragile: user code
can ignore, wrap, or swallow the sentinel error, which would let the workflow continue
with wrong data. Go has no suspend/resume for ordinary functions.

## Decision

A blocked replay panics with a private `blocked` type. `runWorkflow` recovers exactly
that type, collects the recorded commands, and returns normally. Any other panic is
re-raised. Workflow code must not recover panics itself.

## Consequences

- Unwinding cannot be intercepted by ordinary error handling.
- The panic never crosses a package boundary: it is recovered in the same function
  that invoked the workflow.
- The tradeoff is documented behavior that looks unusual; the alternative (goroutine
  per workflow, coroutines) is heavier and harder to debug.
- A future version could switch to a coroutine-based scheduler behind the same SDK
  without changing workflow code.
