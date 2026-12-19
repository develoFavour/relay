import { eventSubject } from "@/lib/events";
import { formatTime } from "@/lib/format";
import type { ExecutionEvent } from "@/lib/types";

const EMBER_EVENTS = new Set([
  "ActivityFailed",
  "WorkflowFailed",
  "WorkflowCancelRequested",
]);

// EventTimeline renders the raw history. Details/summary keeps payloads
// expandable without client state. upToSeq dims events after the replay
// position; onSelect jumps the replay to an event.
export function EventTimeline({
  events,
  upToSeq,
  onSelect,
}: {
  events: ExecutionEvent[];
  upToSeq?: number;
  onSelect?: (seq: number) => void;
}) {
  if (events.length === 0) {
    return <p className="text-[14px] text-fog">No events recorded yet.</p>;
  }

  return (
    <ol className="max-h-[440px] space-y-2 overflow-y-auto pr-1">
      {events.map((event) => {
        const dimmed = upToSeq !== undefined && event.seq > upToSeq;
        const isEmber = EMBER_EVENTS.has(event.type);
        const subject = eventSubject(event);
        return (
          <li
            key={event.seq}
            className={`rounded-[14px] border border-cloud bg-[#fafafa] transition-opacity ${
              dimmed ? "opacity-40" : ""
            }`}
          >
            <details>
              <summary className="flex cursor-pointer list-none items-center gap-3 px-4 py-3 text-[14px]">
                <span className="w-6 text-right font-mono text-[12px] text-fog">{event.seq}</span>
                <span className={`shrink-0 font-semibold ${isEmber ? "text-ember" : "text-obsidian"}`}>
                  {event.type}
                </span>
                {subject && (
                  <span
                    title={subject}
                    className="min-w-0 flex-1 truncate font-mono text-[12px] text-steel"
                  >
                    {subject}
                  </span>
                )}
                <span className="ml-auto shrink-0 text-[12px] text-fog">
                  {formatTime(event.createdAt)}
                </span>
                {onSelect && (
                  <button
                    type="button"
                    onClick={(click) => {
                      click.preventDefault();
                      click.stopPropagation();
                      onSelect(event.seq);
                    }}
                    className="rounded-[12px] border border-cloud bg-snow px-2.5 py-1 text-[12px] text-graphite transition-colors hover:border-obsidian hover:text-obsidian"
                  >
                    Replay
                  </button>
                )}
              </summary>
              <pre className="overflow-x-auto border-t border-cloud bg-snow px-4 py-3 font-mono text-[12px] text-graphite">
                {JSON.stringify(event.payload, null, 2)}
              </pre>
            </details>
          </li>
        );
      })}
    </ol>
  );
}
