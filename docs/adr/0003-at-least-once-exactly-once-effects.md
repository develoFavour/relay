# ADR 0003: At-least-once execution, exactly-once effects

- **Status:** accepted
- **Date:** 2026-12-09

## Context

Distributed systems cannot guarantee that a side effect runs exactly once: a worker can
die after performing the effect but before acknowledging it. Claiming exactly-once
execution would be dishonest.

## Decision

Execution is **at-least-once**. Safety comes from **idempotency**:

- Every activity call gets a deterministic key:
  `sha256(execution_id : call_index : activity_name)`.
- The key is identical across retries and replays of the same logical step.
- Activities that touch external systems must use the key to deduplicate
  (unique constraints, `INSERT ... ON CONFLICT`, provider idempotency keys).

## Consequences

- The engine may invoke an activity more than once; the *effect* still lands once if
  the activity honors its key.
- The contract is explicit in the SDK (`ActivityInput.IdempotencyKey`) and must be
  documented for every activity author.
- Recorded outcomes are additionally deduplicated in storage: `activity_results` is
  keyed by the same idempotency key, and a duplicate outcome append is rejected inside
  the append transaction. This deduplicates the event log, not activity invocation; a
  redelivered activity may still run its body again, so the external side effect
  remains the activity's responsibility.
