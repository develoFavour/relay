import Link from "next/link";
import { StatusBadge } from "@/components/StatusBadge";

const GITHUB_URL = "https://github.com/develoFavour/relay";

const FEATURES = [
  {
    icon: "▣",
    title: "Durable execution",
    body: "A crash mid-process is boring. The workflow resumes from the last recorded decision instead of starting over or guessing.",
    tags: ["Replay", "Leases"],
  },
  {
    icon: "◈",
    title: "Exactly-once effects",
    body: "The engine may retry. Your side effects still land once, because every step carries a stable idempotency key.",
    tags: ["Idempotency", "Dedup"],
  },
  {
    icon: "◷",
    title: "Timers & signals",
    body: "Sleep for days or wait for a human approval without holding a process open. Both survive restarts.",
    tags: ["Human-in-the-loop", "Scheduling"],
  },
  {
    icon: "↺",
    title: "Sagas & compensation",
    body: "Failed and cancelled runs undo their completed steps in reverse order, as durably as the forward path.",
    tags: ["Rollback", "Cancellation"],
  },
  {
    icon: "◉",
    title: "Observable by construction",
    body: "Every step is an event in an append-only log. Inspect, filter and replay any run from the dashboard.",
    tags: ["SSE", "Event log"],
  },
  {
    icon: "⚡",
    title: "Chaos-tested",
    body: "Inject failures and latency on purpose, then watch recovery instead of hoping for it.",
    tags: ["Fault injection", "Recovery"],
  },
];

const PAIN_POINTS = [
  "A crash between two steps loses the whole process.",
  "A retry double-charges a customer.",
  "A timer dies with the process that set it.",
  "Half-finished bookings with no way to unwind them.",
  "No history to explain what actually happened.",
  "Every team re-builds the same retry logic, badly.",
];

const STEPS = [
  {
    n: "01",
    title: "Write",
    body: "A workflow is a Go function. Side effects are activities with an idempotency key.",
  },
  {
    n: "02",
    title: "Record",
    body: "Each decision is appended to an event log in Postgres. Work is queued as durable tasks.",
  },
  {
    n: "03",
    title: "Replay",
    body: "After a crash the workflow re-runs, returns recorded results, and continues where it stopped.",
  },
];

const STATS = [
  { n: "5", label: "core primitives" },
  { n: "1", label: "database dependency" },
  { n: "0", label: "duplicate side effects by design" },
  { n: "MIT", label: "open source license" },
];

const BOOKING_SNIPPET = `func Booking(ctx *sdk.Context, input json.RawMessage) (result any, err error) {
	saga := sdk.NewSaga(ctx)
	defer func() { err = saga.Compensate(err) }()

	var flight Flight
	if err = ctx.Activity("reserve-flight", input).Get(&flight); err != nil {
		return nil, err
	}
	saga.OnRollback(func() error {
		return ctx.Activity("release-flight", flight.ID).Get(nil)
	})

	// durable wait: no process is held open
	if err = ctx.Sleep(24 * time.Hour); err != nil {
		return nil, err
	}
	var approval Approval
	if err = ctx.WaitForSignal("approval").Get(&approval); err != nil {
		return nil, err
	}
	return charge(ctx, input)
}`;

const PREVIEW_EVENTS = [
  { seq: 1, type: "ExecutionStarted", detail: "travel-booking v1", tone: "bg-ash" },
  { seq: 2, type: "ActivityScheduled", detail: "travel.reserve-flight", tone: "bg-graphite" },
  { seq: 3, type: "ActivityCompleted", detail: "travel.reserve-flight", tone: "bg-graphite" },
  { seq: 4, type: "TimerStarted", detail: "sleep 2.0s", tone: "bg-fog" },
  { seq: 5, type: "SignalReceived", detail: "approval", tone: "bg-iron" },
  { seq: 6, type: "ActivityScheduled", detail: "travel.charge-card", tone: "bg-ember" },
];

