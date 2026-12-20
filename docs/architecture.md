# Relay architecture

This document describes the system as it exists in the repository and as it is
deployed today, not an aspirational design. It is the map for the code under
`internal/`, the dashboard under `web/`, and the free-tier deployment.

## 1. Goals and invariants

Relay is a small durable execution engine. Workflows are ordinary Go functions
that call a deterministic SDK; side effects run as activities.

1. **The event log is the source of truth.** Every workflow decision and
   recorded outcome is an immutable event appended with a contiguous sequence
   number per execution. The `executions` row is a projection cache.
2. **Workflow code must be deterministic.** Workflows get time, randomness,
   UUIDs, activities and signals only through `sdk.Context`. Replay rebuilds
   state from history instead of from wall-clock time or process memory.
3. **Execution is at-least-once; effect safety is the activity's contract.**
   Workers can die, leases can expire and an activity body can run more than
   once. Every activity call gets a stable idempotency key. The engine
   deduplicates recorded outcomes in the log; it cannot make an arbitrary
   external side effect exactly-once by itself (ADR 0003).
4. **State changes are guarded.** Event appends, task enqueueing and projection
   updates happen in one transaction with an optimistic sequence check.
5. **The API is safe to expose by default.** Only health, login, signup when
   enabled, and metrics are public. Everything else requires a dashboard
   session cookie, a dashboard-issued account API key, or the deployment
   operator bearer token.

## 2. Deployed topology (live)

The live free-tier deployment has three pieces:

```
 Browser
   │
   │  page request / same-origin BFF calls
   ▼
 Vercel: Next.js dashboard (https://relay-five-henna.vercel.app)
   │  server components: API_URL + forwarded session cookie
   │  browser islands: /api/relay/* and /api/auth/* route handlers (BFF)
   ▼
 Render: relayd (https://relay-api-fos6.onrender.com)
   │  one Docker image: migrations -> HTTP API + worker pool
   │  DATABASE_URL over TLS
   ▼
 Neon: PostgreSQL (project "relay", AWS us-east-2 / Ohio, free tier)
```

- **Vercel** server-renders pages. Server components in `web/lib/api-server.ts`
  call the Go API directly using the server-side `API_URL` and forward the
  incoming `relay_session` cookie. A `401` redirects to `/signin`.
- Browser islands use `web/lib/api.ts`, which calls same-origin Next.js route
  handlers: `/api/relay/[...path]` proxies REST and SSE requests to the Go API
  with the cookie attached, `/api/auth/login` and `/api/auth/signup` exchange
  credentials and set the first-party `HttpOnly` cookie, and
  `/api/auth/logout` revokes the session and clears the cookie. The API origin
  and bearer token never reach browser JavaScript.
- **Render** runs the repository [`Dockerfile`](../Dockerfile): a static Go
  binary on distroless. `relayd` runs embedded migrations, the HTTP API, and
  the worker pool in a single long-lived process (ADR 0002).
- **Neon** stores all durable state: executions, events, tasks, activity-result
  keys, users, sessions, and API keys. Nothing essential lives only in process memory.

**Free-tier production caveat.** Render's free web instance sleeps after
inactivity, and its background workers stop with it. Execution and task rows
remain durable in Postgres and resume when the instance wakes, but timers do
not fire and queued work does not progress while it is asleep. The first
request after sleep can take roughly 50 seconds (cold start), and Neon's free
tier can also suspend an idle compute. This topology is appropriate for a demo
and portfolio, not for always-on deadlines. An always-on instance is required
for that. See [`docs/deployment.md`](deployment.md).

Local development uses the same binary and browser flow with Postgres from
`docker-compose.yml` and `next dev` instead of Vercel.

## 3. Code layout and dependency direction

```
cmd/relayd            process wiring: config, migrations, engine, auth, workers, HTTP, shutdown
cmd/relay-cli         thin CLI client over the HTTP API
internal/
  domain              entities, event payloads, lifecycle rules, errors (no internal dependencies)
  engine              replay, commands, registry, task processing
  store               Store persistence port + AppendRequest/ExecutionProjection
    postgres          event store, queue, auth tables, embedded migrations
    memory            in-memory Store adapter for unit/property tests
  worker              polling loops, leases, heartbeats, retries, reaper, panic recovery
  auth                argon2id passwords, sessions, login limiter
  chaos               in-memory fault injection behind the engine's ChaosGate port
  api                 stdlib HTTP router, auth middleware, CORS, SSE, chaos endpoints
  metrics             private Prometheus registry and metric helpers
  cli                 CLI commands (testable I/O)
  config              environment parsing
sdk                   authoring surface: Context, Activity, Sleep, Signal, Saga
examples/hello        basic workflow + activity
examples/travel       timer + approval signal + saga compensation demo
web/                  Next.js App Router dashboard, BFF route handlers, client islands
```

Dependencies point inward: `api` and `worker` depend on `engine`; `engine`
depends on the `store` port and `sdk`; `domain` depends on nothing. The
Postgres and memory adapters implement `store.Store`. `auth.Store` is a
separate, narrower port implemented by the same adapters. `engine` only knows
about chaos through the `ChaosGate` interface, so chaos is a development/test
plug-in rather than a core dependency.

## 4. Domain model and execution lifecycle

An **execution** is one run of a registered `(workflow name, version)` with a
JSON input. Its projected fields are `status`, `input`, `output`, `error`,
`current_seq`, and timestamps. The history is a list of typed events:

| Event | Meaning |
| --- | --- |
| `ExecutionStarted` | Workflow name/version/input and recorded start time. |
| `ActivityScheduled` | Decision to run an activity: name, input, idempotency key, compensation flag. |
| `ActivityCompleted` | A recorded activity result. |
| `ActivityFailed` | A permanent/terminal activity failure to deliver to the workflow. |
| `TimerStarted` | A durable sleep decision: duration and intended fire time. |
| `TimerFired` | The timer task fired at the recorded time. |
| `SignalReceived` | An external named signal payload delivered to the mailbox. |
| `WorkflowCancelRequested` | A non-terminal request to stop the workflow. |
| `WorkflowCompleted` | Terminal success result. |
| `WorkflowFailed` | Terminal workflow error. |
| `WorkflowCancelled` | Terminal result after cancellation/compensation (with optional error). |

The projection's lifecycle is explicit in
[`internal/domain/execution.go`](../internal/domain/execution.go):

```
pending ──────► running, waiting, compensating, cancelling, completed, failed, cancelled
running ──────► waiting, compensating, cancelling, completed, failed, cancelled
waiting ──────► running, compensating, cancelling, completed, failed, cancelled
compensating ─► cancelling, cancelled, completed, failed
cancelling ───► compensating, cancelled
terminal: completed, failed, cancelled  (no outgoing transitions)
```

A status may also stay the same. Engine writes enforce these rules; property tests in
`status_property_test.go` assert every observed change against them.

## 5. Replay and event-sourced execution

### Starting work

`Engine.StartIdempotent` validates the request, checks the workflow/version is
registered, builds an `ExecutionStarted` event and a `workflow` task, and calls
`CreateExecution`. The adapter inserts the pending execution row, event and
task in one transaction. Nothing is executed synchronously in the API request.
`Engine.Start` is the same path without a creation key.

When `Idempotency-Key` is supplied, the key is stored on the execution under a
partial unique index. A retry first looks up the existing execution; if two
requests race, the unique violation returns `ErrDuplicate` and the engine looks
up the winner, so both callers converge on one execution ID. The API returns
`201` when a new execution was created and `200` when it returned the existing
one. The key is global and first-write-wins: reusing it with a different
workflow or input returns the original execution rather than a conflict (ADR
0008). This is distinct from the deterministic per-activity keys derived during
replay.

### Replaying a workflow task

`ProcessWorkflowTask` is the core loop:

1. Load the projected execution. A terminal or missing execution is a no-op.
2. Load the full event history for the execution.
3. Resolve the workflow function from the registry by name and version. A
   missing registration fails the execution.
4. `newReplay` folds the history into replay state: start/logical clock,
   activity records in call order, timer records in call order, per-name FIFO
   signal mailboxes, cancellation request and the deterministic random source
   seeded from the execution ID. Only the first cancel request is kept.
5. `runWorkflow` invokes the workflow with `sdk.NewContext(replay)`.

The replay executor implements every nondeterministic input as a walk over
history:

- `ctx.Activity(name, input)` advances the activity call index. A recorded
  completion returns the stored JSON result; a recorded failure returns the
  error; a pending record blocks; a new call produces a `scheduleActivity`
  command with key `sha256(execution_id ":" call_index ":" name)` and blocks.
  Name or compensation-flag mismatches are `ErrNonDeterministic`.
- `ctx.Sleep(d)` advances the timer index. A fired timer returns and advances
  the logical clock to its `FiredAt`; a pending timer blocks; a new timer emits
  `startTimer` and blocks. Duration mismatch is `ErrNonDeterministic`.
- `ctx.WaitForSignal(name)` consumes the next queued payload for that name
  (FIFO). If the mailbox is empty it blocks, unless cancellation was requested
  in history, in which case it returns `sdk.ErrCancelled`.
- `ctx.Now`, `ctx.Rand` and `ctx.UUID` derive from recorded start time, a seed
  from the execution ID, and a call counter respectively, so they are stable
  across replays.
- `ctx.Cancelled()` reports whether a cancellation request is in history.

When a workflow returns normally, `runWorkflow` also checks that the workflow
consumed every recorded activity and timer. Leftovers, changed ordering, or
finishing after a different number of calls are reported as
`ErrNonDeterministic` rather than silently ignored. See ADR 0001.

### Blocking without corrupting workflow code

A workflow that reaches an undecided step must stop immediately without
running the next line. Relay panics with a private `blocked` value from the
executor, recovers exactly that type at the `runWorkflow` boundary, and returns
the commands collected so far. Ordinary error handling cannot swallow it; any
other panic is re-raised to the worker layer, which recovers and turns it into
a task failure (ADR 0004).

### Turning decisions into durable state

Commands (`scheduleActivity`, `startTimer`, `completeWorkflow`, `failWorkflow`)
are applied in `applyCommands` as one `AppendEvents` transaction guarded by
`ExpectedSeq = execution.CurrentSeq`:

- `scheduleActivity` appends `ActivityScheduled` and enqueues an `activity`
  task carrying the same name, input and idempotency key. A compensation
  activity moves the projection to `compensating` when that transition is
  legal (including from `cancelling`); forward work moves a waiting
  projection back to `running`, but never reopens `cancelling`.
- `startTimer` appends `TimerStarted` and enqueues a `timer` task with
  `visible_at = fire time`. Legal forward transitions move the projection to
  `waiting`.
- `completeWorkflow` appends `WorkflowCompleted` (or `WorkflowCancelled` when a
  cancellation request is active), sets output/error and the terminal status.
- `failWorkflow` appends `WorkflowFailed` (or `WorkflowCancelled` carrying the
  error when cancellation is active) and sets the terminal status.

