import Link from "next/link";
import { formatTime } from "@/lib/format";
import type { Execution } from "@/lib/types";
import { StatusBadge } from "./StatusBadge";

export function ExecutionTable({ executions }: { executions: Execution[] }) {
  if (executions.length === 0) {
    return (
      <div className="rounded-[36px] border border-cloud bg-snow px-7 py-16 text-center text-[15px] text-steel">
        No executions match this filter yet.
      </div>
    );
  }

  return (
    <div className="overflow-hidden rounded-[36px] border border-cloud bg-snow">
      <div className="overflow-x-auto">
        <table className="w-full text-[14px]">
          <thead className="border-b border-cloud bg-[#fafafa] text-left text-[12px] font-medium text-fog">
            <tr>
              <th className="px-7 py-4 font-medium">Execution ID</th>
              <th className="px-5 py-4 font-medium">Workflow</th>
              <th className="px-5 py-4 font-medium">Status</th>
              <th className="px-7 py-4 text-right font-medium">Started</th>
            </tr>
          </thead>
          <tbody>
            {executions.map((execution) => (
              <tr
                key={execution.id}
                className="border-t border-cloud transition-colors first:border-t-0 hover:bg-[#fafafa]"
              >
                <td className="px-7 py-4">
                  <Link
                    href={`/executions/${execution.id}`}
                    className="font-mono text-[13px] text-obsidian underline decoration-mist underline-offset-4 transition-colors hover:decoration-obsidian"
                  >
                    {execution.id}
                  </Link>
                </td>
                <td className="px-5 py-4">
                  <div className="flex items-center gap-2">
                    <span className="font-semibold text-obsidian">{execution.workflow}</span>
                    <span className="rounded-[12px] border border-cloud px-2 py-0.5 text-[12px] text-steel">
                      v{execution.version}
                    </span>
                  </div>
                </td>
                <td className="px-5 py-4">
                  <StatusBadge status={execution.status} />
                </td>
                <td className="px-7 py-4 text-right text-[13px] text-fog">
                  {formatTime(execution.createdAt)}
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </div>
  );
}
