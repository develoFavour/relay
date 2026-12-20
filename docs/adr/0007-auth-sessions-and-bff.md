# ADR 0007: Own session auth behind a BFF, not an external IdP

- **Status:** accepted
- **Date:** 2026-12-17

## Context

The dashboard exposes destructive controls (cancel executions, inject chaos) and
must not be publicly open. Options considered:

1. **No auth / shared secret in the browser** — trivial, but leaks the token
   and gives no attribution, revocation, or logout.
2. **External IdP (Auth0/Clerk/OIDC)** — strong default, but adds a vendor
   account, redirects, and a second identity store for a single-operator tool.
3. **Sessions stored in Postgres** with a Next.js BFF — all state stays in the
   database already running Relay; the browser never talks to the Go API
   directly.

## Decision

- **One admin account** is seeded from `ADMIN_EMAIL`/`ADMIN_PASSWORD` on boot
  (`EnsureUser` is idempotent; an existing user's password is not overwritten).
  Self-serve signup is also available unless `SIGNUP_ENABLED=false`; signup
  validates a normalized bare email and an 8–256 character password, returns
  `201` with the same token payload as login, and rejects duplicate emails
  with `409`. Passwords are hashed with **argon2id** in PHC string format;
  parameters live in the hash, so they can be raised later without a
  migration.
- **Database sessions**: a random 256-bit token is generated with `crypto/rand`.
  Only its SHA-256 hash is stored (`sessions.token_hash`); the plaintext token
  exists only in the cookie. Logout deletes the row, so revocation is immediate.
- **Sliding expiry with an absolute cap**: sessions expire after `SESSION_TTL`
  (default 24h) of inactivity and are renewed once past half that window;
  `SESSION_ABSOLUTE_TTL` (default 30d) can never be extended. Expired sessions
  are deleted on access and swept at boot and hourly by `relayd`.
- **Login and signup rate limiting**: 5 attempts per normalized email in a
  rolling 15-minute window, in separate `login:` and `signup:` buckets; even a
  correct password is rejected with `429` once limited. In-memory per process
  (see consequences).
- **Two principals**: the browser authenticates with the `relay_session`
  cookie; the CLI and scripts use `Authorization: Bearer $RELAY_API_TOKEN`,
  compared in constant time. `GET /api/v1/health`, `POST /api/v1/auth/login`,
  `POST /api/v1/auth/signup` (when `SIGNUP_ENABLED`), and `GET /metrics` are
  public; everything else — including `/api/v1/auth/me` and
  `/api/v1/auth/logout` — requires a principal. Metrics are unauthenticated so
  a Prometheus scraper needs no credentials.
- **CSRF**: cookies are `HttpOnly`, `SameSite=Lax`, and `Secure` in production.
  Cookie-authenticated mutating requests that present an `Origin` header
  outside `CORS_ORIGINS` are rejected with 403. Bearer-token requests are not
  subject to the cookie origin check. Same-site GETs cannot mutate state.
- **BFF proxy**: the dashboard exposes same-origin Next.js route handlers
  (`/api/relay/[...path]`, `/api/auth/login`, `/api/auth/signup`,
  `/api/auth/logout`). The login and signup routes share one session-exchange
  helper that calls the Go API and sets the first-party cookie; the proxy
  forwards the cookie, streams SSE bodies through unchanged, and returns `502`
  when the API is unreachable. The Go API origin and the bearer token never
  reach the browser.
- The `(dashboard)` layout validates the session on the server (`GET
  /api/v1/auth/me`) and redirects to `/signin` on 401; the sign-in and signup
  pages are outside that route group.

## Consequences

- No external dependency or redirect; one `docker compose up` + one env file
  runs everything. The API is still usable headless through the bearer token.
- The rate limiters are per-process and reset on restart. With multiple API
  replicas they must move to Postgres or a shared store; they are a brute-force
  speed bump, not a distributed lockout. Signup is also in-memory limited and
  has no email verification.
- **Execution ownership:** every execution belongs to the dashboard account
  that started it (`owner_id` FK to `users`, zero UUID for operator starts);
  session routes and stats only see that account's executions, and
  idempotency keys are scoped per owner (ADR 0009). The seeded admin is a
  convenience, not a role: it sees its own executions, not other accounts'.
  There are still no roles, sharing, or per-user audit trail.
  `SIGNUP_ENABLED=false` closes registration without removing existing
  accounts; `users`/`sessions` are structured to add roles later without a
  schema rewrite.
- **Account API keys:** machine clients can authenticate with dashboard-issued
  per-account keys instead of the shared deployment token. They carry the same
  account scope as sessions, are stored hashed, expire, and can be revoked
  (ADR 0010). Key management itself remains session-only.
- Public `/metrics` is unauthenticated to keep scraping simple; put it behind
  network policy if workflow names are sensitive.
- Server components call the Go API directly (with the forwarded cookie);
  client islands call the BFF proxy. Both transports share one endpoint
  definition in `web/lib/api-shared.ts`.
