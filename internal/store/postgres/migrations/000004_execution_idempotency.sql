-- Idempotency keys for execution creation and composite indexes for
-- filtered keyset pagination on executions.

alter table executions
    add column idempotency_key text;

create unique index executions_idempotency_idx
    on executions (idempotency_key)
    where idempotency_key is not null;

create index executions_created_id_idx
    on executions (created_at desc, id desc);

create index executions_status_created_id_idx
    on executions (status, created_at desc, id desc);
