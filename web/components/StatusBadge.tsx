import type { ExecutionStatus } from "@/lib/types";

const STATUS_STYLES: Record<ExecutionStatus, string> = {
  pending: "border border-cloud bg-snow text-fog",
  running: "bg-graphite text-snow",
  waiting: "bg-iron text-snow",
  compensating: "bg-ember text-snow",
  cancelling: "bg-iron text-snow",
  completed: "border border-cloud bg-snow text-graphite",
  failed: "bg-ember text-snow",
  cancelled: "border border-cloud bg-[#fafafa] text-fog",
};

export function StatusBadge({ status }: { status: ExecutionStatus }) {
  return (
    <span
      className={`inline-flex items-center rounded-[12px] px-2.5 py-1 text-[12px] font-medium leading-none capitalize ${
        STATUS_STYLES[status] ?? STATUS_STYLES.pending
      }`}
    >
      {status}
    </span>
  );
}
