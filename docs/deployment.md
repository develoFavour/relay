# Deploying Relay

Relay deploys as three small pieces, all on free tiers in the live setup:

| Piece | Platform | Live example | Key settings |
| --- | --- | --- | --- |
| Dashboard | Vercel (Next.js) | <https://relay-five-henna.vercel.app> | Root Directory `web`, server-side `API_URL` |
| API + workers | Render (Docker Web Service) | `https://relay-api-fos6.onrender.com` | Root `Dockerfile`, health check `/api/v1/health`, secrets below |
| Database | Neon PostgreSQL | project `relay` (AWS `us-east-2`, free tier) | Direct (non-pooler) TLS `DATABASE_URL` |

This guide describes that Render-first topology and a Fly.io alternative. Real
secret values are never committed; set them in the platform dashboards or
local environment.

## Topology

```
 Browser
   │
   │  page/SSR + same-origin BFF calls
   ▼
 Vercel: Next.js dashboard
   │  server components: API_URL + forwarded relay_session cookie
   │  browser islands: /api/relay/*, /api/auth/login, /api/auth/signup, /api/auth/logout
   ▼
 Render (or Fly): relayd, one Docker image
   │  migrations -> HTTP API + worker pool in one long-lived process
   │  DATABASE_URL over TLS
   ▼
 Neon: PostgreSQL (executions, events, tasks, activity_results, users, sessions)
```

- The **dashboard** is server-rendered on Vercel. Server components call the Go
  API directly using the server-side `API_URL` and forwarded session cookie.
  Browser islands, mutations and SSE go through the dashboard's same-origin BFF
  route handlers; the API origin and bearer token are not exposed to browser
  JavaScript. `API_URL` stays server-side.
- **relayd** builds from the repository [`Dockerfile`](../Dockerfile): a static
  binary on distroless. It runs embedded migrations, the HTTP API, and the
  worker pool in one process. It must be a **long-running instance** (not a
  request-scoped function) because workers poll the task queue and fire timers.
- **Postgres** stores all durable state. Nothing essential lives only in
  process memory.

### Free-tier behavior you must account for

- **Render free web instances sleep after inactivity**, and sleeping stops the
  worker pool with the HTTP server. Execution rows, events, queued tasks and
  timers stay in Postgres, and the worker resumes when the instance wakes, but
  nothing fires while it is asleep. A wake-up can take about 50 seconds. Expect
  a timer whose deadline passed during sleep to fire after wake-up, not on time.
  Use a paid always-on instance (or the Fly alternative below with machines
  kept running) when wall-clock progress while nobody is visiting matters.
- **Neon's free tier suspends idle computes.** The first query after suspension
  takes a moment; the API health check warms it.
- The free-tier topology is suitable for a demo and portfolio deployment, not
  for always-on deadlines. The execution, replay and queue behavior itself is
  unaffected; only wall-clock processing pauses while asleep.

## 1. Create the database (Neon)