If the optimistic update loses to a concurrent writer, `ErrConcurrentUpdate`
means the replay was stale: the transaction writes nothing and the worker
discards the decision. The winning writer enqueued the task that will replay
the newer history. A workflow blocked with no commands (for example while a
previously scheduled activity or timer is in flight, or on an empty signal
mailbox) marks the projection `waiting` if that transition is legal and the
execution is still current; after cancellation it stays `cancelling` while
in-flight work finishes.

### Why projection updates are split between replay and facts

Workflow replay owns semantic status transitions. Activity outcomes and timer
fires are **facts**: `appendFact` appends the outcome event plus a wake-up
workflow task, retrying optimistic conflicts up to five times. It does not
overwrite the execution status; otherwise recording an activity result could
temporarily flip `waiting` or `compensating` back to `running` while a replay
task is pending. A fact for a terminal or deleted execution is a no-op, and a
fact whose dedup key already exists is discarded as a duplicate.

## 6. Task queue and worker pool

### Tables and claim SQL

`tasks` is the durable queue. Each row carries `kind` (`workflow`, `activity`,
`timer`), payload, `status` (`pending`, `leased`, `done`, `failed`),
`visible_at`, lock owner/expiry, `attempt`, `max_attempts`, and an optional
`idempotency_key`. Partial indexes cover claimable pending rows and leased rows
by expiry.

`ClaimTask` is one atomic `UPDATE ... FROM` over a subquery that selects the
oldest visible pending task of a kind with `FOR UPDATE SKIP LOCKED LIMIT 1`.
Concurrent claimers do not block each other and cannot claim the same row. The
claim sets `status = 'leased'`, `locked_by`, `locked_until = now() + lease`, and
increments `attempt`. Visibility and lease deadlines use the **database
clock**, avoiding dependence on agreement between application and database
clocks.

### Worker loops, heartbeats, and reclaim

`worker.Pool.Run` starts three independent claim loops per configured worker
(`WORKER_COUNT`, default 4): workflow, activity, and timer. A slow activity
does not block workflow replay or timer firing. One reaper goroutine runs per
process.

- **Heartbeat:** while processing a task, a goroutine calls `ExtendLease`
  every `lease / 3`. Extension succeeds only while the row is still leased by
  this worker. Losing a lease is logged; the task may still finish, and
  optimistic/dedup guards keep duplicate results safe.
- **Retry:** a task handler error is released back to `pending` with jittered
  exponential backoff: base 500 ms, doubling per attempt, capped at 30 s
  (`backoff` in `worker.go`), then up to 50% additive jitter (maximum delay
  about 45 s), with visibility set by the database clock. The attempt count
  persists across releases.
- **Exhaustion:** when an attempt fails on the final allowed attempt
  (`attempt >= max_attempts`, default 5), the worker records the terminal
  failure and marks the task `failed`. For an activity it calls
  `Engine.FailActivity`, which appends an `ActivityFailed` fact and wakes the
  workflow so workflow code can handle or compensate for it. For other task
  kinds it calls `Engine.FailExecution`, appending `WorkflowFailed`.
- **Reaper:** every `lease / 2` (default 15 s for a 30 s lease) the reaper runs
  `RequeueExpired`: any `leased` task whose `locked_until < now()` is reset to
  `pending` and immediately visible, recovering work owned by a dead or
  partitioned worker. Repeated lease expiry consumes attempts.
- **Retention:** about once an hour the reaper deletes `done`/`failed` task
  rows created more than `TaskRetention` ago (default 24 h). Events and
  executions are not purged by this mechanism.
- **Auth housekeeping:** `relayd` also starts a housekeeping goroutine that
  sweeps expired sessions and API keys at boot and hourly. It calls
  `auth.Service.PurgeExpired`, deleting sessions whose sliding `expires_at` or
  hard `absolute_expires_at` is already past and API keys whose `expires_at`
  has passed. The sweep runs alongside the worker pool and stops on the root
  context; deletion is idempotent, so overlapping sweeps or multiple instances
  are harmless.
- **Panic recovery:** each task runs under a `defer recover` in the worker. A
  panic from user workflow/activity code is logged with a stack and becomes a
  normal task error, so one bad execution cannot crash the process; retries and
  exhaustion follow as above.

On shutdown, `relayd` cancels the root context, stops the HTTP server with
`SHUTDOWN_TIMEOUT`, and waits for pool goroutines. The pool wait has no
separate timeout: handlers see the cancelled context and exit, but a stuck
handler can run until the platform kills the process. Durable tasks that are
not released before exit are recovered by lease expiry on restart.

## 7. At-least-once execution and exactly-once effects

The unavoidable failure window is: a worker performs a side effect, then dies
before recording the result. The task is redelivered after lease expiry, so
the activity body can run again.

Relay handles this at two layers:

1. **Stable identity:** every activity call has a deterministic idempotency
   key generated from the execution ID, the activity call index, and the
   activity name. Retries, lease-expiry redeliveries, and replay-generated
   attempts for the same logical step all receive that same key through
   `ActivityInput.IdempotencyKey`. An activity that writes to an external
   system must use the key as its deduplication/idempotency key. The example
   activities derive deterministic resource IDs from it; `travel`'s release
   steps are deliberately simple.
2. **Deduplicated history:** `activity_results` is a ledger keyed by that
   idempotency key. Recording a fact supplies `DedupKey`; `AppendEvents`
   inserts the key with `ON CONFLICT DO NOTHING` inside the same transaction
   as the event append. If the key already exists, the transaction rolls back
   and returns `ErrDuplicate`, so no second `ActivityCompleted`,
   `ActivityFailed` or `TimerFired` event is written. The first recorded
   outcome wins.

