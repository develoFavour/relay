# Relay

A small, readable **durable execution engine** in Go.

You write a multi-step process as ordinary Go code. Relay records every decision and
outcome in an append-only event log, so if the server crashes halfway through it replays
the log and resumes from the last durable step. Every activity call gets a stable
idempotency key; activities that honor it can make side effects (payments, emails,
provisioning) take effect **once**, even when the activity body runs more than once.

It is built to be understood end to end: a reference implementation of the machinery
behind Temporal, Cadence, and Step Functions, small enough to read in an afternoon.

## Status

Weeks 1–7 are implemented: event-sourced execution, deterministic replay, a
Postgres-backed task queue, worker pool, HTTP API, leases and retries, timers, signals,
sagas, cancellation with compensation, the CLI, the live Next.js dashboard, session
authentication behind a BFF, property tests, a chaos suite, benchmarks, and the
architecture doc. The follow-up polish is also in place: self-serve signup, workflow
discovery with a start-execution drawer, Prometheus metrics with request IDs and JSON
logs, server-side execution filtering with cursor pagination, idempotent starts,
per-account execution isolation, and background session/task housekeeping. Week 8's demo video, written walkthrough and
v0.1.0 tag remain; the live deployment is already up. See [Roadmap](#roadmap).

**Live demo:** dashboard at [relay-five-henna.vercel.app](https://relay-five-henna.vercel.app)
(API at `relay-api-fos6.onrender.com`). All three pieces (Vercel, Render, Neon) run on free
tiers; the Render instance sleeps after inactivity, so the first request can take ~50 s
to wake, and workers and timers do not progress while it is asleep. Durable state remains
in Postgres. Demo credentials are kept out of the repository.

## How it works

```
            ┌──────────────────────────── relayd ────────────────────────────┐
            │                                                                │
 POST ────► │  API ──► CreateExecution ──► tasks ──► Worker pool             │
            │                                        │    │                  │
            │                          workflow task │    │ activity task    │
            │                                        ▼    ▼                  │
            │                                  Engine (replay)               │
            │                                        │                       │
            └────────────────────────────────────────┼───────────────────────┘
                                                     ▼
                                      PostgreSQL: executions · events · tasks
```

1. **Start** writes `ExecutionStarted` and enqueues a workflow task.
2. **A workflow task replays** the workflow function against the event history.
   Recorded activity results are returned as-is; a new activity call becomes an
   `ActivityScheduled` event plus an activity task, and the replay blocks.
3. **An activity task** runs the side effect; its outcome is recorded as
   `ActivityCompleted`, or `ActivityFailed` after a permanent failure or exhausted
   retries, then the workflow is woken.
4. **Replay resumes**: the workflow sees the recorded result and continues. If it
   returns, `WorkflowCompleted` is appended and the execution is done.

The event log is the source of truth; the `executions` row is a projection cache
written in the same transaction as the events.

### Core concepts

| Concept | Meaning |
| --- | --- |
| **Workflow** | Deterministic orchestration code. No I/O, no wall clock, no randomness. |
| **Activity** | A side effect (HTTP call, DB write, charge). At-least-once execution. |
| **Event** | An immutable fact in an execution's history. |
| **Replay** | Re-running workflow code against history to rebuild state. |
| **Idempotency key** | Stable per logical step; lets activities deduplicate retries. |

## Architecture

```
cmd/relayd            wiring, graceful shutdown
cmd/relay-cli         command-line client
internal/
  api                 HTTP handlers + middleware (stdlib router, SSE)
  auth                argon2id passwords, revocable sessions, login limiter
  chaos               in-memory fault injection for demos and tests
  cli                 CLI commands (pure I/O, testable)
  config              environment configuration
  domain              entities, event types, state rules (no dependencies)
  engine              replay, commands, registry, task processing
  metrics             Prometheus registry and metric helpers
  store               persistence port
    postgres          adapter: event store, queue, embedded migrations
    memory            adapter for tests
  worker              task claiming loop, leases, backoff, reaper
sdk                   public authoring surface for workflows/activities
examples/hello        example workflow + activity
examples/travel       saga demo: timer, approval signal, compensation
web/                  Next.js dashboard (server components + live islands + BFF routes)
```

Dependency direction points inward: `api` and `worker` depend on `engine`;
`engine` depends on `store` and the `sdk`; `domain` depends on nothing.

## Quickstart

Requires Go 1.27+ and Docker.

```bash
docker compose up -d db          # Postgres on host port 55433
export RELAY_API_TOKEN=dev-api-token
export ADMIN_EMAIL=admin@relay.local ADMIN_PASSWORD=dev-admin-password
go run ./cmd/relayd             # API + workers on :8080
```

Start a workflow (bearer token shown explicitly for clarity):

```bash
curl -s -X POST localhost:8080/api/v1/executions \
  -H 'content-type: application/json' \
  -H 'Authorization: Bearer dev-api-token' \
  -d '{"workflow":"hello","version":1,"input":{"name":"favour"}}'
```

Then fetch it (the worker pool completes it in milliseconds):

```bash
curl -s -H 'Authorization: Bearer dev-api-token' localhost:8080/api/v1/executions/<id>
curl -s -H 'Authorization: Bearer dev-api-token' localhost:8080/api/v1/executions/<id>/events
```

Without `ADMIN_EMAIL`/`ADMIN_PASSWORD` and `RELAY_API_TOKEN`, the API stays
running, `/api/v1/health` and `/metrics` work, and login has no seeded account
to accept; signup can still create one while `SIGNUP_ENABLED` is true, and
every other route returns `401` without a session or token. See
[Configuration](#configuration).

### Dashboard

The Next.js dashboard renders executions on the server and keeps the detail
page live over SSE:

```bash
cd web
npm install
npm run dev                     # http://localhost:3000
```

- `/` — landing page
- `/docs` — documentation: overview, quickstart, SDK guide, REST API reference,
  environment variables, CLI and current limitations
- `/dashboard` — control plane: the signed-in account's executions, server-filtered and cursor
  paginated with queue stats, plus a Start Execution drawer populated from
  `GET /api/v1/workflows` (curated Travel Booking/Hello presets plus generic
  presets for other registered workflows)
- `/api-keys` — generate, list, and revoke account-scoped API keys; the plaintext
  token is shown once and only its hash is stored
- `/executions/{id}` — live detail: DAG, event timeline, replay scrubber,
  signal/cancel actions, chaos controls

It reads the API server-side from `API_URL`, defaulting to `http://localhost:8080`.
Server components call the Go API directly and forward the incoming session
cookie; browser islands, actions and SSE use same-origin BFF route handlers
(`/api/relay/*`, `/api/auth/login`, `/api/auth/signup`, `/api/auth/logout`). The
browser never needs to know the API origin or hold a bearer token.

The control plane is gated by a real session: `/signin` posts to
`/api/auth/login`, which exchanges credentials at the Go API for a session token
stored in a first-party `HttpOnly`, `SameSite=Lax` cookie (`relay_session`,
`Secure` in production). `/signup` uses the same form and cookie exchange via
`/api/auth/signup`; self-serve registration is enabled by default and can be
closed with `SIGNUP_ENABLED=false`. Sessions slide on activity and are
hard-capped by `SESSION_ABSOLUTE_TTL`; logout revokes the database session and
clears the cookie, and `relayd` sweeps expired sessions and API keys hourly.

Machine clients (CLI, scripts, backend services) should use a dashboard-issued
**account API key**. Open `/api-keys`, name the key, pick an expiry (30, 90, or
365 days), and copy the `relay_ak_…` token once when it is shown. Relay stores
only its SHA-256 hash and a short display prefix. Send it as
`Authorization: Bearer relay_ak_…`; it authenticates as its owning account and
can only read or control that account's executions. Expired, revoked, and
unknown keys return `401`; revoking in the dashboard takes effect immediately.
Key management itself requires a dashboard session (API keys and the operator
token get `403`). The deployment-wide `RELAY_API_TOKEN` remains the operator
credential for bootstrap and operations; see [ADR 0010](docs/adr/0010-per-account-api-keys.md).

Dashboard accounts are isolated per owner: a session only lists, starts, and
controls executions it owns, and its stats count only its own work. Other
accounts' execution IDs return `404`, and idempotency keys are scoped per
owner so reusing a key never returns another account's execution. The operator
bearer token (`RELAY_API_TOKEN`) spans every execution and starts unowned ones.
Legacy rows from before migration `000005` are assigned to the earliest account
when one exists.

## API

| Method | Path | Purpose |
| --- | --- | --- |
| `GET`  | `/metrics` | Prometheus metrics (public, not authenticated) |
| `GET`  | `/api/v1/health` | Liveness + database reachability |
| `POST` | `/api/v1/auth/login` | Exchange email/password for a session token |
| `POST` | `/api/v1/auth/signup` | Create an account and session (`SIGNUP_ENABLED`, default on) |
| `POST` | `/api/v1/auth/logout` | Revoke the current session |
| `GET`  | `/api/v1/auth/me` | Current principal (session, API key, or operator token) |
| `GET`  | `/api/v1/auth/api-keys` | List the session account's API keys (metadata only) |
| `POST` | `/api/v1/auth/api-keys` | Issue an account API key; returns the token once |
| `DELETE` | `/api/v1/auth/api-keys/{id}` | Revoke one of the session account's API keys |
| `GET`  | `/api/v1/workflows` | Registered workflow names and versions |
| `POST` | `/api/v1/executions` | Start an execution; optional `Idempotency-Key` header (scoped per owner) |
| `GET`  | `/api/v1/executions` | List executions with `status`, `limit`, and cursor pagination (account-scoped) |
| `GET`  | `/api/v1/executions/{id}` | Execution status + output |
| `GET`  | `/api/v1/executions/{id}/events` | Full event history |
| `POST` | `/api/v1/executions/{id}/cancel` | Cancel an execution |
| `POST` | `/api/v1/executions/{id}/signals/{name}` | Send a signal (JSON payload) |
| `GET`  | `/api/v1/executions/{id}/stream` | Live event stream (SSE) |
| `GET`  | `/api/v1/stats` | Execution and queue counts |
| `GET`  | `/api/v1/chaos` | Current chaos configuration (when enabled) |
| `POST` | `/api/v1/chaos` | Inject failures/latency (when enabled) |

`GET /api/v1/health`, `POST /api/v1/auth/login`, `POST /api/v1/auth/signup`
(respecting `SIGNUP_ENABLED`), and `GET /metrics` are public. Every other route
requires a dashboard session cookie (`relay_session`), a per-account API key,
or the deployment operator token, all sent as `Authorization: Bearer …`.
Cookie-authenticated mutations that present an `Origin` header outside
`CORS_ORIGINS` are rejected with `403`; bearer requests are exempt from the
cookie origin check. Session and API-key callers only see and control
executions owned by their account (foreign IDs return `404`); the operator
token spans every execution and starts unowned ones. Key management endpoints
accept only dashboard sessions.

Responses use a consistent envelope: `{"data": ...}` on success and
`{"error": {"code": "...", "message": "..."}}` on failure. When more executions
exist, the list endpoint adds `"meta": {"nextCursor": "..."}` and the
`X-Next-Cursor` response header. Every response carries `X-Request-Id`; an
incoming ID is reused only when it is 1–128 characters from `[A-Za-z0-9._:-]`.
Set `LOG_FORMAT=json` on `relayd` to emit one structured JSON object per log
line with `request_id` on request-scoped logs.

## CLI

`relay-cli` talks to a running API:

```bash
go run ./cmd/relay-cli start -workflow hello -version 1 -input '{"name":"favour"}'
go run ./cmd/relay-cli get <id>
go run ./cmd/relay-cli events <id>
go run ./cmd/relay-cli watch <id>            # live SSE stream
go run ./cmd/relay-cli signal <id> approval '{"approved":true}'
go run ./cmd/relay-cli cancel <id> "no longer needed"
go run ./cmd/relay-cli list
go run ./cmd/relay-cli health
```

The API URL defaults to `$RELAY_API_URL` or `http://localhost:8080` and can be
overridden with `-api URL`. When the API requires authentication, export
`RELAY_API_TOKEN` to a dashboard-issued account API key (recommended) or the
deployment operator token; the CLI sends it as a bearer token.

## Configuration

All environment variables have defaults; `.env.example` lists a working local
set. `relayd` does **not** load `.env` automatically — export the variables in
your shell or platform settings.

| Variable | Default |
| --- | --- |
| `HTTP_ADDR` | `:8080` (`:$PORT` when `PORT` is set) |
| `DATABASE_URL` | `postgres://relay:relay@localhost:55433/relay?sslmode=disable` |
| `WORKER_COUNT` | `4` |
| `LEASE_DURATION` | `30s` |
| `POLL_INTERVAL` | `500ms` |
| `ACTIVITY_TIMEOUT` | `30s` |
| `SHUTDOWN_TIMEOUT` | `10s` |
| `LOG_LEVEL` | `info` |
| `LOG_FORMAT` | `text` (`json` for structured logs) |
| `CORS_ORIGINS` | `http://localhost:3000` |
| `CHAOS_ENABLED` | `false` |
| `RELAY_API_TOKEN` | _(empty: operator bearer auth disabled; account API keys are managed in the dashboard)_ |
| `ADMIN_EMAIL` | _(empty: no admin seeded)_ |
| `ADMIN_PASSWORD` | _(empty: no admin seeded)_ |
| `SIGNUP_ENABLED` | `true` (set `false` to close self-serve signup) |
| `SESSION_TTL` | `24h` |
| `SESSION_ABSOLUTE_TTL` | `720h` |

With no admin seeded and no `RELAY_API_TOKEN`, every route except health, login,
signup (when enabled), and metrics is locked; login has no seeded account to
authenticate unless someone signs up. `CHAOS_ENABLED` exposes destructive test
controls behind auth; leave it off on public deployments. With the default
`SIGNUP_ENABLED=true`, anyone who can reach the API can create an account, so
set it to `false` for a private deployment.

## Deployment

The API ships as a single Docker image from the root `Dockerfile` (static
binary on distroless); the dashboard deploys to Vercel with one server-side
`API_URL` variable. [docs/deployment.md](docs/deployment.md) walks through the
live free-tier topology (Neon Postgres, Render for `relayd`, Vercel for the
dashboard), a Fly.io alternative, post-deploy checks, rotation, and the
free-tier sleep limits.

## Testing

```bash
# Unit, property, engine/SDK and in-memory adapter tests:
go test ./...                                        # Postgres tests skip without TEST_DATABASE_URL

# Real Postgres integration + chaos suite + benchmarks:
docker compose up -d db
$env:TEST_DATABASE_URL="postgres://relay:relay@localhost:55433/relay?sslmode=disable"   # PowerShell
go test ./...                                        # includes Postgres adapter + chaos suite
go test -count=1 -v -run Chaos ./internal/store/postgres          # chaos suite only
go test ./internal/engine -run '^$' -bench . -benchmem -benchtime=1s -count=3
go test ./internal/store/postgres -run '^$' -bench . -benchmem -benchtime=1s -count=3
```

On Linux/macOS use `export TEST_DATABASE_URL=...`; `make test-chaos` and
`make bench` wrap the same commands. `TEST_DATABASE_URL` gates the real-Postgres
integration tests, chaos suite, and DB benchmarks. Their fixtures migrate and
truncate the tables, so do not point them at a shared or live database, and
stop any local `relayd` using that database first because its running workers
can steal tasks the chaos tests expect to claim. Property tests and the chaos
suite are described in
[docs/architecture.md](docs/architecture.md#14-evidence-and-verification), and
measured benchmark results and caveats are in [docs/benchmarks.md](docs/benchmarks.md).

```bash
# Dashboard unit tests, typecheck and production build:
cd web
npm test
npm run typecheck
npm run build
```

CI (`.github/workflows/ci.yml`) runs two jobs on every push/PR. The Go job
runs `gofmt`, `go vet`, `go test -race ./...` (including the real-Postgres
integration tests) against a Postgres service container, then the chaos suite
explicitly via `make test-chaos`, and `go build ./...`. The dashboard job runs
`npm ci`, `npm run typecheck`, `npm test`, and `npm run build` in `web/`.

> Windows note: `go test -race` needs cgo and a C toolchain. Without one, run plain
> `go test ./...`; CI (Linux) runs the race detector.

## Design decisions

- [ADR 0001](docs/adr/0001-event-sourcing.md) — the event log is the source of truth
- [ADR 0002](docs/adr/0002-postgres-as-queue.md) — Postgres is the queue before any broker
- [ADR 0003](docs/adr/0003-at-least-once-exactly-once-effects.md) — at-least-once execution, exactly-once effects
- [ADR 0004](docs/adr/0004-panic-for-replay-blocking.md) — panic/recover unwinds a blocked replay
- [ADR 0005](docs/adr/0005-timers-as-delayed-tasks.md) — timers are delayed tasks on the queue
- [ADR 0006](docs/adr/0006-cancellation-runs-compensation.md) — cancellation runs compensation
- [ADR 0007](docs/adr/0007-auth-sessions-and-bff.md) — own sessions behind a BFF, not an external IdP
- [ADR 0008](docs/adr/0008-pagination-idempotency-housekeeping.md) — keyset pagination, start idempotency, and housekeeping
- [ADR 0009](docs/adr/0009-execution-ownership.md) — per-account execution ownership and operator scope
- [ADR 0010](docs/adr/0010-per-account-api-keys.md) — dashboard-issued per-account API keys with expiry and revocation

## Roadmap

- [x] **Week 1** — domain model, event store, deterministic replay, task queue, worker pool, HTTP API
- [x] **Week 2** — lease heartbeats, retry backoff with jitter, activity result deduplication, cancellation
- [x] **Week 3** — durable timers, signals, sagas/compensation
- [x] **Week 4** — polished Go SDK, SSE stream, CLI
- [x] **Week 5** — dashboard: executions list, DAG, live event timeline, actions
- [x] **Week 6** — cancellation with compensation, replay scrubber, chaos controls, metrics
- [x] **Week 7** — property tests, chaos suite, benchmarks, production architecture doc
- [x] **Post-Week 7** — self-serve signup, workflow start UI, Prometheus metrics and structured logs, cursor pagination, idempotent starts, per-account execution isolation, background housekeeping, dashboard-issued per-account API keys
- [ ] **Week 8** — demo video, written walkthrough, v0.1.0 tag (live deployment complete)

## License

[MIT](LICENSE)
