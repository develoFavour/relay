import Link from "next/link";
import { ExecutionTable } from "@/components/ExecutionTable";
import { RefreshControls } from "@/components/RefreshControls";
import { StatsBar } from "@/components/StatsBar";
import { api } from "@/lib/api";
import type { Execution, Stats } from "@/lib/types";

const FILTERS = ["all", "running", "waiting", "compensating", "completed", "failed", "cancelled"] as const;

// The list page is a server component: data is fetched and rendered on the
// server, filters live in the URL, and RefreshControls only nudges it.
export default async function ExecutionsPage({
  searchParams,
}: {
  searchParams: Promise<{ status?: string }>;
}) {
  const { status } = await searchParams;

  let executions: Execution[] = [];
  let error: string | null = null;
  let stats: Stats | null = null;
  try {
    [executions, stats] = await Promise.all([api.listExecutions(), api.getStats()]);
  } catch (err) {
    error = err instanceof Error ? err.message : "The API is unreachable";
  }

  const active = status && status !== "all" ? status : null;
  const filtered = active ? executions.filter((execution) => execution.status === active) : executions;

  return (
    <section>
      <header className="mb-6 flex flex-wrap items-end justify-between gap-4">
        <div>
          <p className="text-[11px] uppercase tracking-[0.2em] text-cyan-300">Operations</p>
          <h1 className="mt-1 text-3xl font-bold">Executions</h1>
          <p className="mt-1 text-sm text-zinc-400">
            {executions.length} execution{executions.length === 1 ? "" : "s"} in the system
          </p>
        </div>
        <RefreshControls />
      </header>

      {error ? (
        <div className="rounded-2xl border border-amber-500/30 bg-amber-500/10 px-5 py-4 text-sm text-amber-100">
          <p className="font-semibold">API unreachable</p>
          <p className="mt-1 text-amber-200/80">{error}</p>
          <p className="mt-2 text-xs text-amber-200/60">
            Start it with <code className="rounded bg-black/30 px-1.5 py-0.5">go run ./cmd/relayd</code> and
            refresh.
          </p>
        </div>
      ) : (
        <>
          {stats && <StatsBar stats={stats} />}
          <nav className="mb-4 flex flex-wrap gap-2">
            {FILTERS.map((filter) => {
              const isActive = (active ?? "all") === filter;
              return (
                <Link
                  key={filter}
                  href={filter === "all" ? "/" : `/?status=${filter}`}
                  className={`rounded-full border px-3 py-1 text-xs font-semibold uppercase tracking-wider transition-colors ${
                    isActive
                      ? "border-cyan-400/50 bg-cyan-500/15 text-cyan-200"
                      : "border-white/10 bg-white/[0.02] text-zinc-400 hover:bg-white/[0.06]"
                  }`}
                >
                  {filter}
                </Link>
              );
            })}
          </nav>
          <ExecutionTable executions={filtered} />
        </>
      )}
    </section>
  );
}
