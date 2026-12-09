import Link from "next/link";
import { formatTime } from "@/lib/format";
import type { Execution } from "@/lib/types";
import { StatusBadge } from "./StatusBadge";

export function ExecutionTable({ executions }: { executions: Execution[] }) {
  if (executions.length === 0) {
    return (
      <div className="rounded-2xl border border-white/10 bg-white/[0.02] px-6 py-16 text-center text-zinc-400">
        No executions match this filter yet.
      </div>
    );
  }

  return (
    <div className="overflow-hidden rounded-2xl border border-white/10 bg-white/[0.02]">
      <table className="w-full text-sm">
        <thead className="text-left text-[11px] uppercase tracking-wider text-zinc-500">
          <tr>
            <th className="px-4 py-3 font-medium">Execution</th>
            <th className="px-4 py-3 font-medium">Workflow</th>
            <th className="px-4 py-3 font-medium">Status</th>
            <th className="px-4 py-3 font-medium">Started</th>
          </tr>
        </thead>
        <tbody>
          {executions.map((execution) => (
            <tr key={execution.id} className="border-t border-white/5 transition-colors hover:bg-white/[0.04]">
              <td className="px-4 py-3">
                <Link
                  href={`/executions/${execution.id}`}
                  className="font-mono text-xs text-cyan-300 hover:underline"
                >
                  {execution.id}
                </Link>
              </td>
              <td className="px-4 py-3 font-medium">
                {execution.workflow} <span className="text-zinc-500">v{execution.version}</span>
              </td>
              <td className="px-4 py-3">
                <StatusBadge status={execution.status} />
              </td>
              <td className="px-4 py-3 text-xs text-zinc-400">{formatTime(execution.createdAt)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