This deduplicates **facts in the event log**, not the activity invocation. If
a completed task is redelivered, `ProcessActivityTask` still executes the
activity body before appending its outcome; the dedup ledger then drops the
second outcome. The chaos suite exercises exactly this (`runs == 2` with one
`ActivityCompleted`). Therefore:

- Engine execution is at-least-once.
- The log has at most one recorded outcome per key.
- External effects are exactly-once only when the activity honors the key or
  is otherwise idempotent. This is the contract in ADR 0003, not a hidden
  engine guarantee.

Transient activity errors and injected chaos failures are returned to the
worker as task failures and retried with backoff; they are not facts and do
not append `ActivityFailed`. Only a permanent failure (for example a missing
activity registration or an unencodable result) or exhausted attempts append
`ActivityFailed` and wake the workflow. Activities run under
`ACTIVITY_TIMEOUT` per attempt (default 30 s).

## 8. Timers, signals, sagas, cancellation

### Timers

`ctx.Sleep(d)` records `TimerStarted` and inserts a `timer` task whose
`visible_at` is the intended fire time. There is no separate scheduler
process: timers inherit claims, leases, heartbeats, reaper recovery, retries,
and retention from the task queue (ADR 0005). When a worker claims and runs
the timer task, `ProcessTimerTask` appends `TimerFired` with dedup key
`timer:<execution-id>:<timer-index>` and wakes the workflow. Replay's logical
clock advances only from recorded `TimerFired` payloads, never the wall clock.
Actual firing can be later than `fireAt` because of polling, worker
unavailability, or a sleeping free-tier instance; durable sleeps are not hard
real-time deadlines.

### Signals

`Signal` validates JSON and rejects terminal or `cancelling` executions. It
appends `SignalReceived` and a workflow task. The dashboard/API can deliver a
signal before the workflow waits for it. Replay stores every delivered signal
in a per-name FIFO mailbox; `WaitForSignal(name)` consumes the next payload
when replay reaches it. Delivery is recorded in the log; consumption is not a
separate event, so the log shows delivery order rather than the exact step
that consumed a signal (see [`design-notes.md`](design-notes.md)).

### Sagas

`sdk.Saga` is workflow-level bookkeeping, not an engine primitive. Workflow
code registers undo functions with `OnRollback`; a deferred
`saga.Compensate(err)` runs undos in reverse registration order only when the
workflow ends with an error. Undo functions call ordinary `ctx.Activity`
steps while the context's compensation flag is set, so those activities are
recorded as `ActivityScheduled{Compensation: true}`, retried/replayed like any
other activity, and can be verified in history. Compensation errors are joined
with the original error (`errors.Join`). The property tests randomize
registration, failures and errors to check reverse order, exactly-once
attempts, tagging, and error joining.

### Cancellation

`Cancel` is a durable request, not an abort (ADR 0006):

1. If the execution is terminal or already `cancelling`, `Cancel` is a no-op.
2. Otherwise, with optimistic retry, it appends `WorkflowCancelRequested`, sets
   the projection to `cancelling`, and enqueues a workflow task.
3. On replay, a workflow blocked on a signal receives `sdk.ErrCancelled`;
   workflows can also poll `ctx.Cancelled()`. A deferred saga compensates via
   compensation activities, which move the legal projection transition to
   `compensating`. Any workflow that returns or errors while cancellation is
   active is finalized as `WorkflowCancelled` (and `cancelled`); an error from
   workflow code is preserved in the payload and projection, while a normal
   return keeps the cancel reason without a result. If a workflow or timer
   task exhausts retries while cancellation is active, the engine likewise
   records `WorkflowCancelled` with the failure instead of `WorkflowFailed`.
4. Activities and timers already scheduled are awaited and their outcomes are
   recorded because dropping them would make replay non-deterministic.
   Interrupting them would require a new explicit step-cancellation event and
   is future work.

Signals are rejected while `cancelling`, preventing a late signal from
rewinding a recorded compensation path.

## 9. Authentication, sessions, and browser security

Authentication is implemented in `internal/auth` and exposed through
`internal/api/auth.go`; the dashboard uses a backend-for-frontend (BFF) flow
(ADR 0007).

### Accounts and passwords

- One admin account can be seeded idempotently on boot from `ADMIN_EMAIL` and
  `ADMIN_PASSWORD` (`EnsureUser` creates it only if the email does not exist;
  it does not overwrite an existing password). With no admin and no token,
  the API still requires auth for protected routes and is locked except for
  health, login, metrics, and signup when enabled.
- Self-serve signup (`POST /api/v1/auth/signup`) is controlled by
  `SIGNUP_ENABLED` (default `true` for the public demo; `false` returns `403`).
  Input is limited to a bare email address normalized to lowercase/trimmed
  (parsed with `net/mail`, host must contain a dot, max 254 chars) and a
  password of 8–256 characters. Duplicate emails return `409`. Success returns
  `201` with the same token/session payload as login so the BFF can set the
  cookie immediately.
- Passwords are stored only as argon2id PHC strings: default parameters
  encode 64 MiB memory, 3 iterations, 2 threads, 16-byte salt, 32-byte key.
  Verification is constant-time. Unknown emails still perform a dummy hash
  verification to reduce timing differences.
- Login and signup are rate-limited in memory per normalized email: 5 attempts
  in a rolling 15-minute window, with separate `login:` and `signup:` buckets;
  further attempts return `429`. Successful login and signup reset their
  bucket. This is a per-process brute-force speed bump, reset by restart and
  not shared across replicas.
- Accounts are isolated per execution owner (ADR 0009). The seeded admin is a
  convenience, not a role; session requests only list, inspect, start, and
  control executions where `executions.owner_id = session.UserID`, and their
  stats count only those rows. Foreign-owned execution IDs return `404` so
  accounts cannot probe for each other's runs. `RELAY_API_TOKEN` is the
  operator scope: it sees every execution and starts unowned ones. There is
  still no RBAC, sharing, or per-user audit trail.

