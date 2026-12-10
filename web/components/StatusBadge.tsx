import type { ExecutionStatus } from "@/lib/types";

const STATUS_STYLES: Record<ExecutionStatus, string> = {
  pending: "bg-zinc-500/15 text-zinc-300 ring-zinc-500/30",
  running: "bg-sky-500/15 text-sky-300 ring-sky-500/30",
  waiting: "bg-amber-500/15 text-amber-300 ring-amber-500/30",
  compensating: "bg-orange-500/15 text-orange-300 ring-orange-500/30",
  cancelling: "bg-yellow-500/15 text-yellow-300 ring-yellow-500/30",
  completed: "bg-emerald-500/15 text-emerald-300 ring-emerald-500/30",
  failed: "bg-rose-500/15 text-rose-300 ring-rose-500/30",
  cancelled: "bg-zinc-500/15 text-zinc-400 ring-zinc-500/30",
};

export function StatusBadge({ status }: { status: ExecutionStatus }) {
  return (
    <span
      className={`inline-flex items-center rounded-full px-2.5 py-0.5 text-[11px] font-semibold uppercase tracking-wider ring-1 ${
        STATUS_STYLES[status] ?? STATUS_STYLES.pending
      }`}
    >
      {status}
    </span>
  );
}
