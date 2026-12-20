import Link from "next/link";
import type { Metadata } from "next";
import { GITHUB_URL, SiteFooter, SiteHeader } from "@/components/site-chrome";

export const metadata: Metadata = {
  title: "Relay documentation",
  description:
    "Self-hosting, Go workflow SDK, REST API reference, configuration, and current limitations for the Relay durable execution engine.",
};

const TOC = [
  { href: "#overview", label: "Overview" },
  { href: "#quickstart", label: "Quickstart" },
  { href: "#sdk", label: "Workflows & SDK" },
  { href: "#api", label: "REST API" },
  { href: "#configuration", label: "Configuration" },
  { href: "#cli", label: "CLI" },
  { href: "#boundaries", label: "Limitations" },
];

const ADOPTION_STEPS = [
  {
    n: "01",
    title: "Define workflows and activities",
    body: "Write orchestration code with sdk.Context for activities, durable sleeps, signals, and compensation.",
  },
  {
    n: "02",
    title: "Register workflows",
    body: "Call Register(registry) for each workflow package in cmd/relayd/main.go. Workflows are compiled into relayd.",
  },
  {
    n: "03",
    title: "Deploy with PostgreSQL",
    body: "Set the required environment variables and start relayd. Database migrations run automatically at startup.",
  },
  {
    n: "04",
    title: "Start and manage executions",
    body: "Generate an account API key in the dashboard, then trigger runs from a backend service, CI, or the CLI. Inspect, signal, and cancel runs through the dashboard.",
  },
];

const PRODUCTION_CONFIG = [
  {
    name: "DATABASE_URL",
    why: "PostgreSQL connection string. The default targets the local Docker database; production must point to the deployed database.",
  },
  {
    name: "RELAY_API_TOKEN",
    why: "Deployment-wide operator bearer token for bootstrap and operations. Account API keys are generated per user in the dashboard instead; an empty RELAY_API_TOKEN disables the operator bearer credential.",
  },
  {
    name: "CORS_ORIGINS",
    why: "Public dashboard origin(s), for example https://relay-five-henna.vercel.app. Required for cookie-authenticated browser mutations.",
  },
  {
    name: "ADMIN_EMAIL / ADMIN_PASSWORD",
    why: "Initial dashboard account seeded at startup. Generate a password for the deployment; it is stored as an argon2id hash, and an existing password is not overwritten.",
  },
];

const ENDPOINTS: {
  method: "GET" | "POST" | "DELETE";
  path: string;
  purpose: string;
  isPublic?: boolean;
}[] = [
  { method: "GET", path: "/metrics", purpose: "Prometheus metrics", isPublic: true },
  { method: "GET", path: "/api/v1/health", purpose: "Liveness and database reachability", isPublic: true },
  { method: "POST", path: "/api/v1/auth/login", purpose: "Exchange email/password for a session token", isPublic: true },
  { method: "POST", path: "/api/v1/auth/signup", purpose: "Create an account and session (when signup is enabled)", isPublic: true },
  { method: "POST", path: "/api/v1/auth/logout", purpose: "Revoke the current session" },
  { method: "GET", path: "/api/v1/auth/me", purpose: "Current principal (session, API key, or operator token)" },
  { method: "GET", path: "/api/v1/auth/api-keys", purpose: "List the session account's API keys" },
  { method: "POST", path: "/api/v1/auth/api-keys", purpose: "Issue an account API key; the token is returned once" },
  { method: "DELETE", path: "/api/v1/auth/api-keys/{id}", purpose: "Revoke one of the session account's API keys" },
  { method: "GET", path: "/api/v1/workflows", purpose: "Registered workflow names and versions" },
  { method: "POST", path: "/api/v1/executions", purpose: "Start an execution; optional Idempotency-Key header" },
  { method: "GET", path: "/api/v1/executions", purpose: "List executions with status, limit and cursor pagination" },
  { method: "GET", path: "/api/v1/executions/{id}", purpose: "Execution status and output" },
  { method: "GET", path: "/api/v1/executions/{id}/events", purpose: "Full event history" },
  { method: "POST", path: "/api/v1/executions/{id}/cancel", purpose: "Cancel an execution" },
  { method: "POST", path: "/api/v1/executions/{id}/signals/{name}", purpose: "Send a signal with a JSON payload" },
  { method: "GET", path: "/api/v1/executions/{id}/stream", purpose: "Live event stream (SSE)" },
  { method: "GET", path: "/api/v1/stats", purpose: "Execution and queue counts" },
  { method: "GET", path: "/api/v1/chaos", purpose: "Current chaos configuration (when enabled)" },
  { method: "POST", path: "/api/v1/chaos", purpose: "Inject failures or latency (when enabled)" },
];