### API keys

- Per-account machine credentials are issued from the dashboard (`/api-keys`)
  via `GET`/`POST`/`DELETE /api/v1/auth/api-keys` (ADR 0010). Only dashboard
  sessions may manage keys; API keys and the operator token get `403`.
- A key is a 256-bit random token prefixed `relay_ak_`. The API stores only
  `SHA-256(token)` in `api_keys.key_hash` (unique) plus a short display
  `prefix`; the plaintext token is returned once on creation and never stored
  or listed again.
- Keys carry a name and explicit `expires_at` (1–3650 days, default 90), and
  record best-effort `last_used_at`. Authentication is a hash lookup, so
  revocation deletes the row and takes effect immediately; expired keys are
  rejected and purged by the hourly auth sweep.
- An authenticated API key resolves to a `principal{kind: "api_key"}` with its
  `UserID`; execution scoping (`userScope`) treats it exactly like a session
  for that account, including owning newly started executions. Foreign
  execution IDs return `404`.

### Sessions

- Login generates 32 random bytes from `crypto/rand`, base64url-encodes them
  as the session token, and stores only `SHA-256(token)` in
  `sessions.token_hash`. The plaintext token exists only in the browser
  cookie. Logout deletes the session row, making revocation immediate.
- `SESSION_TTL` (default 24 h) is the sliding idle expiry. When less than half
  of it remains and the session is still valid, `Authenticate` extends
  `expires_at` to `min(now + SESSION_TTL, absolute_expires_at)`.
  `SESSION_ABSOLUTE_TTL` (default 720 h / 30 d) is a hard cap that sliding
  renewal cannot exceed. Expired sessions are rejected and deleted on access,
  and `relayd` also purges expired rows at boot and hourly (see Section 6).

### Transports and authorization

- **Health** (`GET /api/v1/health`), **login** (`POST /api/v1/auth/login`),
  **signup** (`POST /api/v1/auth/signup`, subject to `SIGNUP_ENABLED`), and
  **metrics** (`GET /metrics`) are public. Login returns the token in JSON; it
  does not set a cookie. Metrics are unauthenticated so Prometheus can scrape
  them.
- Every other route, including `/api/v1/auth/me`, `/api/v1/auth/logout`, API-key
  management, and all execution/workflow/stats/chaos routes, requires one of:
  - `Authorization: Bearer <RELAY_API_TOKEN>` compared with constant-time
    compare (deployment operator credential, when configured),
  - `Authorization: Bearer relay_ak_…` resolved by `auth.Service.AuthenticateAPIKey`
    to its owning account (unknown, expired, and revoked keys all return `401`),
    or
  - the `relay_session` cookie validated by `auth.Service.Authenticate`.
- **Execution ownership:** session and API-key principals are scoped to their
  `UserID`. Starting an execution stamps `owner_id`; list and stats queries add
  an owner predicate; get/events/stream/cancel/signal first load the execution
  and return `404` unless it is owned by the caller. The operator bearer token
  is an operator principal with access to all executions. In domains the zero
  UUID means unowned/operator. Idempotency-key lookups and unique indexes are
  scoped per owner (`(owner_id, idempotency_key)` plus a separate partial index
  for unowned rows), so one account reusing another's key gets its own
  execution, never the other account's row. Migration `000005` backfills
  existing rows to the earliest account when any user exists (ADR 0009).
- **Cookie flags:** the Next.js login route sets `HttpOnly`, `SameSite=Lax`,
  `Secure` when `NODE_ENV=production`, `path=/`, and a `maxAge` derived from
  the session's absolute expiry with a 60-second minimum (the API still
  rejects at the absolute expiry). Production therefore must be HTTPS.
- **CSRF defense in depth:** cookies are same-site/Lax, and the Go API rejects
  a cookie-authenticated mutation (`POST`) with `403` when an `Origin` header
  is present and not in `CORS_ORIGINS`. The BFF proxy forwards the cookie but
  not the browser `Origin`; browser mutations go same-origin through Next.js,
  which is protected by the cookie's SameSite policy. Bearer-token requests
  are not subject to the cookie origin check.
- **CORS:** for direct browser clients, `CORS_ORIGINS` controls
  `Access-Control-Allow-Origin` and preflight responses. The dashboard itself
  does not rely on cross-origin API access because the browser talks to its
  own origin's BFF.

### Dashboard BFF routes and pages

- `/api/auth/login` forwards credentials to the Go API, receives the token,
  and sets the first-party cookie; errors are returned in the API envelope.
- `/api/auth/signup` uses the same `exchangeSession` cookie logic against
  `POST /api/v1/auth/signup`; `/signin` and `/signup` share one form component.
- `/api/auth/logout` calls the Go API logout endpoint with the cookie
  (best effort) and always clears the cookie in the browser.
- `/api/relay/[...path]` forwards GET, POST, and DELETE requests to
  `/api/v1/<path>` with the cookie, content-type and request body, returns
  `502` when the API is unreachable, and passes response bodies through
  unchanged. This is what lets SSE stream through and lets the dashboard revoke
  API keys.
- Server components call the Go API directly via `API_URL` with the forwarded
  cookie; client islands use the BFF. Both share endpoint definitions in
  `web/lib/api-shared.ts`. The `(dashboard)` layout checks for a cookie and
  calls `GET /api/v1/auth/me` before rendering; a missing/expired session
  redirects to `/signin`.
