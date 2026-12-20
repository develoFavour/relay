# ADR 0010: Per-account API keys

## Status

Accepted (2026-12).

## Context

Relay originally authenticated machine clients with a single deployment-wide
bearer token, `RELAY_API_TOKEN`. That token has **operator scope**: it can read
and control every execution and start unowned executions. It is useful for
bootstrap, operations, and a single-operator install, but it is a poor
credential for an individual user's CI job or backend service. Sharing it hands
out the whole deployment, rotating it breaks every integration at once, and a
leaked copy cannot be revoked for only one consumer.

The dashboard already issues revocable sessions scoped to `session.UserID`
(ADR 0007) and execution ownership already isolates accounts (ADR 0009). The
missing piece was a machine credential with the same account scope and an
independent lifecycle.

## Decision

Add **per-account API keys**, created and revoked from the dashboard.

### Storage and format

- A key is a random 256-bit bearer token with the prefix `relay_ak_`. The
  prefix lets the API route bearer credentials without probing every key.
- Only `sha256(token)` is stored (`api_keys.key_hash`, unique). The plaintext
  token is returned exactly once, in the `POST /api/v1/auth/api-keys`
  response. A short display fragment (`prefix`, for example
  `relay_ak_ab12cd34`) is stored so the dashboard can identify a key later.
- The database stores `id`, `user_id`, `name`, `prefix`, `key_hash`,
  `created_at`, `expires_at`, and `last_used_at`. Keys belong to a user with
  `on delete cascade`.

### Lifetime and revocation

- Every key has an explicit expiry. The dashboard offers 30, 90, and 365 days;
  the API accepts 1–3650 days and defaults to 90 when the field is omitted.
- Validation is a database lookup by hash, so revocation is immediate: deleting
  the row makes the token invalid on the next request. Expired keys are
  rejected at authentication time and deleted by the hourly auth housekeeping
  sweep.
- `last_used_at` is updated on each successful authentication. This is
  best-effort metadata, not an audit log.

### Authorization

- An API key authenticates as its owning account: list, start, inspect, signal,
  and cancel are limited to that account's executions. Foreign execution IDs
  return `404`, exactly like a dashboard session.
- Key management (`GET`/`POST`/`DELETE /api/v1/auth/api-keys`) requires a
  dashboard **session**. API keys and the operator token receive `403`. This
  prevents a stolen machine credential from minting replacements and keeps key
  administration tied to a human login.
- Keys inherit account access only. There are no per-key scopes, project
  boundaries, or role distinctions yet.
- `RELAY_API_TOKEN` remains the deployment-wide operator credential for
  bootstrap and operations. It is intentionally not replaced: an operator needs
  a way to see and repair the whole deployment when account sessions cannot.

### Transport and dashboard

- The dashboard's BFF proxy forwards the session cookie; key management never
  exposes the API origin or the operator token to browser JavaScript.
- The dashboard shows the token once with a copy control, then lists only safe
  metadata (name, prefix, created, expiry, last used) and supports revocation.
- The API response never includes `key_hash` or the plaintext token after
  creation.

## Consequences

- A leaked account key is contained to that account and can be revoked without
  rotating the deployment token.
- Every authenticated API-key request costs one indexed database lookup plus a
  `last_used_at` update. This is acceptable for Relay's current scale; the
  update can be sampled or moved to an audit table if write amplification
  becomes material.
- Keys are opaque and database-backed, so they cannot be validated offline like
  a JWT. That is the price of immediate revocation.
- The dashboard is the only key-management surface. Headless deployments can
  still use `RELAY_API_TOKEN`, or call the session-only endpoints with a
  session token obtained from login.
- There is still no per-key permission model. A key is equivalent to its
  account for execution access, and the honest limitation is documented in the
  README and `/docs`.

## Alternatives considered

- **Reuse sessions for machine clients.** Rejected: sessions slide on activity,
  are hard-capped by `SESSION_ABSOLUTE_TTL`, and are designed around a browser
  cookie. Machine credentials need explicit expiry and independent revocation.
- **Self-verifying JWTs.** Rejected: immediate revocation and `last_used_at`
  would require a denylist or stateful lookup anyway, and signing-key rotation
  adds operational surface without a current benefit.
- **Keep only the deployment token.** Rejected: it violates account isolation
  for any multi-user deployment and makes rotation all-or-nothing.
- **Store the plaintext token for later display.** Rejected: a database leak
  would hand over every live credential. One-time display is the standard
  trade-off.
- **Let API keys manage API keys.** Rejected: a leaked key could persist access
  by minting a replacement. Session-only management keeps escalation tied to a
  human login.
