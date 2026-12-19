import Link from "next/link";
import type { Metadata } from "next";
import { GITHUB_URL, SiteFooter, SiteHeader } from "@/components/site-chrome";

export const metadata: Metadata = {
  title: "Developer docs — Relay",
  description:
    "How to self-host Relay, write Go workflows, call the REST API, and configure the durable execution engine.",
};

const TOC = [
  { href: "#overview", label: "Overview" },
  { href: "#quickstart", label: "Quickstart" },
  { href: "#sdk", label: "Workflows & SDK" },
  { href: "#api", label: "REST API" },
  { href: "#configuration", label: "Configuration" },
  { href: "#cli", label: "CLI" },
  { href: "#boundaries", label: "Boundaries" },
];

const ADOPTION_STEPS = [
  {
    n: "01",
    title: "Write workflows in Go",
    body: "Use the SDK for activities, durable sleeps, signals and sagas. Keep workflow code deterministic.",
  },
  {
    n: "02",
    title: "Register them in relayd",
    body: "Add a Register(registry) call in cmd/relayd/main.go. Workflows compile into the same binary as the API and workers.",
  },
  {
    n: "03",
    title: "Run it next to Postgres",
    body: "Start relayd with environment variables. Migrations run at boot; no broker or extra service is required.",
  },
  {
    n: "04",
    title: "Trigger and operate",
    body: "Your backend starts runs over HTTP with the bearer token or CLI. The dashboard handles inspection, signals and cancellation.",
  },
];

