# ADR 0002: Postgres is the queue before any broker

- **Status:** accepted
- **Date:** 2026-12-09

## Context

Relay needs a durable work queue for workflow and activity tasks. Options include
Kafka, NATS JetStream, Redis streams, or simply the same Postgres that already stores
events.

## Decision

Use Postgres as the task queue in v0.1: tasks are rows claimed with
`SELECT ... FOR UPDATE SKIP LOCKED`. A broker can be added behind the same `Store` port
later if measurements justify it.

## Consequences

- One dependency for local dev and production; no extra infrastructure to operate.
- Enqueueing a task can share a transaction with the events that caused it, so
  "event appended, work scheduled" is atomic.
- `SKIP LOCKED` gives correct, non-blocking concurrent claiming.
- Throughput is bounded by Postgres; this is acceptable for Relay's target scale and
  will be measured, not assumed.
- The queue schema is portable: swapping in a broker later does not change the engine.