const RUNTIME_ENV = [
  { name: "HTTP_ADDR", fallback: ":8080", notes: "Uses :$PORT when PORT is set." },
  { name: "DATABASE_URL", fallback: "postgres://relay:relay@localhost:55433/relay?sslmode=disable", notes: "Postgres connection string." },
  { name: "WORKER_COUNT", fallback: "4", notes: "Workflow, activity and timer worker loops." },
  { name: "LEASE_DURATION", fallback: "30s", notes: "Task lease before the reaper can recover it." },
  { name: "POLL_INTERVAL", fallback: "500ms", notes: "How often workers claim tasks." },
  { name: "ACTIVITY_TIMEOUT", fallback: "30s", notes: "Per-attempt activity timeout." },
  { name: "SHUTDOWN_TIMEOUT", fallback: "10s", notes: "Graceful shutdown budget." },
  { name: "LOG_LEVEL", fallback: "info", notes: "Structured log level." },
  { name: "LOG_FORMAT", fallback: "text", notes: "Set to json for one JSON object per line." },
  { name: "CORS_ORIGINS", fallback: "http://localhost:3000", notes: "Allowed browser origins for cookie-authenticated mutations." },
  { name: "CHAOS_ENABLED", fallback: "false", notes: "Exposes destructive test controls. Leave off on public deployments." },
];

const AUTH_ENV = [
  { name: "RELAY_API_TOKEN", fallback: "(empty)", notes: "Deployment-wide operator bearer token. Empty disables it. Account API keys are managed in the dashboard." },
  { name: "ADMIN_EMAIL", fallback: "(empty)", notes: "Seeds the first dashboard account on boot when paired with ADMIN_PASSWORD." },
  { name: "ADMIN_PASSWORD", fallback: "(empty)", notes: "Password for the seeded account; an existing password is not overwritten." },
  { name: "SIGNUP_ENABLED", fallback: "true", notes: "Set to false to close self-serve registration." },
  { name: "SESSION_TTL", fallback: "24h", notes: "Sliding session lifetime." },
  { name: "SESSION_ABSOLUTE_TTL", fallback: "720h", notes: "Hard cap on a session's total age." },
];