- `/api-keys` lists the account's key metadata and provides generate/copy-once
  and revoke controls. The plaintext token exists only in component state
  immediately after creation.
- `/dashboard` keeps `status` and `cursor` in the URL and asks the API for one
  page at a time (`limit=25`); changing a status filter drops the cursor.
  `GET /api/v1/workflows` populates the Start Execution drawer with curated
  Travel Booking/Hello presets plus generic presets for other registered
  workflows. JSON input is validated before posting, and a successful start
  navigates to `/executions/{id}`. Workflow discovery is best-effort so an
  older API without `/workflows` still renders execution history.

## 10. HTTP surface and SSE

`internal/api` uses Go's `net/http` method+pattern router with request-ID,
logging, metrics, and panic-recovery middleware. State-changing endpoints are:

| Method | Path | Behavior |
| --- | --- | --- |
| `POST` | `/api/v1/auth/signup` | Validate, create account + session (`201`; `403` when disabled). |
| `POST` | `/api/v1/executions` | Validate, start execution (`201`), or replay an `Idempotency-Key` (`200`). |
| `POST` | `/api/v1/executions/{id}/cancel` | Append cancel request (`200` with execution). |
| `POST` | `/api/v1/executions/{id}/signals/{name}` | Append signal (`202`). |
| `POST` | `/api/v1/chaos` | Replace chaos settings when `CHAOS_ENABLED` (dev/test). |

Read endpoints list/get executions, workflows, events, stats, health, auth
identity, and chaos configuration (when enabled). Responses use `{"data": ...}`
on success and `{"error": {"code", "message"}}` on failure. Domain errors map
to `400` invalid, `404` not found, `409` duplicate, and unexpected errors are
logged and hidden behind `500`. Request bodies are limited to 1 MiB. Activity
and workflow code is not invoked inline in HTTP handlers.

`GET /api/v1/workflows` returns the registry snapshot sorted by name and
version. `GET /api/v1/executions` is server-filtered and cursor-paginated:

- `status` accepts any lifecycle status or `all`/empty for no filter.
- Session and API-key calls are implicitly filtered to the authenticated
  account's rows; the operator bearer token lists every owner's rows. Cursor
  pages are built from the same filtered set.
- `limit` defaults to 50, must be positive, and is clamped to 200.
- `cursor` is an opaque base64url token containing the last row's
  `(created_at, id)`. The store keyset-filters `(created_at, id) < (cursor
  time, cursor id)` in `(created_at desc, id desc)` order, so concurrent
  inserts or deletes do not shift page boundaries. Zero or malformed cursors
  are rejected with `400`.
- When more rows exist the response includes `"meta":{"nextCursor":"..."}` and
  the `X-Next-Cursor` header; the final page omits both. The dashboard and
  client helpers read the body metadata, while CORS exposes the header and
  allows `Idempotency-Key`.

`POST /api/v1/executions` accepts `Idempotency-Key` (header preferred, JSON
`idempotencyKey` fallback), trimmed and limited to 256 characters. The key is
stored on the execution under owner-scoped partial unique indexes; a retry or
concurrent race by the same owner returns the existing execution with `200`
instead of creating a second run, while another account (or the unowned
operator scope) using the same key gets a separate execution. Keys are not
fingerprinted against the request body; reusing a key for a different
workflow/input returns the original execution for that owner (ADR 0008,
ADR 0009).

### Observability

- **Request IDs:** middleware accepts an incoming `X-Request-Id` only when it
  is 1–128 characters of `[A-Za-z0-9._:-]`; otherwise it generates a UUID. The
  value is set on the response and attached to the request context for request,
  panic, and SSE error logs.
- **Logs:** `LOG_FORMAT=text` (default) or `LOG_FORMAT=json`; invalid values
  fail config load. JSON emits one object per line for log shippers and includes
  `request_id` on request-scoped entries.
- **Prometheus:** `GET /metrics` serves a private registry containing Relay's
  collectors plus the Go runtime collector (not the global default registry).
  Series are:
  - `relay_executions_total{workflow,status}` — terminal outcomes
    (`completed|failed|cancelled`), incremented once after a successful terminal
    append.
  - `relay_tasks_claimed_total{kind}`, `relay_task_duration_seconds{kind}`,
    `relay_task_retries_total{kind}` — recorded by workers.
  - `relay_leases_expired_total` — tasks requeued after lease expiry.
  - `relay_http_requests_total{method,route,status}` and
    `relay_http_request_duration_seconds{method,route,status}` — normalized
    method and bounded route labels (unknown paths collapse to `other`) to
    avoid cardinality blow-up.
- **CORS:** allowed origins receive `Idempotency-Key` in
  `Access-Control-Allow-Headers` and `X-Request-Id` / `X-Next-Cursor` in
  `Access-Control-Expose-Headers`.

### SSE stream

`GET /api/v1/executions/{id}/stream` writes `text/event-stream`:

1. Verify the execution exists and is visible to the caller (owner matches for
   a session; any execution for the operator token).
2. Loop: read the current projection status, query up to 200 events after the
   last sent sequence (`EventsAfter`), write each as `event: event` with JSON
   data, and flush; if no events are available and the status is terminal,
   write `event: end` with the status and return.
3. Otherwise sleep 250 ms (or write a `: keep-alive` comment after 15 s of
   inactivity) and repeat.

A new connection starts from sequence 0, so reconnects replay the full
history and the client deduplicates by `seq`
(`LiveExecution.tsx`). The stream ends only when the execution is terminal.
This is polling-based; a future transport can replace the loop with Postgres
`LISTEN/NOTIFY` behind the same endpoint. On serverless proxies, stream
duration limits can close the connection; EventSource reconnects and replays
safely.

