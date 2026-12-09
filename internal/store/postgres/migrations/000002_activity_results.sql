-- Ledger of activity outcomes already applied, keyed by the deterministic
-- idempotency key. It makes duplicate activity executions (lease expiry,
-- worker stall) harmless for the event log.

create table activity_results (
    idempotency_key text primary key,
    execution_id    uuid not null references executions (id) on delete cascade,
    created_at      timestamptz not null default now()
);

create index activity_results_execution_idx on activity_results (execution_id);