1. Create a project at [neon.tech](https://neon.tech) in a region close to
   where the API will run. The live project uses AWS `us-east-2` (Ohio).
2. Copy the **direct** (non-pooled) connection string — it has no `-pooler` in
   the host name. Append `sslmode=require` if it is missing:

   ```
   postgresql://USER:PASSWORD@ep-xxxx.region.aws.neon.tech/neondb?sslmode=require
   ```

3. Keep it for the API's `DATABASE_URL`. Migrations (`000001`–`000005`) are
   embedded in `relayd` and run automatically on boot, tracked in
   `schema_migrations`; there is no separate migration step. Do not run two API
   instances against a fresh database at the same time because migrations take
   no advisory lock.

## 2. Deploy the API on Render (live topology)

1. On [Render](https://render.com), create a **Web Service** from this GitHub
   repository with **Runtime: Docker** and the root [`Dockerfile`](../Dockerfile).
   Set the health check path to `/api/v1/health`. `HTTP_ADDR` defaults to
   `:$PORT` when the platform sets `PORT`, otherwise `:8080`.
2. Set these environment variables (secrets are stored only in Render):

   | Variable | Value |
   | --- | --- |
   | `DATABASE_URL` | Direct Neon TLS connection string |
   | `ADMIN_EMAIL` | Admin sign-in email |
   | `ADMIN_PASSWORD` | Admin password generated with `openssl rand -hex 32` |
   | `RELAY_API_TOKEN` | Deployment operator bearer token generated with `openssl rand -hex 32` (per-account API keys are issued in the dashboard) |

   Optional: `WORKER_COUNT` (default `4`), `LEASE_DURATION` (`30s`),
   `POLL_INTERVAL` (`500ms`), `ACTIVITY_TIMEOUT` (`30s`), `SHUTDOWN_TIMEOUT`
   (`10s`), `LOG_LEVEL` (`info`), `LOG_FORMAT` (`text`; set `json` for
   structured logs), `CORS_ORIGINS` (default `http://localhost:3000`; the
   dashboard's BFF does not need it), `SIGNUP_ENABLED` (default `true`; set
   `false` to close public registration on a private deployment),
   `SESSION_TTL` (`24h`), `SESSION_ABSOLUTE_TTL` (`720h`). Do **not** set
   `CHAOS_ENABLED=true` on a public deployment.
3. Deploy, then verify health, auth, metrics, and migrations:

   ```bash
   curl -s https://<service>.onrender.com/api/v1/health
   # {"data":{"status":"ok"}}
   curl -s -o /dev/null -w "%{http_code}\n" https://<service>.onrender.com/api/v1/executions
   # 401 — no credentials
   curl -s -o /dev/null -w "%{http_code}\n" https://<service>.onrender.com/metrics
   # 200 — public Prometheus text
   curl -s https://<service>.onrender.com/api/v1/workflows \
     -H "Authorization: Bearer $RELAY_API_TOKEN"
   # {"data":[{"name":"hello","version":1},...]}
   ```

   On the free tier, the first call after inactivity may take ~50 s. The API
   seeds the admin account from `ADMIN_EMAIL`/`ADMIN_PASSWORD` on boot
   (`EnsureUser` is idempotent and does not overwrite an existing password),
   applies migrations including `000004` (execution idempotency key and pagination
   indexes), `000005` (per-account `owner_id`, backfilled to the earliest
   account when one exists), and `000006` (`api_keys` for dashboard-issued
   account credentials), and starts the hourly auth-purge goroutine for expired
   sessions and API keys.

### Alternative: Fly.io (always-on)

If timers must fire unattended, Fly supports keeping one small machine running.
Install [flyctl](https://fly.io/docs/flyctl/install/), then `fly auth login`.

```bash
fly launch --dockerfile Dockerfile --no-deploy
```

Adjust the generated `fly.toml` so the machine never stops:

```toml
app = "relay-api-yourname"     # globally unique
primary_region = "iad"         # pick a region near Neon

[build]
  dockerfile = "Dockerfile"

[http_service]
  internal_port = 8080
  force_https = true
  auto_stop_machines = "off"
  auto_start_machines = true
  min_machines_running = 1

[[http_service.checks]]
  interval = "15s"
  timeout = "2s"
  grace_period = "5s"
  method = "GET"
  path = "/api/v1/health"
```

```bash
# Generate each secret separately; never reuse one value for both.
openssl rand -hex 32

fly secrets set \
  DATABASE_URL="postgresql://...neon.tech/neondb?sslmode=require" \
  ADMIN_EMAIL="admin@yourdomain.dev" \
  ADMIN_PASSWORD="<generated secret>" \
  RELAY_API_TOKEN="<generated secret>"
fly deploy
curl -s https://relay-api-yourname.fly.dev/api/v1/health
```

The same auth checks apply. Check current Fly pricing — always-on shared-CPU
machines may require a small paid plan.

## 3. Deploy the dashboard on Vercel

1. Import the GitHub repository on [vercel.com](https://vercel.com).
2. Set **Root Directory** to `web`. Framework detection picks Next.js; no build
   command overrides are needed (`npm run build`).
3. Add a **Production** environment variable:

   | Name | Value |
   | --- | --- |
   | `API_URL` | The API base URL, for example `https://relay-api-fos6.onrender.com` |

   No `NEXT_PUBLIC_*` variable is needed: the browser only talks to its own
   origin's BFF routes, and `API_URL` stays server-side.
4. Deploy, then open `https://<project>.vercel.app/dashboard`. With no session
   you are redirected to `/signin`; sign in with `ADMIN_EMAIL` /
   `ADMIN_PASSWORD`, or create an account at `/signup` when the API allows
   signup. The `(dashboard)` layout validates the session against
   `GET /api/v1/auth/me` on the server.

The session cookie is `HttpOnly`, `SameSite=Lax`, and `Secure` in production
(`NODE_ENV=production`), so the dashboard must be served over HTTPS — Vercel
does this by default. Login and signup share the BFF cookie exchange and are
rate-limited per email in-process (5 attempts in a rolling 15-minute window;
successful authentication resets the matching bucket).

## 4. Verify the CLI against production

```bash
export RELAY_API_URL=https://relay-api-fos6.onrender.com
export RELAY_API_TOKEN=<the token set on Render>

go run ./cmd/relay-cli health
go run ./cmd/relay-cli start -workflow hello -version 1 -input '{"name":"prod"}'
go run ./cmd/relay-cli watch <id>
```

Allow for a cold start on the first call. The CLI sends the token as
`Authorization: Bearer ...`.

## 5. Local Docker check

The same image runs locally:

```bash
docker build -t relay-api .
docker run --rm -p 8080:8080 \
  --add-host=host.docker.internal:host-gateway \
  -e DATABASE_URL="postgres://relay:relay@host.docker.internal:55433/relay?sslmode=disable" \
  -e ADMIN_EMAIL="admin@relay.local" \
  -e ADMIN_PASSWORD="dev-admin-password" \
  -e RELAY_API_TOKEN="dev-api-token" \
  relay-api
```

`host.docker.internal:55433` reaches the `docker compose` Postgres from a
container on Docker Desktop. On Linux, `--add-host=host.docker.internal:host-gateway`
provides the same name; otherwise use a reachable host/database network.

## Operational notes and limits

- **One API instance.** The queue (`FOR UPDATE SKIP LOCKED` + leases) supports
  concurrent workers and is multi-worker safe, and optimistic sequence guards
  protect event appends. Creation idempotency, keyset pagination, and
  housekeeping deletes are database-backed, so those are safe across replicas.
  However migrations take no advisory lock, and the chaos controller plus the
  login/signup rate limiters live in memory. One `relayd` instance is the
  supported topology today; multiple replicas need those addressed first.
- **SSE and serverless timeouts.** The event stream sends the full history,
  then tails new events until the execution is terminal. A reconnect replays
  from sequence 0, and the client ignores duplicate sequence numbers (plus
  reconciles the projection when the stream ends), so reconnects through a
  proxy or function-duration limit are safe. Keep the API reachable over plain
  HTTP streaming (Render/Fly are); the BFF passes the SSE body through.
- **Rotating the admin password.** `EnsureUser` only creates the account on
  first boot; changing `ADMIN_PASSWORD` later does not overwrite the existing
  hash. Delete the user row in Neon (this cascades sessions), set a new
  `ADMIN_PASSWORD`, and restart/redeploy the API:

  ```sql
  delete from users where email = 'admin@yourdomain.dev';
  ```

  Existing dashboard sessions stop working as soon as the row is deleted.
  Executions owned by that user have `owner_id` set to `NULL` by the foreign
  key, so they remain only in the operator bearer-token scope and disappear
  from dashboard sessions; delete those executions first if you want them
  removed.
- **Rotating the operator token.** Update `RELAY_API_TOKEN` in Render's
  environment settings (redeploy/restart), then update any operator scripts and
  the CLI environment. The Vercel dashboard does not store the bearer token; it
  uses the session cookie. Per-account API keys are independent of this
  variable: issue them under `/api-keys` in the dashboard (the token is shown
  once), and revoke or rotate one key without touching other clients or the
  operator credential. Expired and revoked keys return `401`; keys belong to
  their account's execution scope and cannot manage other keys.
- **Session expiry and cleanup.** Sessions survive API restarts because they
  live in Postgres. Sliding expiry renews when less than half of `SESSION_TTL`
  remains, capped by `SESSION_ABSOLUTE_TTL`; expired sessions are rejected and
  deleted on access. `relayd` also deletes expired rows at boot and hourly; the
  sweep only runs while the instance is awake.
- **Self-serve signup is on by default.** `SIGNUP_ENABLED=true` lets anyone
  who can reach the API create an account and session. Set
  `SIGNUP_ENABLED=false` on a private deployment; `/signup` will surface the
  API's `403` error. Each account is isolated by execution ownership
  (`owner_id`, migration `000005`): sessions only list, inspect, start, and
  control their own executions, and their stats are owner-scoped. The seeded
  admin is also a normal account; the operator token is the deployment-wide
  credential that can see every execution and start unowned runs, while
  dashboard-issued API keys act as their owning account and can be revoked
  individually. Legacy executions created before migration `000005` are
  assigned to the earliest account when one exists (otherwise they remain
  unowned and visible only to the operator token). There is no email
  verification, role model, per-key permission scope, or execution sharing.
  Signup is rate-limited per email in memory (5 attempts per 15 minutes,
  separate from login buckets).
- **Observability.** `GET /metrics` is public and serves Prometheus text for
  execution outcomes, task claims/durations/retries, lease expiries, and HTTP
  request counts/latencies. Every response carries `X-Request-Id`; set
  `LOG_FORMAT=json` to emit structured logs with `request_id` for log
  shippers. Metrics labels carry workflow names, task kinds, methods, routes,
  and statuses — not execution inputs or outputs; avoid secrets in workflow
  names.
- **Neon cold starts.** Neon's free tier suspends idle computes; the first
  query after suspension takes a moment. Combined with Render sleep, the first
  dashboard/API action can take roughly a minute. Opening the dashboard (or
  calling `/api/v1/health`) wakes the system.
- **Chaos controls are for local/demo use.** When `CHAOS_ENABLED=true`, the
  authenticated chaos endpoints can fail/delay activities. The controller is
  in-memory per instance and resets on restart. Do not enable it on a public
  deployment; the automated resilience suite runs locally/CI against
  `TEST_DATABASE_URL` instead. To try chaos in the dashboard locally, run
  `relayd` with `CHAOS_ENABLED=true` and configure it from the detail page.
- **No event retention yet.** The task reaper purges finished task rows after
  24h and the background housekeeping purges expired sessions hourly, but event
  history and execution rows (including their creation idempotency keys) are
  kept. Minimal list requests use cursor pagination (`?status=&limit=&cursor=`)
  so the dashboard never loads the entire history at once. See
  [`architecture.md`](architecture.md#13-recording-accuracy-limits-and-deliberate-tradeoffs).
- **Costs.** The live setup fits free tiers for a demo: Neon free project,
  Render free web service (sleeps when idle), and Vercel Hobby. An always-on
  API machine may require a small paid plan.
