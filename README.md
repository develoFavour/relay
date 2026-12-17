# Relay

A small, readable **durable execution engine** in Go.

You write a multi-step process as ordinary Go code. Relay records every decision in an
append-only event log, so if the server crashes halfway through, it replays the log and
resumes exactly where it left off. Idempotency keys make side effects (payments, emails,
provisioning) take effect **once**, even when execution happens more than once.

It is built to be understood end to end: a reference implementation of the machinery
behind Temporal, Cadence, and Step Functions, small enough to read in an afternoon.

## Status

Week 1 foundation: event-sourced execution, deterministic replay, a Postgres-backed task
queue, worker pool, HTTP API, and an example workflow. Weeks 2–6 added leases and retries,
timers, signals, sagas, cancellation with compensation, the CLI, the live Next.js dashboard,
and session authentication behind a BFF proxy. See [Roadmap](#roadmap).

**Live demo:** dashboard at [relay-five-henna.vercel.app](https://relay-five-henna.vercel.app)
(API at `relay-api-fos6.onrender.com`). Both run on free tiers; the Render instance
sleeps after inactivity, so the first request can take ~50 s to wake. Demo
credentials are kept out of the repository.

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
3. **An activity task** runs the side effect and records `ActivityCompleted` or
   `ActivityFailed`, then wakes the workflow.
4. **Replay resumes**: the workflow sees the recorded result and continues. If it
   returns, `WorkflowCompleted` is appended and the execution is done.

The event log is the source of truth; the `executions` row is a projection that can be
rebuilt from it.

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
  cli                 CLI commands (pure I/O, testable)
  config              environment configuration
  domain              entities, event types, state rules (no dependencies)
  engine              replay, commands, registry, task processing
  store               persistence port
    postgres          adapter: event store, queue, embedded migrations
    memory            adapter for tests
  worker              task claiming loop, leases, backoff, reaper
sdk                   public authoring surface for workflows/activities
examples/hello        example workflow + activity
examples/travel       saga demo: timer, approval signal, compensation
web/                  Next.js dashboard (server-rendered pages + live islands)
```

Dependency direction points inward: `api` and `worker` depend on `engine`;
`engine` depends on `store` and the `sdk`; `domain` depends on nothing.

## Quickstart

Requires Go 1.27+ and Docker.

```bash
docker compose up -d db          # Postgres on host port 55433
go run ./cmd/relayd             # API + workers on :8080
```

Start a workflow:

```bash
curl -s -X POST localhost:8080/api/v1/executions \
  -H 'content-type: application/json' \
  -d '{"workflow":"hello","version":1,"input":{"name":"favour"}}'
```

Then fetch it (the worker pool completes it in milliseconds):

```bash
curl -s localhost:8080/api/v1/executions/<id>
curl -s localhost:8080/api/v1/executions/<id>/events
```

### Dashboard

The Next.js dashboard renders executions on the server and keeps the detail
page live over SSE:

```bash
cd web
npm install
npm run dev                     # http://localhost:3000
```

- `/` — landing page
- `/dashboard` — control plane: executions list, status filters, queue stats
- `/executions/{id}` — live detail: DAG, event timeline, replay scrubber,
  signal/cancel actions, chaos controls

It reads the API from `API_URL`, defaulting to `http://localhost:8080`.
Every API call goes through the dashboard's same-origin BFF proxy
(`/api/relay/*`), which forwards the session cookie to the Go API; the API
never has to be reachable from the browser.

The control plane is gated by a real session: `/signin` exchanges the seeded
admin credentials for a session token stored in an HttpOnly cookie
(`relay_session`). The session slides on activity and expires absolutely after
`SESSION_ABSOLUTE_TTL`. Machine clients (CLI, scripts) authenticate with
`Authorization: Bearer $RELAY_API_TOKEN` instead.

## API

| Method | Path | Purpose |
| --- | --- | --- |
| `GET`  | `/api/v1/health` | Liveness + database reachability |
| `POST` | `/api/v1/auth/login` | Exchange email/password for a session token |
| `POST` | `/api/v1/auth/logout` | Revoke the current session |
| `GET`  | `/api/v1/auth/me` | Current principal (session or token) |
| `POST` | `/api/v1/executions` | Start an execution |
| `GET`  | `/api/v1/executions` | List recent executions |
| `GET`  | `/api/v1/executions/{id}` | Execution status + output |
| `GET`  | `/api/v1/executions/{id}/events` | Full event history |
| `POST` | `/api/v1/executions/{id}/cancel` | Cancel an execution |
| `POST` | `/api/v1/executions/{id}/signals/{name}` | Send a signal (JSON payload) |
| `GET`  | `/api/v1/executions/{id}/stream` | Live event stream (SSE) |
| `GET`  | `/api/v1/stats` | Execution and queue counts |
| `GET`  | `/api/v1/chaos` | Current chaos configuration (when enabled) |
| `POST` | `/api/v1/chaos` | Inject failures/latency (when enabled) |

All requests except `/api/v1/health` and `/api/v1/auth/login` require either a
session cookie (`relay_session`) or `Authorization: Bearer $RELAY_API_TOKEN`.
Cookie-authenticated mutations from an `Origin` outside `CORS_ORIGINS` are
rejected with `403`.

Responses use a consistent envelope: `{"data": ...}` on success and
`{"error": {"code": "...", "message": "..."}}` on failure.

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
`RELAY_API_TOKEN`; the CLI sends it as a bearer token.

## Configuration

All environment variables are optional for local development; see `.env.example`.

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
| `CORS_ORIGINS` | `http://localhost:3000` |
| `CHAOS_ENABLED` | `false` |
| `RELAY_API_TOKEN` | _(empty: bearer auth disabled)_ |
| `ADMIN_EMAIL` | _(empty: no admin seeded)_ |
| `ADMIN_PASSWORD` | _(empty: no admin seeded)_ |
| `SESSION_TTL` | `24h` |
| `SESSION_ABSOLUTE_TTL` | `720h` |

## Deployment

The API ships as a single Docker image from the root `Dockerfile` (static
binary on distroless); the dashboard deploys to Vercel with one server-side
`API_URL` variable. [docs/deployment.md](docs/deployment.md) walks through a
free-tier setup: Neon Postgres, Fly.io (or Render) for `relayd`, and Vercel
for the dashboard, plus post-deploy checks and operational limits.

## Testing

```bash
go test ./...                                        # unit + in-memory tests

# Integration tests against real Postgres:
docker compose up -d db
$env:TEST_DATABASE_URL="postgres://relay:relay@localhost:55433/relay?sslmode=disable"   # PowerShell
go test ./...
```

`TEST_DATABASE_URL` gates the Postgres adapter tests; without it they skip.
CI runs the suite with the race detector against a Postgres service container.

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

## Roadmap

- [x] **Week 1** — domain model, event store, deterministic replay, task queue, worker pool, HTTP API
- [x] **Week 2** — lease heartbeats, retry backoff with jitter, activity result deduplication, cancellation
- [x] **Week 3** — durable timers, signals, sagas/compensation
- [x] **Week 4** — polished Go SDK, SSE stream, CLI
- [x] **Week 5** — dashboard: executions list, DAG, live event timeline, actions
- [x] **Week 6** — cancellation with compensation, replay scrubber, chaos controls, metrics
- [ ] **Week 7** — benchmarks, chaos suite, property tests, architecture doc
- [ ] **Week 8** — deployment, demo video, write-up

## License

[MIT](LICENSE)
