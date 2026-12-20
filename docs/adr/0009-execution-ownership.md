# ADR 0009: Per-account execution ownership

- **Status:** accepted
- **Date:** 2026-12-19

## Context

Authentication answered *who* was calling but not *what they could see*.
Execution rows had no owner, so every authenticated dashboard session could
list, inspect, stream, cancel, and signal every execution on the server.
Creation idempotency keys were also global, meaning an account replaying a key
could receive another account's execution. With self-serve signup enabled on
the public demo, that is a cross-account data leak, not just a missing feature.

Options considered:

1. **Turn off signup and keep one shared workspace.** Simple, but removes the
   self-serve demo and leaves any second account with full visibility.
2. **Add full organizations, roles, and sharing.** More product surface than
   Relay needs today and would require membership tables, invitations, and a
   broader authorization model.
3. **One owner per execution, isolated dashboard accounts.** Each dashboard
   account gets a private execution workspace; the operator bearer token keeps
   system-wide machine access. This directly matches the existing single-user
   mental model without pretending to be a multi-tenant RBAC system.

## Decision

- `executions.owner_id` is a nullable FK to `users(id)` (`on delete set null`).
  In Go it is `domain.Execution.OwnerID`; the zero UUID represents an
  unowned/operator execution.
- A session-authenticated request is scoped to its `session.UserID`:
  - `POST /api/v1/executions` stamps that user as owner.
  - `GET /api/v1/executions` and `GET /api/v1/stats` filter to that owner in
    SQL; cursor pagination operates on the filtered set.
  - `GET /api/v1/executions/{id}`, `/events`, `/stream`, `/cancel`, and
    `/signals/{name}` load the execution and return `404` unless it belongs to
    the caller. Foreign IDs are hidden as not found instead of `403` so
    accounts cannot probe for existing execution IDs.
- Creation idempotency keys are scoped per owner. A partial unique index on
  `(owner_id, idempotency_key)` enforces uniqueness for owned executions, and
  a separate partial unique index on `idempotency_key WHERE owner_id IS NULL`
  does the same for operator starts. A lookup for another owner is simply not
  found, so reusing a key cannot return someone else's execution.
- The `RELAY_API_TOKEN` bearer principal is the **operator scope**: it can
  list/read/control every execution and starts unowned executions. Requests
  when auth is disabled behave the same way (local dev/tests). Per-account API
  keys (ADR 0010) are account principals like sessions: they own what they
  start and only see their account's executions.
- Migration `000005_execution_owner.sql` adds `owner_id` and owner-scoped
  indexes. Existing pre-ownership executions are assigned to the earliest
  account (normally the seeded admin) when any user exists. If no user exists
  they remain unowned and are never shown to self-serve accounts. This
  preserves a single-operator deployment's history; mixed pre-isolation data
  cannot be attributed more precisely.
- The dashboard needs no separate authorization layer: it already forwards the
  same session cookie to every Go API call, so list, stats, detail pages, SSE,
  and mutations are filtered at the API boundary.

## Consequences

- A new signup starts with an empty execution list and zeroed stats. Accounts
  cannot read or mutate each other's executions, events, streams, or stats.
- The seeded admin is still a normal account rather than a role: it only sees
  executions it started in its own session. Operator-wide access belongs to
  the bearer token, which must stay server-side/CLI-only.
- `workflows` discovery, `/chaos` controls, `/metrics`, and workflow
  registry definitions remain global operational surfaces. Per-account chaos
  or roles are out of scope; leave `CHAOS_ENABLED=false` on public
  deployments.
- Ownership is immutable after creation; there is no transfer/share feature,
  and no admin UI for another user's executions.
- Migration backfill is intentionally conservative. For deployments that
  already had multiple accounts before isolation, all legacy rows go to the
  earliest account; inspect or reassign `executions.owner_id` manually if a
  different attribution is required.
