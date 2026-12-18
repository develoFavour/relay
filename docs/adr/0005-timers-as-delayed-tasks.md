# ADR 0005: Timers are delayed tasks on the existing queue

- **Status:** accepted
- **Date:** 2026-12-09

## Context

Durable sleeps (`ctx.Sleep`) must survive restarts and later wake the workflow.
The obvious design adds a `timers` table plus a scheduler process that polls due
timers and appends events.

## Decision

Reuse the durable task queue. A sleep is recorded as a `TimerStarted` event and a
`timer` task with `visible_at = fire time`. When the task becomes visible, a worker
appends `TimerFired` and wakes the workflow. The task's deterministic idempotency
key (`timer:<execution>:<index>`) makes a duplicate fire a no-op.

Workflow replay stays pure: the logical clock advances from recorded `TimerFired`
events, never from the wall clock.

## Consequences

- Timers inherit leases, heartbeats, the reaper, retries, and backoff from the queue:
  one mechanism to reason about and no parallel scheduler to operate.
- The timer row is observable and debuggable like any other task.
- The intended fire time is computed from the application clock, while the queue
  claim compares `visible_at` against the database clock. Clock skew between them,
  polling intervals and worker availability can shift firing; durable sleeps are a
  scheduling mechanism, not a hard real-time deadline. A sleeping free-tier instance
  delays firing until it wakes.
- If a broker replaces Postgres later, timers move with the queue.
