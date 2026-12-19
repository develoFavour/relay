# ADR 0008: Keyset pagination, start idempotency, and background housekeeping

- **Status:** accepted
- **Date:** 2026-12-18

## Context

After the first seven weeks the dashboard still fetched recent executions with
a hardcoded limit and filtered statuses in memory. Retrying a start request
after a timeout could create a second execution. Finished task rows were
already trimmed by the worker reaper, but expired sessions could accumulate
until each one was touched again.

These three concerns needed decisions that stay simple, durable across API
restarts, and safe with the existing single-instance free-tier deployment.

## Decision

### 1. Filtered execution list uses keyset cursors

`GET /api/v1/executions` accepts `status`, `limit`, and `cursor`:

- `status` is a lifecycle status (or `all`/empty). Unknown statuses return
  `400`.
- `limit` defaults to 50, must be positive, and is clamped to 200.
- Results are ordered newest first by `(created_at desc, id desc)`. A page
  fetches `limit + 1` rows to detect whether another page exists; the cursor
  encodes the last returned row's `created_at` and UUID in base64url.
- The store filters `(created_at, id) < (cursor.created_at, cursor.id)`. The
  response body carries `"meta":{"nextCursor":"..."}` and the same value is
  sent as `X-Next-Cursor` when more rows exist. Zero or malformed cursors
  return `400`.
- Migration `000004` adds indexes on `(created_at desc, id desc)` and
  `(status, created_at desc, id desc)` so both unfiltered and filtered pages
  use an index scan.
- The dashboard keeps `status` and `cursor` in the URL and requests 25 rows per
  page; it no longer filters in memory. The Postgres adapter always returns a
  non-nil slice so an empty page encodes as `[]`, matching the memory adapter.

Offset pagination was rejected because inserts while paging would duplicate or
skip rows. Cursor pagination only moves forward; the dashboard offers "Next
page" and "First page" rather than arbitrary page numbers.

### 2. Start idempotency is a unique key on the execution row

`POST /api/v1/executions` accepts an optional `Idempotency-Key` header (max
256 characters after trimming; a JSON `idempotencyKey` field is accepted as a
fallback). The key is stored in `executions.idempotency_key`, guarded by a
partial unique index where the column is not null.

- `Engine.StartIdempotent` returns `(execution, created, error)`. It looks up
  the key first; if creation loses a race, the unique violation maps to
  `domain.ErrDuplicate` and the engine looks up the winner. The API returns
  `201` for a new execution and `200` for the existing one.
- Keys are global, not scoped per workflow, user, or API token. First write
  wins: replaying a key with a different workflow, version, or input returns
  the original execution instead of `409`. Clients must allocate a unique key
  per logical start.
- Keys have no expiry or cleanup while their execution exists. This is
  separate from deterministic per-activity idempotency keys generated during
  replay (ADR 0003).

A separate idempotency table with request hashes, TTLs, and conflict
responses was considered, but it would add another lifecycle to maintain
without changing the retry guarantee for the supported single-tenant demo.

### 3. Housekeeping runs in the background

- `relayd` starts a goroutine that calls `auth.Service.PurgeExpired`
  immediately at boot and hourly thereafter. It deletes sessions whose
  sliding `expires_at` or absolute `absolute_expires_at` is before the current
  time. `DeleteExpiredSessions` is idempotent, so duplicate sweeps are safe.
- The worker pool's reaper continues to delete `done`/`failed` task rows older
  than `TaskRetention` (default 24 h) about once an hour.
- Events and execution rows are not pruned. There is no archival/retention
  policy yet, documented in the architecture limits.

A separate cron job or database scheduler was rejected for now: the API
already runs as a long-lived process on Render/Fly, and the sweeps are small
idempotent deletes that need no coordination. The tradeoff is that sweeps do
not run while a free Render instance sleeps.

## Consequences

- List responses remain backward compatible (`{"data":[...]}`); `meta` is only
  added when another page exists. Clients that only decode `data` continue to
  work.
- Cursors are opaque and tied to `(created_at, id)`. They remain valid across
  inserts and deletes, but changing the sort order would invalidate old
  cursors.
- Idempotency prevents duplicate starts on network retries and concurrent
  races, but a global key can collide across independent scripts, and there is
  no payload mismatch detection. First request wins.
- Housekeeping bounds `sessions` and finished `tasks`, not unbounded `events`
  or `executions`.
- New indexes add write cost to execution inserts and status updates, in
  exchange for bounded page reads.
