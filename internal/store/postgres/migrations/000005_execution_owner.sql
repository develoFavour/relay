-- Per-account execution ownership. Dashboard sessions only list, inspect,
-- start, and control executions they own. Bearer-token (operator) callers
-- can see every execution and start unowned ones.

alter table executions
    add column owner_id uuid references users (id) on delete set null;

-- Executions created before this migration have no owner. Assign them to the
-- earliest account (normally the seeded operator/admin) when one exists so
-- existing single-operator deployments keep their history. New accounts
-- never see unowned rows; only operator bearer tokens can.
update executions
set owner_id = (
    select id from users order by created_at asc, id asc limit 1
)
where owner_id is null;

-- Idempotency keys are scoped per owner: two accounts may reuse the same
-- key without seeing each other's execution, while concurrent starts by
-- the same owner still collapse to one execution. Unowned (operator)
-- executions keep a global key namespace of their own.
drop index executions_idempotency_idx;

create unique index executions_owner_idempotency_idx
    on executions (owner_id, idempotency_key)
    where owner_id is not null and idempotency_key is not null;

create unique index executions_unowned_idempotency_idx
    on executions (idempotency_key)
    where owner_id is null and idempotency_key is not null;

create index executions_owner_created_id_idx
    on executions (owner_id, created_at desc, id desc);

create index executions_owner_status_created_id_idx
    on executions (owner_id, status, created_at desc, id desc);