## 11. Persistence schema

Migrations are embedded in `internal/store/postgres/migrations` and applied by
`postgres.Migrate` at `relayd` startup:

- `executions` — projection: UUID PK, nullable `owner_id` FK to `users` with
  `on delete set null` (zero UUID in the domain), workflow name/version,
  status, input, output, error, optional `idempotency_key`, `current_seq`
  (>= 0), timestamps; global indexes on status/created_at plus
  `(created_at desc, id desc)` and `(status, created_at desc, id desc)` for
  keyset pagination (migration `000004`), and owner-scoped indexes
  `(owner_id, created_at desc, id desc)`,
  `(owner_id, status, created_at desc, id desc)`, unique
  `(owner_id, idempotency_key) WHERE owner_id IS NOT NULL`, and unique
  unowned idempotency keys (migration `000005`).
- `events` — append-only history: composite PK `(execution_id, seq)`,
  type, JSONB payload, created_at; FK to executions with cascade delete.
  Immutability is an application invariant (the engine only inserts); it is
  not enforced by database triggers.
- `tasks` — durable queue: UUID PK, execution FK, kind/name/payload/status,
  `visible_at`, lock owner/expiry, `attempt`, `max_attempts`,
  `idempotency_key`, created_at; partial indexes for pending claim order and
  leased expiry.
- `activity_results` — dedup ledger: `idempotency_key` text PK, execution FK,
  created_at; index on execution_id.
- `users` — UUID PK, unique email, argon2id `password_hash`, created_at.
- `sessions` — UUID PK, user FK cascade, unique `token_hash`, user agent,
  timestamps, `expires_at`, `absolute_expires_at`; indexes on user and
  `expires_at`.

Migrations (`000001`–`000005`) are tracked in `schema_migrations` and each
version runs once; there is no database advisory lock around them, which is
one reason the supported deployment is one API instance. There is currently no
event/execution retention, archival, or projection-rebuild job; finished task
rows (hourly reaper, 24 h retention) and expired sessions (hourly relayd
housekeeping) are the only data trimmed automatically.

## 12. Failure modes

| Situation | What happens | Residual limit |
| --- | --- | --- |
| Worker dies while holding a task | Lease expires; reaper sets task `pending`; another worker claims it, with attempt incremented. | Activity body may run again; its idempotency key must make the external effect safe. |
| Worker stalls past lease but is still alive | Another worker may claim the task; heartbeat detects lost lease and stops renewing. | Two executions can overlap; optimistic sequence checks discard stale workflow decisions and `activity_results` keeps one recorded outcome. |
| Transient activity error (including chaos) | Task released with jittered exponential backoff and retried; not recorded as an event. | No event until permanent failure or success. |
| Attempts exhausted | Activity: `ActivityFailed` fact + workflow wake. Workflow/timer task: `WorkflowFailed` terminal record, or `WorkflowCancelled` with the error if cancellation is active. | Workflow can compensate if it handles the activity error. |
| Workflow/activity panic | Worker recovers, logs stack, treats as task failure, retries/exhausts. | A panic after a side effect still requires activity idempotency. |
| Workflow code changed incompatibly | Replay detects mismatch/missing/extra calls or timers and ends in non-deterministic failure. | Version workflows and don't alter in-flight behavior. |
| Concurrent workflow replays | First transaction succeeds; stale append gets `ErrConcurrentUpdate` and is discarded; winner's task re-derives. | Extra workflow tasks can cause redundant replay, not duplicate state. |
| Duplicate fact append | `activity_results` conflict returns `ErrDuplicate`; no second event. | Activity body may already have run; see side-effect contract. |
| Concurrent/retried start with the same Idempotency-Key | Unique partial index rejects the loser; engine/API return the winner's execution (`200` on replay). | Key is global and first-write-wins; no payload fingerprint check. |
| Expired sessions accumulate | Access deletes expired rows immediately; relayd also sweeps at boot and hourly. | A sleeping free instance does not sweep until it wakes. |
| Cancel requested | Durable `WorkflowCancelRequested` + workflow task; new signals are rejected and `WaitForSignal` returns `ErrCancelled` when its mailbox is empty; saga compensates; ends `WorkflowCancelled`. | In-flight activities/timers are awaited, not aborted. |
| Postgres unavailable | Health returns 503; API requests error; worker claim/append loops log and retry on their poll intervals. | No processing until database returns. |
| Render free instance asleep | Tasks/events remain in Postgres; no workers or timers run until the instance wakes. | Deadlines can be missed while asleep; use an always-on instance for real timers. |
| API restart during shutdown | HTTP drain is bounded by `SHUTDOWN_TIMEOUT`; worker goroutines stop claiming and exit after their current handler returns. | The pool wait has no separate timeout, so the platform's kill grace period can end a stuck handler; unreleased tasks recover by lease expiry. |

## 13. Recording-accuracy limits and deliberate tradeoffs

These are current, tested limits; see also [`design-notes.md`](design-notes.md).

- **Sequential replay matching.** The executor pairs the next activity or timer
  record by call index. This works because each call blocks; parallel steps
  (`WaitAll`, `Select`, racing activities) are not implemented. Adding them
  requires matching outcomes by step identity rather than order.
- **Full-history replay on every workflow task.** State is folded from the
  entire event log each time; there is no cached folded state or incremental
  replay. Cost grows roughly linearly with history length (see
  [`benchmarks.md`](benchmarks.md): ~5.6 ms for 1,000 activities on the
  development laptop, including JSON decoding).
- **Unbounded history/execution growth.** Only finished task rows (after 24 h,
  hourly check) and expired sessions (hourly check) are purged. Events and
  executions have no retention or archival policy yet.