export default function LandingPage() {
  return (
    <div className="min-h-screen">
      <header className="sticky top-0 z-20 border-b border-cloud bg-snow/95 backdrop-blur-sm">
        <div className="mx-auto flex max-w-[1200px] items-center justify-between px-6 py-4">
          <Link
            href="/"
            className="flex items-center gap-2.5 text-[18px] font-semibold tracking-tight text-obsidian"
          >
            <span className="inline-flex h-7 w-7 items-center justify-center rounded-[12px] bg-obsidian text-xs font-bold text-snow">
              R
            </span>
            <span>Relay</span>
          </Link>

          <nav className="hidden items-center gap-8 text-[14px] font-normal text-graphite sm:flex">
            <Link href="/dashboard" className="transition-colors hover:text-obsidian">
              Dashboard
            </Link>
            <a href={GITHUB_URL} className="transition-colors hover:text-obsidian">
              GitHub
            </a>
          </nav>

          <Link
            href="/dashboard"
            className="btn-obsidian inline-flex items-center gap-2 !rounded-full px-4 py-2 text-[14px] font-normal"
          >
            Open dashboard
          </Link>
        </div>
      </header>

      <main className="mx-auto max-w-[1200px] px-6 py-12 sm:py-16">
      {/* Hero */}
      <section className="pt-4 sm:pt-10">
        <div className="flex flex-wrap items-center gap-2">
          <span className="rounded-[12px] bg-ember px-2.5 py-1 text-[12px] font-medium leading-none text-snow">
            Open source
          </span>
          <span className="rounded-[12px] border border-cloud bg-snow px-2.5 py-1 text-[12px] leading-none text-steel">
            Go · PostgreSQL · MIT
          </span>
        </div>

        <h1 className="mt-6 max-w-[900px] text-[40px] font-semibold leading-[1.08] tracking-[-0.02em] text-obsidian sm:text-[56px] lg:text-[64px]">
          Multi-step workflows that survive crashes.
        </h1>
        <p className="mt-6 max-w-[640px] text-[15px] leading-[1.6] text-steel sm:text-[18px]">
          Relay is a durable execution engine for Go. Write your process as ordinary code: every
          decision lands in an append-only event log, a restart replays it exactly, and
          idempotency keys keep side effects exactly-once.
        </p>

        <div className="mt-8 flex flex-wrap items-center gap-3">
          <Link href="/dashboard" className="btn-obsidian px-6 py-3 text-[14px]">
            Open the dashboard →
          </Link>
          <a
            href={GITHUB_URL}
            className="rounded-[14px] border border-cloud bg-snow px-6 py-3 text-[14px] text-graphite transition-colors hover:border-mist"
          >
            View source
          </a>
        </div>

        <div className="mt-6 flex flex-wrap gap-x-5 gap-y-1 text-[12px] text-fog">
          <span>No broker required</span>
          <span>·</span>
          <span>Postgres-backed queue</span>
          <span>·</span>
          <span>Deterministic replay</span>
          <span>·</span>
          <span>Single Go binary</span>
        </div>
      </section>

      {/* Product preview */}
      <section className="pt-12 sm:pt-16">
        <div className="overflow-hidden rounded-[36px] border border-cloud bg-snow">
          <div className="flex flex-wrap items-center justify-between gap-3 border-b border-cloud px-7 py-5">
            <div className="flex items-baseline gap-3">
              <span className="text-[20px] font-semibold text-obsidian">travel-booking</span>
              <span className="rounded-[12px] border border-cloud px-2 py-0.5 text-[12px] text-steel">
                v1
              </span>
            </div>
            <div className="flex items-center gap-3">
              <span className="flex items-center gap-2 text-[12px] text-steel">
                <span className="h-2 w-2 rounded-full bg-obsidian" />
                Live
              </span>
              <StatusBadge status="waiting" />
            </div>
          </div>
          <div className="grid gap-0 lg:grid-cols-[1fr_320px]">
            <ul className="divide-y divide-cloud">
              {PREVIEW_EVENTS.map((event) => (
                <li key={event.seq} className="flex items-center gap-4 px-7 py-3.5 text-[13px]">
                  <span className="w-5 text-right font-mono text-[12px] text-ash">{event.seq}</span>
                  <span className={`h-1.5 w-1.5 rounded-full ${event.tone}`} />
                  <span className="w-[150px] font-medium text-graphite">{event.type}</span>
                  <span className="truncate font-mono text-[12px] text-fog">{event.detail}</span>
                </li>
              ))}
            </ul>
            <div className="border-t border-cloud bg-[#fafafa] p-7 lg:border-l lg:border-t-0">
              <p className="text-[12px] font-medium uppercase tracking-wide text-fog">Waiting on</p>
              <p className="mt-2 text-[15px] font-semibold text-obsidian">approval signal</p>
              <p className="mt-1 text-[13px] leading-[1.5] text-steel">
                The timer already fired. The workflow holds no process while it waits for a human.
              </p>
              <div className="mt-5 rounded-[14px] border border-cloud bg-snow px-3 py-2 font-mono text-[11px] text-graphite">
                POST /executions/…/signals/approval
              </div>
            </div>
          </div>
        </div>
      </section>

      {/* Features */}
      <section className="pt-20">
        <SectionIntro
          badge="What it gives you"
          title="The reliability layer, not another app."
          lede="Relay focuses on the unglamorous guarantees that make multi-step processes trustworthy."
        />
        <div className="mt-8 grid gap-4 md:grid-cols-2 lg:grid-cols-3">
          {FEATURES.map((feature) => (
            <article key={feature.title} className="rounded-[36px] border border-cloud bg-snow p-7">
              <span className="inline-flex h-10 w-10 items-center justify-center rounded-[12px] bg-paper text-[16px] text-graphite">
                {feature.icon}
              </span>
              <h3 className="mt-5 text-[20px] font-semibold leading-[1.3] text-obsidian">{feature.title}</h3>
              <p className="mt-2 text-[14px] leading-[1.6] text-steel">{feature.body}</p>
              <div className="mt-5 flex flex-wrap gap-2">
                {feature.tags.map((tag) => (
                  <span
                    key={tag}
                    className="rounded-[12px] border border-cloud px-2 py-0.5 text-[12px] text-graphite"
                  >
                    {tag}
                  </span>
                ))}
              </div>
            </article>
          ))}
        </div>
      </section>

      {/* Dark band: the problem */}
      <section className="pt-20">
        <div className="rounded-[36px] bg-graphite p-8 sm:p-12">
          <span className="rounded-[12px] bg-ember px-2.5 py-1 text-[12px] font-medium leading-none text-snow">
            Why it exists
          </span>
          <h2 className="mt-5 max-w-[720px] text-[32px] font-bold leading-[1.2] text-snow sm:text-[40px]">
            The hard part was never writing the steps.
          </h2>
          <p className="mt-3 max-w-[560px] text-[15px] leading-[1.6] text-mist">
            It is what happens when the process dies between them. Every item below is a bug class
            Relay is designed to remove.
          </p>
          <ul className="mt-8 grid gap-x-10 gap-y-4 sm:grid-cols-2">
            {PAIN_POINTS.map((point) => (
              <li key={point} className="flex gap-3 text-[15px] leading-[1.5] text-mist">
                <span className="text-ember">→</span>
                <span>{point}</span>
              </li>
            ))}
          </ul>
        </div>
      </section>

      {/* How it works */}
      <section className="pt-20">
        <SectionIntro
          badge="How it works"
          title="Three moves, on repeat."
          lede="The event log is the source of truth. State is a fold over events, nothing more."
        />
        <div className="mt-8 grid gap-4 md:grid-cols-3">
          {STEPS.map((step) => (
            <article key={step.n} className="rounded-[36px] border border-cloud bg-snow p-7">
              <span className="font-mono text-[12px] text-ash">{step.n}</span>
              <h3 className="mt-4 text-[20px] font-semibold text-obsidian">{step.title}</h3>
              <p className="mt-2 text-[14px] leading-[1.6] text-steel">{step.body}</p>
            </article>
          ))}
        </div>
      </section>

      {/* Code */}
      <section className="pt-20">
        <div className="grid items-center gap-8 lg:grid-cols-2">
          <div>
            <span className="rounded-[12px] border border-cloud bg-snow px-2.5 py-1 text-[12px] leading-none text-steel">
              Developer experience
            </span>
            <h2 className="mt-5 text-[32px] font-semibold leading-[1.2] text-obsidian sm:text-[40px]">
              Looks like Go. Behaves like a durable system.
            </h2>
            <p className="mt-4 max-w-[480px] text-[15px] leading-[1.6] text-steel">
              No state machines to configure, no YAML graph to maintain. The workflow is code you
              can read, test and step through. The engine supplies the determinism.
            </p>
            <div className="mt-6 flex flex-wrap gap-3">
              <Link href="/dashboard" className="btn-obsidian px-5 py-2.5 text-[14px]">
                Explore executions
              </Link>
              <a
                href={`${GITHUB_URL}/tree/main/docs/adr`}
                className="rounded-[14px] border border-cloud bg-snow px-5 py-2.5 text-[14px] text-graphite transition-colors hover:border-mist"
              >
                Read the ADRs
              </a>
            </div>
          </div>
          <div className="overflow-hidden rounded-[36px] bg-graphite">
            <div className="flex items-center gap-2 border-b border-white/10 px-6 py-4">
              <span className="h-2.5 w-2.5 rounded-full bg-white/20" />
              <span className="h-2.5 w-2.5 rounded-full bg-white/20" />
              <span className="h-2.5 w-2.5 rounded-full bg-white/20" />
              <span className="ml-3 font-mono text-[12px] text-ash">examples/travel/booking.go</span>
            </div>
            <pre className="overflow-x-auto p-6 font-mono text-[12px] leading-[1.7] text-mist">
              <code>{BOOKING_SNIPPET}</code>
            </pre>
          </div>
        </div>
      </section>

      {/* Stats */}
      <section className="pt-20">
        <div className="grid gap-8 rounded-[36px] border border-cloud bg-snow p-8 sm:grid-cols-4 sm:p-10">
          {STATS.map((stat) => (
            <div key={stat.label} className="flex items-baseline gap-3">
              <span className="text-[40px] font-semibold leading-none text-obsidian sm:text-[56px]">
                {stat.n}
              </span>
              <span className="text-[14px] leading-[1.4] text-steel">{stat.label}</span>
            </div>
          ))}
        </div>
      </section>

      {/* CTA */}
      <section className="pt-20">
        <div className="flex flex-wrap items-end justify-between gap-8 rounded-[36px] border border-cloud bg-snow p-8 sm:p-12">
          <div>
            <span className="rounded-[12px] bg-ember px-2.5 py-1 text-[12px] font-medium leading-none text-snow">
              Try it
            </span>
            <h2 className="mt-5 text-[32px] font-semibold leading-[1.15] text-obsidian sm:text-[40px]">
              Run it in a minute.
            </h2>
            <p className="mt-2 text-[14px] text-steel">
              Postgres in Docker, one Go binary, the dashboard on top.
            </p>
            <pre className="mt-5 overflow-x-auto rounded-[14px] bg-paper px-4 py-3 font-mono text-[13px] leading-[1.7] text-graphite">
              <code>{`docker compose up -d db
go run ./cmd/relayd
cd web && npm install && npm run dev`}</code>
            </pre>
          </div>
          <Link href="/dashboard" className="btn-obsidian px-6 py-3 text-[14px]">
            Open the dashboard →
          </Link>
        </div>
      </section>

      {/* Footer */}
      <footer className="mt-20 flex flex-wrap items-center justify-between gap-4 border-t border-cloud pt-8 pb-4 text-[13px] text-fog">
        <div className="flex items-center gap-2.5">
          <span className="inline-flex h-6 w-6 items-center justify-center rounded-[8px] bg-obsidian text-[11px] font-bold text-snow">
            R
          </span>
          <span>Relay · durable execution for Go</span>
        </div>
        <nav className="flex flex-wrap items-center gap-6">
          <Link href="/dashboard" className="transition-colors hover:text-obsidian">
            Dashboard
          </Link>
          <a href={GITHUB_URL} className="transition-colors hover:text-obsidian">
            GitHub
          </a>
          <a href={`${GITHUB_URL}/tree/main/docs/adr`} className="transition-colors hover:text-obsidian">
            ADRs
          </a>
          <span>MIT</span>
        </nav>
      </footer>
      </main>
    </div>
  );
}

function SectionIntro({ badge, title, lede }: { badge: string; title: string; lede: string }) {
  return (
    <div className="max-w-[640px]">
      <span className="rounded-[12px] border border-cloud bg-snow px-2.5 py-1 text-[12px] leading-none text-steel">
        {badge}
      </span>
      <h2 className="mt-5 text-[32px] font-semibold leading-[1.2] text-obsidian sm:text-[40px]">{title}</h2>
      <p className="mt-3 text-[15px] leading-[1.6] text-steel">{lede}</p>
    </div>
  );
}
