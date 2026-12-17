# Deploying Relay

Relay deploys as three small pieces, all on free tiers:

```
 Browser ──► Vercel (Next.js dashboard + BFF proxy)
                 │  server-side fetch with session cookie
                 ▼
             Fly.io / Render (relayd: HTTP API + worker pool, one Docker image)
                 │  DATABASE_URL (TLS)
                 ▼
             Neon (Postgres)
```

- The **dashboard** is server-rendered on Vercel. The browser only talks to
  same-origin BFF routes; `API_URL` is a server-side env var.
- **relayd** builds from the repository's [`Dockerfile`](../Dockerfile) and
  runs migrations, the HTTP API, and the worker pool in one process. It must be
  a **long-running instance** (not a request-scoped function) because workers
  poll the task queue and execute timers.
- **Postgres** only stores state: executions, events, tasks, users, sessions.

## 1. Create the database (Neon)

1. Create a project at [neon.tech](https://neon.tech) in a region close to
   where the API will run.
2. Copy the **direct** (non-pooled) connection string — it has no `-pooler`
   in the host name. Append `sslmode=require` if it is missing:

   ```
   postgresql://USER:PASSWORD@ep-xxxx.region.aws.neon.tech/neondb?sslmode=require
   ```

3. Keep it for the API's `DATABASE_URL`. Migrations (`000001`–`000003`) run
   automatically the first time `relayd` boots.

## 2. Deploy the API (Fly.io)

Install [flyctl](https://fly.io/docs/flyctl/install/), then `fly auth login`.

Option A — let Fly generate the config:

```bash
fly launch --dockerfile Dockerfile --no-deploy
```

Then adjust the generated `fly.toml` to match this, especially the
`auto_stop_machines = "off"` / `min_machines_running = 1` lines: the worker
pool must keep running when there is no HTTP traffic.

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

Set the secrets (they become env vars and trigger a restart):

```bash
fly secrets set \
  DATABASE_URL="postgresql://...neon.tech/neondb?sslmode=require" \
  ADMIN_EMAIL="admin@yourdomain.dev" \
  ADMIN_PASSWORD="<a long random password>" \
  RELAY_API_TOKEN="<a long random token>"
```

Deploy and verify:

```bash
fly deploy
fly open                      # or visit https://relay-api-yourname.fly.dev
curl -s https://relay-api-yourname.fly.dev/api/v1/health
# {"data":{"status":"ok"}}
```

`/api/v1/health` is public; every other route must now answer `401` until
authenticated:

```bash
curl -s -o /dev/null -w "%{http_code}\n" https://relay-api-yourname.fly.dev/api/v1/executions
# 401
```

Optional env vars: `WORKER_COUNT`, `LEASE_DURATION`, `POLL_INTERVAL`,
`ACTIVITY_TIMEOUT`, `LOG_LEVEL`, `SESSION_TTL`, `SESSION_ABSOLUTE_TTL`.
Do **not** set `CHAOS_ENABLED=true` on a public deployment. `HTTP_ADDR`
defaults to `:$PORT` when the platform sets `PORT`, otherwise `:8080`.

### Alternative: Render

Create a **Web Service** from this repository with **Runtime: Docker**
(root `Dockerfile`), health check path `/api/v1/health`, and the same env vars
as Fly secrets. The free instance type sleeps after inactivity, which also
stops background workers; a paid always-on instance (or Fly) is required if
executions and timers must progress while nobody is visiting the dashboard.

## 3. Deploy the dashboard (Vercel)

1. Import the GitHub repository on [vercel.com](https://vercel.com).
2. Set **Root Directory** to `web`. Framework detection should pick Next.js;
   no build command overrides are needed (`npm run build`).
3. Add a Production environment variable:

   | Name | Value |
   | --- | --- |
   | `API_URL` | `https://relay-api-yourname.fly.dev` |

   No `NEXT_PUBLIC_*` variable is needed: the browser only talks to the BFF
   routes on the same origin, and `API_URL` stays server-side.
4. Deploy, then open `https://<project>.vercel.app/dashboard`. You should be
   redirected to `/signin`; sign in with `ADMIN_EMAIL` / `ADMIN_PASSWORD`.

The session cookie is `HttpOnly`, `SameSite=Lax`, and `Secure` in production
(`NODE_ENV=production`), so the dashboard must be served over HTTPS — Vercel
does this by default.

## 4. Verify the CLI against production

```bash
export RELAY_API_URL=https://relay-api-yourname.fly.dev
export RELAY_API_TOKEN=<the token set above>

go run ./cmd/relay-cli health
go run ./cmd/relay-cli start -workflow hello -version 1 -input '{"name":"prod"}'
go run ./cmd/relay-cli watch <id>
```

## 5. Local Docker check

The same image runs locally:

```bash
docker build -t relay-api .
docker run --rm -p 8080:8080 \
  -e DATABASE_URL="postgres://relay:relay@host.docker.internal:55433/relay?sslmode=disable" \
  -e ADMIN_EMAIL="admin@relay.local" \
  -e ADMIN_PASSWORD="dev-admin-password" \
  -e RELAY_API_TOKEN="dev-api-token" \
  relay-api
```

## Operational notes and limits

- **One API instance.** Migrations do not take an advisory lock, and the chaos
  controller and login rate limiter live in memory. Running a single machine
  is the supported topology today. The task queue itself (`FOR UPDATE SKIP
  LOCKED` + leases) is designed to allow more workers later.
- **SSE and serverless timeouts.** The event stream sends the full history,
  then tails new events until the execution is terminal. The browser's
  `EventSource` reconnects automatically if a proxy or Vercel function
  duration limit closes the connection; duplicate events are ignored by
  sequence number, so reconnects are safe. Keep the API instance reachable
  over plain HTTP streaming (Fly/Render are); a short reconnect on Vercel is
  acceptable.
- **Rotating the admin password.** `EnsureUser` only creates the account on
  first boot; changing `ADMIN_PASSWORD` later does not overwrite the existing
  hash. Delete the user row and restart to re-seed:

  ```sql
  delete from users where email = 'admin@yourdomain.dev';  -- cascades sessions
  ```

  Then set a new `ADMIN_PASSWORD` secret and restart the API.
- **Rotating the API token.** `fly secrets set RELAY_API_TOKEN=...` restarts
  the machine; update CI/scripts and the CLI env accordingly.
- **Neon cold starts.** Neon's free tier suspends idle computes; the first
  query after suspension takes a moment. The API's health check warms it.
- **Costs.** Everything above fits free tiers for a demo: Neon free project,
  one Fly machine (check current Fly pricing — a single shared-CPU machine
  with an always-on setting may require a small paid plan), and Vercel Hobby.
  Scale to zero on the API is intentionally disabled so timers keep firing.