const ENDPOINTS: {
  method: "GET" | "POST";
  path: string;
  purpose: string;
  isPublic?: boolean;
}[] = [
  { method: "GET", path: "/metrics", purpose: "Prometheus metrics", isPublic: true },
  { method: "GET", path: "/api/v1/health", purpose: "Liveness and database reachability", isPublic: true },
  { method: "POST", path: "/api/v1/auth/login", purpose: "Exchange email/password for a session token", isPublic: true },
  { method: "POST", path: "/api/v1/auth/signup", purpose: "Create an account and session (when signup is enabled)", isPublic: true },
  { method: "POST", path: "/api/v1/auth/logout", purpose: "Revoke the current session" },
  { method: "GET", path: "/api/v1/auth/me", purpose: "Current principal (session or token)" },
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
  { name: "RELAY_API_TOKEN", fallback: "(empty)", notes: "Bearer token for machine clients. Empty disables bearer auth." },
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
              Developer docs
            </span>
            <span className="rounded-[12px] border border-cloud bg-snow px-2.5 py-1 text-[12px] leading-none text-steel">
              Self-hosted · Go · PostgreSQL
            </span>
          </div>
          <h1 className="mt-6 max-w-[820px] text-[40px] font-semibold leading-[1.08] tracking-[-0.02em] text-obsidian sm:text-[56px]">
            Plug Relay into your system.
          </h1>
          <p className="mt-5 max-w-[720px] text-[15px] leading-[1.6] text-steel sm:text-[18px]">
            Relay is self-hosted by design. Write workflows in Go, compile them into{" "}
            <code className="rounded-[8px] bg-paper px-1.5 py-0.5 font-mono text-[13px] text-graphite">
              relayd
            </code>
            , run it next to Postgres, then trigger runs over HTTP or the CLI. There is no cloud
            project to create and no remote worker to connect.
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
              title="How an engineer adopts Relay today"
              lede="One Go binary serves the HTTP API and runs the worker pool. Postgres stores executions, events and tasks."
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
                  title="Relay owns"
                  items={[
                    "The append-only event log and deterministic replay",
                    "The task queue, leases, heartbeats, retries and reaper",
                    "Durable timers and signals",
                    "Cancellation and saga compensation",
                    "The dashboard, SSE streams and Prometheus metrics",
                  ]}
                />
                <ResponsibilityCard
                  title="Your application owns"
                  items={[
                    "Workflow and activity code compiled into relayd",
                    "Business rules, workflow versions and input validation",
                    "Honoring activity idempotency keys in external services",
                    "Deployment config and secrets",
                    "Starting runs and sending signals from your backend",
                  ]}
                />
              </div>

              <div className="rounded-[24px] border border-cloud bg-snow p-5">
                <p className="text-[13px] leading-[1.6] text-steel">
                  <span className="font-semibold text-obsidian">Not a hosted platform:</span> there is
                  no projects or environments page, no API-key management UI, and no remote worker
                  protocol yet. Those limits are spelled out in{" "}
                  <a href="#boundaries" className="font-medium text-graphite underline decoration-mist underline-offset-2 hover:text-obsidian">
                    Boundaries
                  </a>
                  .
                </p>
              </div>
            </DocSection>

            {/* Quickstart */}
            <DocSection
              id="quickstart"
              eyebrow="02 / Quickstart"
              title="Run it locally in a minute"
              lede="Relay needs Go 1.27+ and Docker for the local Postgres. relayd does not load .env automatically; export variables in your shell or platform."
            >
              <CodeBlock
                label="terminal — start the engine"
                code={`docker compose up -d db
export RELAY_API_TOKEN=dev-api-token
export ADMIN_EMAIL=admin@relay.local
export ADMIN_PASSWORD=dev-admin-password
go run ./cmd/relayd`}
              />
              <CodeBlock
                label="terminal — start a run"
                code={`curl -s -X POST http://localhost:8080/api/v1/executions \\
  -H 'Authorization: Bearer dev-api-token' \\
  -H 'Content-Type: application/json' \\
  -d '{"workflow":"hello","version":1,"input":{"name":"favour"}}'`}
              />
              <div className="rounded-[24px] border border-cloud bg-[#fafafa] p-5 text-[13px] leading-[1.6] text-steel">
                The dashboard is a separate Next.js app that calls the API server-side from{" "}
                <code className="rounded-[8px] bg-paper px-1.5 py-0.5 font-mono text-[12px] text-graphite">
                  API_URL
                </code>{" "}
                (default{" "}
                <code className="rounded-[8px] bg-paper px-1.5 py-0.5 font-mono text-[12px] text-graphite">
                  http://localhost:8080
                </code>
                ). Run{" "}
                <code className="rounded-[8px] bg-paper px-1.5 py-0.5 font-mono text-[12px] text-graphite">
                  cd web &amp;&amp; npm install &amp;&amp; npm run dev
                </code>{" "}
                or open the{" "}
                <Link href="/dashboard" className="font-medium text-graphite underline decoration-mist underline-offset-2 hover:text-obsidian">
                  live dashboard
                </Link>
                .
              </div>
            </DocSection>

            {/* SDK */}
            <DocSection
              id="sdk"
              eyebrow="03 / Workflows & SDK"
              title="Deterministic orchestration, ordinary Go activities"
              lede="A workflow gets time, randomness, UUIDs, activities, sleeps and signals only through sdk.Context. That is what makes replay safe."
            >
              <CodeBlock
                label="workflow — Go SDK"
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
                label="activity — side effect"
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
                  <h3 className="text-[15px] font-semibold text-obsidian">What the SDK gives you</h3>
                  <ul className="mt-3 space-y-2 text-[13px] leading-[1.6] text-steel">
                    <li><code className="font-mono text-[12px] text-graphite">ctx.Activity</code> — run a keyed side effect and record its result.</li>
                    <li><code className="font-mono text-[12px] text-graphite">ctx.Sleep</code> — durable timer; no process is held open.</li>
                    <li><code className="font-mono text-[12px] text-graphite">ctx.WaitForSignal</code> — wait for an external message.</li>
                    <li><code className="font-mono text-[12px] text-graphite">sdk.NewSaga</code> — register reverse-order rollback actions.</li>
                  </ul>
                </div>
                <div className="rounded-[24px] border border-cloud bg-[#fafafa] p-5">
                  <h3 className="text-[15px] font-semibold text-obsidian">Register in relayd</h3>
                  <p className="mt-3 text-[13px] leading-[1.6] text-steel">
                    Registration currently lives inside the same Go module, in{" "}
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
                Keep workflows deterministic: do not call <code className="font-mono text-[12px] text-graphite">time.Now</code>,{" "}
                <code className="font-mono text-[12px] text-graphite">rand</code> or external I/O directly inside a workflow. Use{" "}
                <code className="font-mono text-[12px] text-graphite">ctx.Now()</code>,{" "}
                <code className="font-mono text-[12px] text-graphite">ctx.Rand()</code>,{" "}
                <code className="font-mono text-[12px] text-graphite">ctx.UUID()</code> and activities instead. Version workflows
                before changing in-flight behaviour.
              </p>
            </DocSection>

            {/* API */}
            <DocSection
              id="api"
              eyebrow="04 / REST API"
              title="Trigger, inspect and control runs over HTTP"
              lede="Responses use a consistent envelope: {data: ...} on success and {error: {code, message}} on failure. Every response carries X-Request-Id."
            >
              <CodeBlock
                label="terminal — start, inspect and signal"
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

              <div className="grid gap-4 md:grid-cols-2">
                <div className="rounded-[24px] border border-cloud bg-[#fafafa] p-5">
                  <h3 className="text-[15px] font-semibold text-obsidian">Bearer token — machine clients</h3>
                  <p className="mt-2 text-[13px] leading-[1.6] text-steel">
                    Send <code className="font-mono text-[12px] text-graphite">Authorization: Bearer $RELAY_API_TOKEN</code>. This is the
                    operator scope: it can see and control every execution and starts unowned runs. Keep it
                    server-side or in CLI environments, never in a browser.
                  </p>
                </div>
                <div className="rounded-[24px] border border-cloud bg-[#fafafa] p-5">
                  <h3 className="text-[15px] font-semibold text-obsidian">Dashboard session — account scoped</h3>
                  <p className="mt-2 text-[13px] leading-[1.6] text-steel">
                    The browser holds an HttpOnly <code className="font-mono text-[12px] text-graphite">relay_session</code> cookie and
                    calls the API through the dashboard&apos;s BFF proxy. A session only lists, starts and controls
                    executions it owns; other accounts&apos; IDs return 404.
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
              lede="All variables have defaults. Production deployments should explicitly set DATABASE_URL, RELAY_API_TOKEN and CORS_ORIGINS, plus ADMIN_EMAIL and ADMIN_PASSWORD for the first account."
            >
              <EnvTable title="Runtime" rows={RUNTIME_ENV} />
              <EnvTable title="Auth & dashboard" rows={AUTH_ENV} />
              <p className="text-[13px] leading-[1.6] text-steel">
                Dashboard deployment only needs{" "}
                <code className="rounded-[8px] bg-paper px-1.5 py-0.5 font-mono text-[12px] text-graphite">API_URL</code> (server-side, default{" "}
                <code className="rounded-[8px] bg-paper px-1.5 py-0.5 font-mono text-[12px] text-graphite">http://localhost:8080</code>). Do not
                expose a bearer token to the browser. For a private deployment, set{" "}
                <code className="rounded-[8px] bg-paper px-1.5 py-0.5 font-mono text-[12px] text-graphite">SIGNUP_ENABLED=false</code>.
              </p>
            </DocSection>

            {/* CLI */}
            <DocSection
              id="cli"
              eyebrow="06 / CLI"
              title="Operate Relay from a terminal"
              lede="relay-cli talks to a running API. The base URL defaults to $RELAY_API_URL or http://localhost:8080 and can be overridden with -api URL. Export RELAY_API_TOKEN when the API requires auth."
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

            {/* Boundaries */}
            <section
              id="boundaries"
              className="scroll-mt-28 rounded-[36px] bg-graphite p-7 sm:p-9"
            >
              <span className="rounded-[12px] bg-ember px-2.5 py-1 text-[12px] font-medium leading-none text-snow">
                Honest boundaries
              </span>
              <h2 className="mt-5 text-[28px] font-semibold leading-[1.2] text-snow sm:text-[32px]">
                What Relay is — and isn&apos;t yet.
              </h2>
              <p className="mt-3 max-w-[640px] text-[14px] leading-[1.6] text-mist">
                Relay is a self-hosted durable execution engine and reference implementation. Knowing the
                edge of the product is part of using it well.
              </p>
              <ul className="mt-7 grid gap-x-8 gap-y-4 md:grid-cols-2">
                {[
                  "Self-hosted only: workflows compile into relayd. There is no hosted control plane, remote worker registration, or SDK for other languages.",
                  "One operator token: RELAY_API_TOKEN is a deployment-wide bearer credential, not per-account API keys. Dashboard accounts are isolated by execution ownership.",
                  "No projects or environments pages: configuration lives in the process environment or hosting platform, not in the dashboard.",
                  "Global operational surfaces: /metrics and /api/v1/chaos (when enabled) apply to the whole deployment. Leave chaos off on public instances.",
                  "Free-tier demo caveat: Render sleeps when idle. State and timers persist in Postgres, but workers and timers only run while the instance is awake.",
                  "Go SDK boundary: the sdk package is public, but workflow registration currently uses internal/engine inside this module.",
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
