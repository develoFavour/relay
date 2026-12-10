import type { Stats } from "@/lib/types";

const STATUS_DOTS: Record<string, string> = {
  running: "bg-sky-400",
  waiting: "bg-amber-400",
  compensating: "bg-orange-400",
  cancelling: "bg-yellow-400",
  pending: "bg-zinc-400",
  completed: "bg-emerald-400",
  failed: "bg-rose-400",
  cancelled: "bg-zinc-500",
};

const STATUS_ORDER = [
  "running",
  "waiting",
  "compensating",
  "cancelling",
  "completed",
  "failed",
  "cancelled",
];

// StatsBar is the dashboard overview: execution counts per status and
// the size of the durable queue.
export function StatsBar({ stats }: { stats: Stats }) {
  const statuses = STATUS_ORDER.filter((status) => (stats.executionsByStatus[status] ?? 0) > 0);
  const queued = Object.values(stats.pendingTasksByKind).reduce((sum, n) => sum + n, 0);

  return (
    <div className="mb-6 flex flex-wrap items-center gap-x-6 gap-y-2 rounded-2xl border border-white/10 bg-white/[0.02] px-4 py-3 text-sm">
      {statuses.length === 0 && <span className="text-zinc-500">No executions yet.</span>}
      {statuses.map((status) => (
        <span key={status} className="flex items-center gap-2">
          <span className={`h-2 w-2 rounded-full ${STATUS_DOTS[status] ?? "bg-zinc-400"}`} />
          <span className="capitalize text-zinc-400">{status}</span>
          <span className="font-semibold tabular-nums">{stats.executionsByStatus[status]}</span>
        </span>
      ))}
      <span className="ml-auto flex items-center gap-4 text-xs text-zinc-500">
        <span>
          queued <span className="font-semibold tabular-nums text-zinc-300">{queued}</span>
        </span>
        <span>
          in flight <span className="font-semibold tabular-nums text-zinc-300">{stats.leasedTasks}</span>
        </span>
      </span>
    </div>
  );
}
