-- Per-account API keys. Only the SHA-256 hash of the bearer token is stored;
-- prefix is a short display fragment for the dashboard.

create table api_keys (
    id           uuid primary key,
    user_id      uuid not null references users (id) on delete cascade,
    name         text not null,
    prefix       text not null,
    key_hash     text not null unique,
    created_at   timestamptz not null default now(),
    expires_at   timestamptz not null,
    last_used_at timestamptz
);

create index api_keys_user_idx on api_keys (user_id);
create index api_keys_expiry_idx on api_keys (expires_at);
