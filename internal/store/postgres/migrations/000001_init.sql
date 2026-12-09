-- Week 1 schema: executions, their immutable event history, and the task queue.

create table executions (
    id                    uuid primary key,
    workflow_name         text not null,
    workflow_version      integer not null,
    status                text not null default 'pending',
    input                 jsonb not null default '{}'::jsonb,
    output                jsonb,
    error                 text not null default '',
    current_seq           bigint not null default 0,
    created_at            timestamptz not null default now(),
    updated_at            timestamptz not null default now(),
    constraint executions_seq_non_negative check (current_seq >= 0)
);

create index executions_status_idx on executions (status, created_at desc);

-- Append-only history. seq is contiguous per execution, starting at 1.
create table events (
    execution_id uuid not null references executions (id) on delete cascade,
    seq          bigint not null,
    type         text not null,
    payload      jsonb not null default '{}'::jsonb,
    created_at   timestamptz not null default now(),
    primary key (execution_id, seq)
);

-- Durable work queue, claimed with SELECT ... FOR UPDATE SKIP LOCKED.
create table tasks (
    id              uuid primary key,
    execution_id    uuid not null references executions (id) on delete cascade,
    kind            text not null,
    name            text not null default '',
    payload         jsonb not null default '{}'::jsonb,
    status          text not null default 'pending',
    visible_at      timestamptz not null default now(),
    locked_by       text,
    locked_until    timestamptz,
    attempt         integer not null default 0,
    max_attempts    integer not null default 5,
    idempotency_key text,
    created_at      timestamptz not null default now()
);

create index tasks_claim_idx on tasks (kind, visible_at) where status = 'pending';
create index tasks_execution_idx on tasks (execution_id);
create index tasks_leased_idx on tasks (locked_until) where status = 'leased';
