import { formatTime } from "@/lib/format";
import type { ExecutionEvent } from "@/lib/types";

const EVENT_COLORS: Record<string, string> = {
  ExecutionStarted: "text-cyan-300",
  ActivityScheduled: "text-sky-300",
  ActivityCompleted: "text-emerald-300",
  ActivityFailed: "text-rose-300",
  TimerStarted: "text-amber-300",
  TimerFired: "text-amber-300",
  SignalReceived: "text-violet-300",
  WorkflowCompleted: "text-emerald-300",
  WorkflowFailed: "text-rose-300",
  WorkflowCancelled: "text-zinc-300",
};

// EventTimeline renders the raw history. Details/summary keeps payloads
// expandable without any client-side state.
export function EventTimeline({ events }: { events: ExecutionEvent[] }) {
  if (events.length === 0) {
    return <p className="text-sm text-zinc-500">No events recorded yet.</p>;
  }

  return (
    <ol className="max-h-[420px] space-y-2 overflow-y-auto pr-1">
      {events.map((event) => (
        <li key={event.seq} className="rounded-lg border border-white/5 bg-white/[0.02]">
          <details>
            <summary className="flex cursor-pointer list-none items-center gap-3 px-3 py-2 text-sm">
              <span className="w-7 text-right font-mono text-xs text-zinc-500">{event.seq}</span>
              <span className={`font-semibold ${EVENT_COLORS[event.type] ?? "text-zinc-300"}`}>
                {event.type}
              </span>
              <span className="ml-auto text-xs text-zinc-500">{formatTime(event.createdAt)}</span>
            </summary>
            <pre className="overflow-x-auto border-t border-white/5 px-3 py-2 text-xs text-zinc-300">
              {JSON.stringify(event.payload, null, 2)}
            </pre>
          </details>
        </li>
      ))}
    </ol>
  );
}
