import Link from "next/link";
import { ExecutionTable } from "@/components/ExecutionTable";
import { RefreshControls } from "@/components/RefreshControls";
import { StartExecution } from "@/components/StartExecution";
import { StatsBar } from "@/components/StatsBar";
import { api } from "@/lib/api-server";
import type { Execution, Stats, WorkflowInfo } from "@/lib/types";

const FILTERS = ["all", "running", "waiting", "compensating", "completed", "failed", "cancelled"] as const;

// The control plane: data is fetched and rendered on the server, filters
// live in the URL, and RefreshControls only nudges the render.
export default async function DashboardPage({
  searchParams,
}: {
  searchParams: Promise<{ status?: string; cursor?: string }>;
}) {
  const { status, cursor } = await searchParams;
  const active = status && status !== "all" ? status : null;

  let executions: Execution[] = [];
  let nextCursor: string | undefined;
  let error: string | null = null;
  let stats: Stats | null = null;
  let workflows: WorkflowInfo[] = [];
  try {
    const [page, nextStats] = await Promise.all([
      api.listExecutionsPage({ status: active ?? undefined, limit: 25, cursor }),
      api.getStats(),
    ]);
    executions = page.items;
    nextCursor = page.nextCursor;
    stats = nextStats;
  } catch (err) {
    error = err instanceof Error ? err.message : "The API is unreachable";
  }
  if (!error) {
    // Workflow discovery is optional so a dashboard can still render its
    // execution history against an older API that predates /workflows.
    try {
      workflows = await api.listWorkflows();
    } catch (err) {
      if (err && typeof err === "object" && "digest" in err) throw err;
      workflows = [];
    }
  }

  const pageHref = (next?: string) => {
    const params = new URLSearchParams();
    if (active) params.set("status", active);
    if (next) params.set("cursor", next);
    const qs = params.toString();
    return qs ? `/dashboard?${qs}` : "/dashboard";
  };

  return (
    <section>
      <header className="mb-10 flex flex-wrap items-end justify-between gap-6">
        <div>
          <span className="inline-flex items-center rounded-[12px] bg-ember px-2.5 py-1 text-[12px] font-medium leading-none text-snow">
            Control plane
          </span>
          <h1 className="mt-4 text-[40px] font-semibold leading-[1.12] tracking-normal text-obsidian sm:text-[56px]">
            Executions
          </h1>
          <p className="mt-3 text-[15px] text-steel">
            Showing {executions.length} execution{executions.length === 1 ? "" : "s"}
            {active ? ` (${active})` : ""}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-3">
          <StartExecution workflows={workflows} />
          <RefreshControls />
        </div>
      </header>

      {error ? (
        <div className="rounded-[36px] bg-slate p-7 text-snow">
          <span className="inline-flex items-center rounded-[12px] bg-ember px-2.5 py-1 text-[12px] font-medium leading-none text-snow">
            Offline
          </span>
          <h2 className="mt-4 text-[32px] font-bold leading-[1.28]">API unreachable</h2>
          <p className="mt-2 text-[15px] text-mist">{error}</p>
          <p className="mt-4 text-[13px] text-ash">
            Start the daemon with{" "}
            <code className="rounded-[12px] bg-graphite px-2.5 py-1 font-mono text-snow">
              go run ./cmd/relayd
            </code>{" "}
            and refresh.
          </p>
        </div>
      ) : (
        <>
          {stats && <StatsBar stats={stats} />}

          <nav className="mb-6 flex flex-wrap items-center gap-2">
            {FILTERS.map((filter) => {
              const isActive = (active ?? "all") === filter;
              return (
                <Link
                  key={filter}
                  href={filter === "all" ? "/dashboard" : `/dashboard?status=${filter}`}
                  className={`rounded-full px-4 py-1.5 text-[13px] font-normal capitalize transition-colors ${
                    isActive
                      ? "bg-obsidian text-snow"
                      : "border border-cloud bg-snow text-graphite hover:border-mist"
                  }`}
                >
                  {filter}
                </Link>
              );
            })}
          </nav>

          <ExecutionTable executions={executions} />

          {(cursor || nextCursor) && (
            <div className="mt-6 flex items-center justify-between gap-4">
              {cursor ? (
                <Link
                  href={pageHref()}
                  className="rounded-[14px] border border-cloud bg-snow px-4 py-2.5 text-[14px] text-graphite transition-colors hover:border-mist"
                >
                  ← First page
                </Link>
              ) : (
                <span />
              )}
              {nextCursor && (
                <Link
                  href={pageHref(nextCursor)}
                  className="btn-obsidian px-4 py-2.5 text-[14px] font-normal"
                >
                  Next page →
                </Link>
              )}
            </div>
          )}
        </>
      )}
    </section>
  );
}
