-- Authentication: local users and revocable sessions.

create table users (
    id            uuid primary key,
    email         text not null unique,
    password_hash text not null,
    created_at    timestamptz not null default now()
);

create table sessions (
    id                  uuid primary key,
    user_id             uuid not null references users (id) on delete cascade,
    token_hash          text not null unique,
    user_agent          text not null default '',
    created_at          timestamptz not null default now(),
    last_seen_at        timestamptz not null default now(),
    expires_at          timestamptz not null,
    absolute_expires_at timestamptz not null
);

create index sessions_user_idx on sessions (user_id);
create index sessions_expiry_idx on sessions (expires_at);
