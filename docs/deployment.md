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
   │  browser islands: /api/relay/*, /api/auth/login, /api/auth/logout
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

3. Keep it for the API's `DATABASE_URL`. Migrations (`000001`–`000003`) are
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
   | `ADMIN_PASSWORD` | Long random admin password |
   | `RELAY_API_TOKEN` | Long random token for CLI/scripts |

   Optional: `WORKER_COUNT` (default `4`), `LEASE_DURATION` (`30s`),
   `POLL_INTERVAL` (`500ms`), `ACTIVITY_TIMEOUT` (`30s`), `SHUTDOWN_TIMEOUT`
   (`10s`), `LOG_LEVEL` (`info`), `CORS_ORIGINS` (default
   `http://localhost:3000`; the dashboard's BFF does not need it),
   `SESSION_TTL` (`24h`), `SESSION_ABSOLUTE_TTL` (`720h`). Do **not** set
   `CHAOS_ENABLED=true` on a public deployment.
3. Deploy, then verify health and auth:

   ```bash
   curl -s https://<service>.onrender.com/api/v1/health
   # {"data":{"status":"ok"}}
   curl -s -o /dev/null -w "%{http_code}\n" https://<service>.onrender.com/api/v1/executions
   # 401 — no credentials
   ```

   On the free tier, the first call after inactivity may take ~50 s. The API
   seeds the admin account from `ADMIN_EMAIL`/`ADMIN_PASSWORD` on boot
   (`EnsureUser` is idempotent and does not overwrite an existing password).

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
fly secrets set \
  DATABASE_URL="postgresql://...neon.tech/neondb?sslmode=require" \
  ADMIN_EMAIL="admin@yourdomain.dev" \
  ADMIN_PASSWORD="<a long random password>" \
  RELAY_API_TOKEN="<a long random token>"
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
   `ADMIN_PASSWORD`. The `(dashboard)` layout validates the session against
   `GET /api/v1/auth/me` on the server.

The session cookie is `HttpOnly`, `SameSite=Lax`, and `Secure` in production
(`NODE_ENV=production`), so the dashboard must be served over HTTPS — Vercel
does this by default. Login is rate-limited per email in-process (5 failed
attempts in a rolling 15-minute window); a successful login resets the counter.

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
  protect event appends. However migrations take no advisory lock, and the
  chaos controller and login rate limiter live in memory. One `relayd` instance
  is the supported topology today; multiple replicas need those addressed
  first.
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
- **Rotating the API token.** Update `RELAY_API_TOKEN` in Render's environment
  settings (redeploy/restart), then update CI/scripts and the CLI environment.
  The Vercel dashboard does not store the bearer token; it uses the admin
  session cookie.
- **Session expiry and cleanup.** Sessions survive API restarts because they
  live in Postgres. Sliding expiry renews when less than half of `SESSION_TTL`
  remains, capped by `SESSION_ABSOLUTE_TTL`; expired sessions are rejected and
  deleted on access. There is no background session purge job in `relayd`.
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
  24h (hourly check), but event history and execution rows are kept. See
  [`architecture.md`](architecture.md#13-recording-accuracy-limits-and-deliberate-tradeoffs).
- **Costs.** The live setup fits free tiers for a demo: Neon free project,
  Render free web service (sleeps when idle), and Vercel Hobby. An always-on
  API machine may require a small paid plan.