- **Idempotency keys are per-owner and permanent.** Creation keys live on the
  execution row with no TTL or cleanup, and there is no request-body hash: a
  repeated key returns the original execution for that owner even if the
  caller intended a different input. Keys are isolated between accounts and
  the unowned operator scope; clients must allocate one key per logical start
  within their own scope.
- **Polling SSE.** One DB query per connected stream every 250 ms while idle;
  LISTEN/NOTIFY is a possible future optimization behind the same endpoint.
- **Signal consumption is not an event.** Mailbox semantics are correct for
  early approvals, but audit/UI cannot show the exact replay step that
  consumed a signal without an explicit `SignalConsumed` design.
- **Single-instance operational state.** Login/signup rate limiting, chaos
  settings, and many operational behaviors are in-memory; embedded migrations
  take no advisory lock. Multiple API replicas need those addressed even though
  the `SKIP LOCKED` queue, optimistic store guards, idempotent start key, and
  housekeeping deletes are already multi-worker/replica safe. Running one
  instance is the supported topology today.
- **Metrics are public.** `GET /metrics` has no auth so a scraper needs no
  credentials; it exposes workflow names/versions only through the bounded
  `workflow` label on terminal counters, not inputs or outputs. Put it behind
  network policy if workflow names are sensitive.
- **Free-tier serverless sleeps.** Render sleeping stops workers/timers and
  Neon may suspend; this affects wall-clock timers but not stored state.
- **Activity timeout is per attempt**, and Go activity contexts are cancelled
  at timeout, but external systems may still complete work after a timeout;
  idempotency remains required.
- **No RBAC, sharing, or audit log.** Accounts are isolated by execution
  ownership, but the seeded admin is not a privileged role and there are no
  teams, execution sharing, email verification, or per-user audit trail.
  Per-account API keys inherit their account's access with no per-key scopes,
  and only dashboard sessions can create or revoke them. The operator bearer
  token is a high-privilege deployment credential that can see every account's
  executions and should remain server-side/CLI-only. Global operational
  surfaces (`/metrics`, `/api/v1/chaos` when enabled, workflow definitions) are
  shared across accounts; leave chaos disabled on public deployments.

## 14. Evidence and verification

- **Property tests:** seeded randomized scenarios for replay determinism,
  idempotency keys, non-determinism detection, signal mailbox FIFO and
  cancellation behavior (`internal/engine/replay_property_test.go`); lifecycle
  transition legality (`status_property_test.go`); and saga reverse
  compensation/error joining (`sdk/saga_property_test.go`).
- **Chaos suite:** real Postgres + worker pool tests
  (`internal/store/postgres/chaos_suite_test.go`, gated by
  `TEST_DATABASE_URL`) covering dead-worker lease recovery, duplicate delivery
  dedup, injected failure retry/backoff, retry exhaustion, heartbeat under
  concurrent workers, delayed timers, cancellation with compensation through
  an injected failure, and late-cancel no-op.
- **Benchmarks:** reproducible engine/Postgres/HTTP benchmarks and recorded
  results in [`benchmarks.md`](benchmarks.md), including environment caveats.
- **Auth and transport checks:** auth/signup/session tests, API middleware and
  observability tests (including request IDs and metrics), dashboard vitest
  tests for presets, graph derivation and list query encoding, and Go CI
  (`.github/workflows/ci.yml`) running `gofmt`, `go vet`, `go test -race ./...`
  against a Postgres service container, an explicit `make test-chaos` step, and
  `go build ./...`, plus a dashboard job running `npm ci`, `npm run typecheck`,
  `npm test`, and `npm run build` in `web/`. Run the dashboard checks locally
  with `cd web && npm test && npm run typecheck && npm run build`.
- **Scale-polish checks:** real-Postgres tests cover filtered keyset pagination
  with timestamp ties, concurrent idempotent starts converging on one execution,
  owner-scoped list/stats/idempotency isolation, expired-session deletion, and
  API-key persistence/revocation/expiry; API auth tests cover foreign-account
  `404`s on every read/mutation/stream route, isolated stats, operator-token
  visibility, per-owner idempotency keys, and per-account API key creation,
  scoping, rejection, and session-only management; `cmd/relayd` tests cover
  JSON logging and the periodic auth-housekeeping loop.
- **Manual demo:** local quickstart in [`README.md`](../README.md); live
  dashboard at <https://relay-five-henna.vercel.app>; optional chaos controls
  require `CHAOS_ENABLED=true` on the API (do not enable on a public
  deployment).

## 15. Decision records

- [ADR 0001](adr/0001-event-sourcing.md) — event log as source of truth
- [ADR 0002](adr/0002-postgres-as-queue.md) — Postgres is the queue before a broker
- [ADR 0003](adr/0003-at-least-once-exactly-once-effects.md) — at-least-once execution, exactly-once effects by idempotency
- [ADR 0004](adr/0004-panic-for-replay-blocking.md) — panic/recover unwinds a blocked replay
- [ADR 0005](adr/0005-timers-as-delayed-tasks.md) — timers are delayed tasks
- [ADR 0006](adr/0006-cancellation-runs-compensation.md) — cancellation runs compensation
- [ADR 0007](adr/0007-auth-sessions-and-bff.md) — own sessions behind a BFF, not an external IdP
- [ADR 0008](adr/0008-pagination-idempotency-housekeeping.md) — keyset pagination, start idempotency, and background housekeeping
- [ADR 0009](adr/0009-execution-ownership.md) — per-account execution ownership and operator scope
- [ADR 0010](adr/0010-per-account-api-keys.md) — dashboard-issued per-account API keys with expiry and revocation
