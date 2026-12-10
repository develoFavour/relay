import type { Stats } from "@/lib/types";

const STATUS_ORDER = [
  "running",
  "waiting",
  "compensating",
  "cancelling",
  "completed",
  "failed",
  "cancelled",
];

// StatsBar is the dashboard overview: headline metrics in the editorial
// zinc grid, followed by a quiet status breakdown.
export function StatsBar({ stats }: { stats: Stats }) {
  const totalExecutions = Object.values(stats.executionsByStatus).reduce((sum, n) => sum + n, 0);
  const queued = Object.values(stats.pendingTasksByKind).reduce((sum, n) => sum + n, 0);
  const statuses = STATUS_ORDER.filter((status) => (stats.executionsByStatus[status] ?? 0) > 0);

  return (
    <div className="mb-10 rounded-[36px] border border-cloud bg-snow p-7">
      <div className="grid gap-8 sm:grid-cols-3">
        <div className="flex items-baseline gap-3">
          <span className="text-[40px] font-semibold leading-[1.12] tabular-nums text-obsidian sm:text-[56px]">
            {totalExecutions}
          </span>
          <span className="text-[14px] font-normal text-steel">total executions</span>
        </div>

        <div className="flex items-baseline gap-3">
          <span className="text-[40px] font-semibold leading-[1.12] tabular-nums text-obsidian sm:text-[56px]">
            {queued}
          </span>
          <span className="text-[14px] font-normal text-steel">queued tasks</span>
        </div>

        <div className="flex items-baseline gap-3">
          <span className="text-[40px] font-semibold leading-[1.12] tabular-nums text-obsidian sm:text-[56px]">
            {stats.leasedTasks}
          </span>
          <span className="text-[14px] font-normal text-steel">tasks in flight</span>
        </div>
      </div>

      {statuses.length > 0 && (
        <div className="mt-6 flex flex-wrap items-center gap-2 border-t border-cloud pt-5">
          {statuses.map((status) => {
            const isEmber = status === "failed" || status === "compensating";
            return (
              <span
                key={status}
                className={`inline-flex items-center gap-2 rounded-[12px] px-2.5 py-1 text-[13px] font-normal ${
                  isEmber
                    ? "bg-ember text-snow"
                    : "border border-cloud bg-snow text-graphite"
                }`}
              >
                <span className="capitalize">{status}</span>
                <span className="font-semibold tabular-nums">{stats.executionsByStatus[status]}</span>
              </span>
            );
          })}
        </div>
      )}
    </div>
  );
}
