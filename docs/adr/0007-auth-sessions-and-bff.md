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
  Passwords are hashed with **argon2id** in PHC string format; parameters live in
  the hash, so they can be raised later without a migration.
- **Database sessions**: a random 256-bit token is generated with `crypto/rand`.
  Only its SHA-256 hash is stored (`sessions.token_hash`); the plaintext token
  exists only in the cookie. Logout deletes the row, so revocation is immediate.
- **Sliding expiry with an absolute cap**: sessions expire after `SESSION_TTL`
  (default 24h) of inactivity and are renewed once past half that window;
  `SESSION_ABSOLUTE_TTL` (default 30d) can never be extended.
- **Login rate limiting**: 5 failed attempts per email in a rolling 15-minute
  window, even with the correct password once limited. In-memory per process
  (see consequences).
- **Two principals**: the browser authenticates with the `relay_session`
  cookie; the CLI and scripts use `Authorization: Bearer $RELAY_API_TOKEN`,
  compared in constant time. `GET /api/v1/health` and
  `POST /api/v1/auth/login` are public; everything else — including
  `/api/v1/auth/me` and `/api/v1/auth/logout` — requires a principal.
- **CSRF**: cookies are `HttpOnly`, `SameSite=Lax`, and `Secure` in production.
  Cookie-authenticated mutating requests that present an `Origin` header
  outside `CORS_ORIGINS` are rejected with 403. Bearer-token requests are not
  subject to the cookie origin check. Same-site GETs cannot mutate state.
- **BFF proxy**: the dashboard exposes same-origin Next.js route handlers
  (`/api/relay/[...path]`, `/api/auth/login`, `/api/auth/logout`). The login
  route exchanges credentials for a session at the Go API and sets the
  first-party cookie; the proxy forwards it upstream, streams SSE bodies
  through unchanged, and returns `502` when the API is unreachable. The Go API
  origin and the bearer token never reach the browser.
- The `(dashboard)` layout validates the session on the server (`GET
  /api/v1/auth/me`) and redirects to `/signin` on 401; the sign-in page is
  outside that route group.

## Consequences

- No external dependency or redirect; one `docker compose up` + one env file
  runs everything. The API is still usable headless through the bearer token.
- The rate limiter is per-process and resets on restart. With multiple API
  replicas it must move to Postgres or a shared store; it is a brute-force
  speed bump, not a distributed lockout.
- Single admin means no roles or per-user audit trail yet; `users`/`sessions`
  are structured to add both without a schema rewrite.
- Server components call the Go API directly (with the forwarded cookie);
  client islands call the BFF proxy. Both transports share one endpoint
  definition in `web/lib/api-shared.ts`.
