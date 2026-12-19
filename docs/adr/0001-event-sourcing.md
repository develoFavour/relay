# ADR 0001: The event log is the source of truth

- **Status:** accepted
- **Date:** 2026-12-09

## Context

A workflow's state could be stored as a mutable row (`status`, `current_step`,
`context`) or as the sequence of facts that produced it. Mutable state is simpler to
query but loses history: after a crash you cannot tell how the state was reached, and
you cannot replay code against it.

## Decision

Every workflow decision and observed outcome is appended as an immutable event
(`events` table, contiguous `seq` per execution). The `executions` row is a projection
cached for reads. Replay reconstructs state by folding the event history.

## Consequences

- Crash recovery is "replay from history", not "guess from a row".
- Debugging is possible: the history explains any state.
- Projections are written in the same transaction as events; there is no
  projection-rebuild command yet.
- Storage grows with history; there is no event retention or compaction policy
  yet (finished task rows and expired sessions are purged, but events and
  executions are kept).
- Every new behavior must be expressed as an event, which is a deliberate design
  constraint: events are the contract with replay.