export default function DocsPage() {
  return (
    <div className="min-h-screen">
      <SiteHeader active="docs" />

      <main className="mx-auto max-w-[1200px] px-6 py-12 sm:py-16">
        {/* Hero */}
        <section>
          <div className="flex flex-wrap items-center gap-2">
            <span className="rounded-[12px] bg-ember px-2.5 py-1 text-[12px] font-medium leading-none text-snow">
              Documentation
            </span>
            <span className="rounded-[12px] border border-cloud bg-snow px-2.5 py-1 text-[12px] leading-none text-steel">
              Self-hosted · Go · PostgreSQL
            </span>
          </div>
          <h1 className="mt-6 max-w-[820px] text-[40px] font-semibold leading-[1.08] tracking-[-0.02em] text-obsidian sm:text-[56px]">
            Run Relay in your infrastructure.
          </h1>
          <p className="mt-5 max-w-[720px] text-[15px] leading-[1.6] text-steel sm:text-[18px]">
            Relay is a self-hosted durable execution engine. Define workflows in Go, compile them
            into{" "}
            <code className="rounded-[8px] bg-paper px-1.5 py-0.5 font-mono text-[13px] text-graphite">
              relayd
            </code>
            , run the binary alongside PostgreSQL, and trigger executions over HTTP or the CLI.
          </p>
          <div className="mt-7 flex flex-wrap gap-3">
            <a href="#quickstart" className="btn-obsidian px-5 py-2.5 text-[14px]">
              Quickstart
            </a>
            <a
              href="#api"
              className="rounded-[14px] border border-cloud bg-snow px-5 py-2.5 text-[14px] text-graphite transition-colors hover:border-mist"
            >
              API reference
            </a>
            <a
              href={GITHUB_URL}
              className="rounded-[14px] border border-cloud bg-snow px-5 py-2.5 text-[14px] text-graphite transition-colors hover:border-mist"
            >
              View source
            </a>
          </div>
        </section>

        <div className="mt-12 grid gap-8 lg:grid-cols-[210px_minmax(0,1fr)]">
          {/* Table of contents */}
          <aside className="lg:sticky lg:top-24 lg:self-start">
            <nav
              aria-label="On this page"
              className="flex flex-wrap gap-2 rounded-[24px] border border-cloud bg-snow p-4 lg:block lg:space-y-1"
            >
              <p className="hidden px-3 pb-2 text-[11px] font-medium uppercase tracking-wide text-fog lg:block">
                On this page
              </p>
              {TOC.map((item) => (
                <a
                  key={item.href}
                  href={item.href}
                  className="block rounded-[12px] px-3 py-1.5 text-[13px] text-steel transition-colors hover:bg-paper hover:text-obsidian"
                >
                  {item.label}
                </a>
              ))}
            </nav>
          </aside>

          <div className="min-w-0 space-y-8">
            {/* Overview */}
            <DocSection
              id="overview"
              eyebrow="01 / Overview"
              title="Architecture and integration"
              lede="Relay runs as a single Go binary (relayd) that serves the HTTP API and runs the worker pool. PostgreSQL stores executions, events, and tasks."
            >
              <div className="grid gap-4 sm:grid-cols-2">
                {ADOPTION_STEPS.map((step) => (
                  <article key={step.n} className="rounded-[24px] border border-cloud bg-[#fafafa] p-5">
                    <span className="font-mono text-[12px] text-ash">{step.n}</span>
                    <h3 className="mt-2 text-[16px] font-semibold text-obsidian">{step.title}</h3>
                    <p className="mt-1.5 text-[13px] leading-[1.6] text-steel">{step.body}</p>
                  </article>
                ))}
              </div>

              <div className="grid gap-4 md:grid-cols-2">
                <ResponsibilityCard
                  title="Relay responsibilities"
                  items={[
                    "Append-only event log and deterministic replay",
                    "Task queue, leases, heartbeats, retries, and the reaper",
                    "Durable timers and signal delivery",
                    "Cancellation and saga compensation",
                    "Dashboard, SSE streams, and Prometheus metrics",
                    "Account-scoped API keys with expiry and revocation",
                  ]}
                />
                <ResponsibilityCard
                  title="Application responsibilities"
                  items={[
                    "Workflow and activity code compiled into relayd",
                    "Business rules, workflow versions, and input validation",
                    "Idempotency handling in external services using activity keys",
                    "Deployment configuration and secrets",
                    "Starting executions and sending signals from backend services",
                  ]}
                />
              </div>

              <div className="rounded-[24px] border border-cloud bg-snow p-5">
                <p className="text-[13px] leading-[1.6] text-steel">
                  <span className="font-semibold text-obsidian">Deployment scope:</span> Relay is
                  self-hosted. Project and environment management, per-key permission scopes, and
                  remote worker registration are not part of this release. See{" "}
                  <a href="#boundaries" className="font-medium text-graphite underline decoration-mist underline-offset-2 hover:text-obsidian">
                    Limitations
                  </a>
                  .
                </p>
              </div>
            </DocSection>

            {/* Quickstart */}
            <DocSection
              id="quickstart"
              eyebrow="02 / Quickstart"
              title="Local quickstart"
              lede="Requirements: Go 1.27+ and Docker. relayd reads configuration from the process environment and does not load .env files automatically."
            >
              <CodeBlock
                label="Start relayd"
                code={`docker compose up -d db
export RELAY_API_TOKEN=dev-api-token
export ADMIN_EMAIL=admin@relay.local
export ADMIN_PASSWORD=dev-admin-password
go run ./cmd/relayd`}
              />
              <CodeBlock
                label="Start an execution"
                code={`curl -s -X POST http://localhost:8080/api/v1/executions \\
  -H 'Authorization: Bearer dev-api-token' \\
  -H 'Content-Type: application/json' \\
  -d '{"workflow":"hello","version":1,"input":{"name":"favour"}}'`}
              />
              <div className="rounded-[24px] border border-cloud bg-[#fafafa] p-5 text-[13px] leading-[1.6] text-steel">
                The dashboard is a separate Next.js application. It reads the API location from{" "}
                <code className="rounded-[8px] bg-paper px-1.5 py-0.5 font-mono text-[12px] text-graphite">
                  API_URL
                </code>{" "}
                on the server (default{" "}
                <code className="rounded-[8px] bg-paper px-1.5 py-0.5 font-mono text-[12px] text-graphite">
                  http://localhost:8080
                </code>
                ). Run{" "}
                <code className="rounded-[8px] bg-paper px-1.5 py-0.5 font-mono text-[12px] text-graphite">
                  cd web &amp;&amp; npm install &amp;&amp; npm run dev
                </code>{" "}
                or open the{" "}
                <Link href="/dashboard" className="font-medium text-graphite underline decoration-mist underline-offset-2 hover:text-obsidian">
                  dashboard
                </Link>
                .
              </div>
            </DocSection>

            {/* SDK */}
            <DocSection
              id="sdk"
              eyebrow="03 / Workflows & SDK"
              title="Workflows and the Go SDK"
              lede="Workflow code must be deterministic. Time, randomness, UUIDs, activities, timers, and signals are accessed through sdk.Context so replay produces the same decisions from recorded history."
            >
              <CodeBlock
                label="Workflow"
                code={`func Booking(ctx *sdk.Context, input json.RawMessage) (any, error) {
	req, err := sdk.Decode[Request](input)
	if err != nil {
		return nil, err
	}

	var flight Reservation
	if err := ctx.Activity("travel.reserve-flight", req).Get(&flight); err != nil {
		return nil, err
	}

	if err := ctx.Sleep(2 * time.Second); err != nil {
		return nil, err
	}

	var approval Approval
	if err := ctx.WaitForSignal("approval").Get(&approval); err != nil {
		return nil, err
	}
	if !approval.Approved {
		return nil, errors.New("booking rejected by approver")
	}
	return flight, nil
}`}
              />
              <CodeBlock
                label="Activity"
                code={`func ReserveFlight(_ context.Context, in sdk.ActivityInput) (any, error) {
	var req Request
	if err := json.Unmarshal(in.Payload, &req); err != nil {
		return nil, err
	}
	// in.IdempotencyKey is stable across retries; forward it to the provider.
	return bookFlight(req, in.IdempotencyKey)
}`}
              />
              <div className="grid gap-4 sm:grid-cols-2">
                <div className="rounded-[24px] border border-cloud bg-[#fafafa] p-5">
                  <h3 className="text-[15px] font-semibold text-obsidian">SDK primitives</h3>
                  <ul className="mt-3 space-y-2 text-[13px] leading-[1.6] text-steel">
                    <li><code className="font-mono text-[12px] text-graphite">ctx.Activity</code> — executes a keyed side effect and records its result.</li>
                    <li><code className="font-mono text-[12px] text-graphite">ctx.Sleep</code> — creates a durable timer without holding a process open.</li>
                    <li><code className="font-mono text-[12px] text-graphite">ctx.WaitForSignal</code> — waits for an external signal payload.</li>
                    <li><code className="font-mono text-[12px] text-graphite">sdk.NewSaga</code> — registers rollback actions to run in reverse order on failure or cancellation.</li>
                  </ul>
                </div>
                <div className="rounded-[24px] border border-cloud bg-[#fafafa] p-5">
                  <h3 className="text-[15px] font-semibold text-obsidian">Workflow registration</h3>
                  <p className="mt-3 text-[13px] leading-[1.6] text-steel">
                    Workflow packages expose a Register function that adds workflow and activity
                    definitions to the engine registry. Registration currently lives inside this Go
                    module, in{" "}
                    <code className="rounded-[6px] bg-paper px-1 py-0.5 font-mono text-[12px] text-graphite">
                      cmd/relayd/main.go
                    </code>
                    :
                  </p>
                  <pre className="mt-3 overflow-x-auto rounded-[14px] bg-graphite p-3.5 font-mono text-[11px] leading-[1.7] text-mist">
                    <code>{`registry := engine.NewRegistry()
if err := travel.Register(registry); err != nil {
	return fmt.Errorf("register: %w", err)
}`}</code>
                  </pre>
                </div>
              </div>
              <p className="text-[13px] leading-[1.6] text-steel">
                <span className="font-medium text-graphite">Determinism:</span> do not call{" "}
                <code className="font-mono text-[12px] text-graphite">time.Now</code>,{" "}
                <code className="font-mono text-[12px] text-graphite">rand</code>, or external I/O directly from workflow code. Use{" "}
                <code className="font-mono text-[12px] text-graphite">ctx.Now()</code>,{" "}
                <code className="font-mono text-[12px] text-graphite">ctx.Rand()</code>,{" "}
                <code className="font-mono text-[12px] text-graphite">ctx.UUID()</code>, and activities instead. Version workflows
                before changing the behavior of in-flight executions.
              </p>
            </DocSection>

            {/* API */}
            <DocSection
              id="api"
              eyebrow="04 / REST API"
              title="REST API"
              lede="Endpoints use JSON envelopes: {data: ...} for successful responses and {error: {code, message}} for errors. Every response includes X-Request-Id."
            >
              <CodeBlock
                label="Start, inspect, signal, and cancel"
                code={`# Start a run (201 created; replays with the same Idempotency-Key return 200)
curl -s -X POST http://localhost:8080/api/v1/executions \\
  -H 'Authorization: Bearer dev-api-token' \\
  -H 'Content-Type: application/json' \\
  -H 'Idempotency-Key: booking-001' \\
  -d '{"workflow":"travel-booking","version":1,"input":{"traveler":"reviewer","failConfirm":false}}'

# List, inspect history, send a signal, or cancel
curl -s -H 'Authorization: Bearer dev-api-token' \\
  'http://localhost:8080/api/v1/executions?status=running&limit=20'
curl -s -H 'Authorization: Bearer dev-api-token' \\
  http://localhost:8080/api/v1/executions/<id>/events
curl -s -X POST -H 'Authorization: Bearer dev-api-token' \\
  -H 'Content-Type: application/json' -d '{"approved":true}' \\
  http://localhost:8080/api/v1/executions/<id>/signals/approval
curl -s -X POST -H 'Authorization: Bearer dev-api-token' \\
  -H 'Content-Type: application/json' -d '{"reason":"no longer needed"}' \\
  http://localhost:8080/api/v1/executions/<id>/cancel`}
              />

              <div className="overflow-x-auto rounded-[24px] border border-cloud">
                <table className="w-full min-w-[620px] border-collapse text-left text-[13px]">
                  <thead className="bg-[#fafafa] text-[12px] text-fog">
                    <tr>
                      <th className="px-4 py-3 font-medium">Method</th>
                      <th className="px-4 py-3 font-medium">Path</th>
                      <th className="px-4 py-3 font-medium">Purpose</th>
                    </tr>
                  </thead>
                  <tbody className="divide-y divide-cloud">
                    {ENDPOINTS.map((endpoint) => (
                      <tr key={`${endpoint.method} ${endpoint.path}`} className="align-top">
                        <td className="px-4 py-3">
                          <span
                            className={`inline-flex min-w-[42px] justify-center rounded-[8px] px-2 py-0.5 font-mono text-[11px] font-semibold ${
                              endpoint.method === "POST"
                                ? "bg-obsidian text-snow"
                                : "border border-cloud bg-snow text-graphite"
                            }`}
                          >
                            {endpoint.method}
                          </span>
                        </td>
                        <td className="whitespace-nowrap px-4 py-3 font-mono text-[12px] text-graphite">
                          {endpoint.path}
                        </td>
                        <td className="px-4 py-3 leading-[1.5] text-steel">
                          {endpoint.purpose}
                          {endpoint.isPublic && (
                            <span className="ml-2 rounded-[8px] border border-cloud px-1.5 py-0.5 text-[11px] text-fog">
                              public
                            </span>
                          )}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>

              <div className="grid gap-4 md:grid-cols-3">
                <div className="rounded-[24px] border border-cloud bg-[#fafafa] p-5">
                  <h3 className="text-[15px] font-semibold text-obsidian">Account API key</h3>
                  <p className="mt-2 text-[13px] leading-[1.6] text-steel">
                    Create a key under{" "}
                    <Link href="/api-keys" className="font-medium text-obsidian underline underline-offset-4">
                      API keys
                    </Link>{" "}
                    in the dashboard. Send it as{" "}
                    <code className="font-mono text-[12px] text-graphite">Authorization: Bearer relay_ak_…</code>.
                    The key acts as its owning account, can only touch that account&apos;s executions,
                    and stops working when it expires or is revoked. The token is shown once.
                  </p>
                </div>
                <div className="rounded-[24px] border border-cloud bg-[#fafafa] p-5">
                  <h3 className="text-[15px] font-semibold text-obsidian">Operator token (deployment)</h3>
                  <p className="mt-2 text-[13px] leading-[1.6] text-steel">
                    Send <code className="font-mono text-[12px] text-graphite">Authorization: Bearer $RELAY_API_TOKEN</code>.
                    This deployment-wide credential uses the operator scope: it can read and
                    control all executions and start unowned ones. Keep it server-side and use
                    account API keys for per-user integrations.
                  </p>
                </div>
                <div className="rounded-[24px] border border-cloud bg-[#fafafa] p-5">
                  <h3 className="text-[15px] font-semibold text-obsidian">Dashboard session (account-scoped)</h3>
                  <p className="mt-2 text-[13px] leading-[1.6] text-steel">
                    The dashboard stores a relay_session HttpOnly cookie and calls the API through the
                    Next.js BFF proxy. Session principals can list, start, and control only executions
                    owned by their account. Requests for other accounts&apos; executions return 404.
                  </p>
                </div>
              </div>

              <ul className="space-y-2 text-[13px] leading-[1.6] text-steel">
                <li>
                  <span className="font-medium text-graphite">Idempotency:</span> send{" "}
                  <code className="font-mono text-[12px] text-graphite">Idempotency-Key</code> on{" "}
                  <code className="font-mono text-[12px] text-graphite">POST /api/v1/executions</code>. Keys are scoped per owner, limited to
                  256 characters, and return the original execution on replay.
                </li>
                <li>
                  <span className="font-medium text-graphite">Pagination:</span> list responses include{" "}
                  <code className="font-mono text-[12px] text-graphite">meta.nextCursor</code> and an{" "}
                  <code className="font-mono text-[12px] text-graphite">X-Next-Cursor</code> header when more rows exist.
                </li>
                <li>
                  <span className="font-medium text-graphite">CORS:</span> cookie-authenticated mutations with an{" "}
                  <code className="font-mono text-[12px] text-graphite">Origin</code> outside{" "}
                  <code className="font-mono text-[12px] text-graphite">CORS_ORIGINS</code> get 403; bearer requests are exempt.
                </li>
              </ul>
            </DocSection>

            {/* Configuration */}
            <DocSection
              id="configuration"
              eyebrow="05 / Configuration"
              title="Environment variables"
              lede="relayd reads configuration from the process environment. All variables have defaults for local development; production deployments should override the local defaults explicitly."
            >
              <div className="rounded-[24px] border border-cloud bg-[#fafafa] p-5">
                <h3 className="text-[15px] font-semibold text-obsidian">Production configuration requirements</h3>
                <p className="mt-2 text-[13px] leading-[1.6] text-steel">
                  The following variables must be set explicitly in production rather than relying on
                  their local-development defaults:
                </p>
                <dl className="mt-4 space-y-3">
                  {PRODUCTION_CONFIG.map((item) => (
                    <div
                      key={item.name}
                      className="grid gap-1 rounded-[16px] border border-cloud bg-snow px-4 py-3 sm:grid-cols-[210px_minmax(0,1fr)] sm:gap-4"
                    >
                      <dt className="font-mono text-[12px] font-medium text-graphite">{item.name}</dt>
                      <dd className="text-[13px] leading-[1.6] text-steel">{item.why}</dd>
                    </div>
                  ))}
                </dl>
                <div className="mt-5 border-t border-cloud pt-5">
                  <h4 className="text-[14px] font-semibold text-obsidian">
                    Generating ADMIN_PASSWORD and RELAY_API_TOKEN
                  </h4>
                  <p className="mt-1.5 text-[13px] leading-[1.6] text-steel">
                    The deployment operator generates these two bootstrap secrets once, stores them
                    in the host&apos;s environment settings, and never commits them. Account API keys
                    are different: sign in to the dashboard and issue them under{" "}
                    <Link href="/api-keys" className="font-medium text-obsidian underline underline-offset-4">
                      API keys
                    </Link>
                    . Relay generates the key, stores only its hash, and shows the token once.
                  </p>
                  <div className="mt-4">
                    <CodeBlock
                      label="Terminal alternatives"
                      code={`# macOS, Linux, or Git Bash
openssl rand -hex 32

# Node.js
node -e "console.log(require('crypto').randomBytes(32).toString('hex'))"

# Windows PowerShell
$bytes = New-Object byte[] 32
[Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
($bytes | ForEach-Object { $_.ToString('x2') }) -join ''`}
                    />
                  </div>
                </div>
              </div>
              <EnvTable title="Runtime" rows={RUNTIME_ENV} />
              <EnvTable title="Auth & dashboard" rows={AUTH_ENV} />
              <p className="text-[13px] leading-[1.6] text-steel">
                The dashboard deployment requires{" "}
                <code className="rounded-[8px] bg-paper px-1.5 py-0.5 font-mono text-[12px] text-graphite">API_URL</code> (server-side, default{" "}
                <code className="rounded-[8px] bg-paper px-1.5 py-0.5 font-mono text-[12px] text-graphite">http://localhost:8080</code>). Do not
                expose a bearer token to the browser. Set{" "}
                <code className="rounded-[8px] bg-paper px-1.5 py-0.5 font-mono text-[12px] text-graphite">SIGNUP_ENABLED=false</code> to
                disable self-serve registration.
              </p>
            </DocSection>

            {/* CLI */}
            <DocSection
              id="cli"
              eyebrow="06 / CLI"
              title="Command-line interface"
              lede="relay-cli communicates with a running API. The base URL defaults to $RELAY_API_URL or http://localhost:8080 and can be overridden with -api URL. Set RELAY_API_TOKEN to a dashboard-issued account API key (or the deployment operator token) when the API requires authentication."
            >
              <CodeBlock
                label="terminal — relay-cli"
                code={`go run ./cmd/relay-cli start -workflow hello -version 1 -input '{"name":"favour"}'
go run ./cmd/relay-cli get <id>
go run ./cmd/relay-cli events <id>
go run ./cmd/relay-cli watch <id>
go run ./cmd/relay-cli signal <id> approval '{"approved":true}'
go run ./cmd/relay-cli cancel <id> "no longer needed"
go run ./cmd/relay-cli list
go run ./cmd/relay-cli health`}
              />
            </DocSection>

            {/* Limitations */}
            <section
              id="boundaries"
              className="scroll-mt-28 rounded-[36px] bg-graphite p-7 sm:p-9"
            >
              <span className="rounded-[12px] bg-ember px-2.5 py-1 text-[12px] font-medium leading-none text-snow">
                Limitations
              </span>
              <h2 className="mt-5 text-[28px] font-semibold leading-[1.2] text-snow sm:text-[32px]">
                Current scope and limitations
              </h2>
              <p className="mt-3 max-w-[640px] text-[14px] leading-[1.6] text-mist">
                Relay is a self-hosted execution engine and reference implementation. The following
                capabilities are outside the current scope:
              </p>
              <ul className="mt-7 grid gap-x-8 gap-y-4 md:grid-cols-2">
                {[
                  "Self-hosted only. Workflows compile into relayd. There is no hosted control plane, remote worker registration, or SDK for languages other than Go.",
                  "Account-scoped API keys without granular scopes. Keys inherit their account's execution access, expire after 1–3650 days (90 by default), and can be revoked; per-key permissions are not implemented. RELAY_API_TOKEN remains a deployment-wide operator credential.",
                  "No project or environment management UI. Configuration is supplied through the process environment or hosting platform.",
                  "Deployment-wide operational surfaces. /metrics and /api/v1/chaos (when enabled) apply to the entire deployment. Keep chaos disabled on public instances.",
                  "Free-tier demo sleeping. On a sleeping instance, state and timers persist in PostgreSQL, but workers and timers resume only after the instance wakes.",
                  "Go module boundary. The sdk package is public, while workflow registration currently uses internal/engine inside this repository.",
                ].map((item) => (
                  <li key={item} className="flex gap-3 text-[14px] leading-[1.6] text-mist">
                    <span className="text-ember">→</span>
                    <span>{item}</span>
                  </li>
                ))}
              </ul>
            </section>
          </div>
        </div>
      </main>

      <div className="mx-auto max-w-[1200px] px-6">
        <SiteFooter />
      </div>
    </div>
  );
}

function DocSection({
  id,
  eyebrow,
  title,
  lede,
  children,
}: {
  id: string;
  eyebrow: string;
  title: string;
  lede: string;
  children: React.ReactNode;
}) {
  return (
    <section id={id} className="scroll-mt-28 rounded-[36px] border border-cloud bg-snow p-7 sm:p-9">
      <span className="font-mono text-[12px] text-ash">{eyebrow}</span>
      <h2 className="mt-2 text-[28px] font-semibold leading-[1.2] text-obsidian sm:text-[32px]">
        {title}
      </h2>
      <p className="mt-3 max-w-[680px] text-[15px] leading-[1.6] text-steel">{lede}</p>
      <div className="mt-7 space-y-6">{children}</div>
    </section>
  );
}

function CodeBlock({ label, code }: { label: string; code: string }) {
  return (
    <div className="overflow-hidden rounded-[24px] bg-graphite">
      <div className="flex items-center gap-2 border-b border-white/10 px-5 py-3">
        <span className="h-2.5 w-2.5 rounded-full bg-white/20" />
        <span className="h-2.5 w-2.5 rounded-full bg-white/20" />
        <span className="h-2.5 w-2.5 rounded-full bg-white/20" />
        <span className="ml-2 font-mono text-[11px] text-ash">{label}</span>
      </div>
      <pre className="overflow-x-auto p-5 font-mono text-[12px] leading-[1.75] text-mist sm:p-6">
        <code>{code}</code>
      </pre>
    </div>
  );
}

function ResponsibilityCard({ title, items }: { title: string; items: string[] }) {
  return (
    <div className="rounded-[24px] border border-cloud bg-snow p-5">
      <h3 className="text-[15px] font-semibold text-obsidian">{title}</h3>
      <ul className="mt-3 space-y-2 text-[13px] leading-[1.6] text-steel">
        {items.map((item) => (
          <li key={item} className="flex gap-2.5">
            <span className="text-ash">·</span>
            <span>{item}</span>
          </li>
        ))}
      </ul>
    </div>
  );
}

function EnvTable({
  title,
  rows,
}: {
  title: string;
  rows: { name: string; fallback: string; notes: string }[];
}) {
  return (
    <div>
      <h3 className="mb-3 text-[15px] font-semibold text-obsidian">{title}</h3>
      <div className="overflow-x-auto rounded-[24px] border border-cloud">
        <table className="w-full min-w-[620px] border-collapse text-left text-[13px]">
          <thead className="bg-[#fafafa] text-[12px] text-fog">
            <tr>
              <th className="px-4 py-3 font-medium">Variable</th>
              <th className="px-4 py-3 font-medium">Default</th>
              <th className="px-4 py-3 font-medium">Notes</th>
            </tr>
          </thead>
          <tbody className="divide-y divide-cloud">
            {rows.map((row) => (
              <tr key={row.name} className="align-top">
                <td className="whitespace-nowrap px-4 py-3 font-mono text-[12px] text-graphite">
                  {row.name}
                </td>
                <td className="max-w-[240px] break-words px-4 py-3 font-mono text-[12px] text-steel">
                  {row.fallback}
                </td>
                <td className="px-4 py-3 leading-[1.5] text-steel">{row.notes}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}
