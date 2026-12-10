"use client";

import Link from "next/link";
import { useCallback, useMemo, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "@/lib/api";
import { deriveExecution } from "@/lib/derive";
import { formatDuration, formatTime } from "@/lib/format";
import type { Execution, ExecutionEvent } from "@/lib/types";
import { useExecutionStream, type StreamState } from "@/lib/useExecutionStream";
import { CancelButton } from "./CancelButton";
import { ChaosPanel } from "./ChaosPanel";
import { DAGView } from "./DAGView";
import { EventTimeline } from "./EventTimeline";
import { SignalComposer } from "./SignalComposer";
import { StatusBadge } from "./StatusBadge";

const STREAM_LABEL: Record<StreamState, { text: string; dot: string }> = {
  connecting: { text: "Connecting", dot: "bg-iron animate-pulse" },
  live: { text: "Live", dot: "bg-obsidian" },
  ended: { text: "Stream ended", dot: "bg-ash" },
  offline: { text: "Reconnecting", dot: "bg-ember animate-pulse" },
};

// LiveExecution is the client island of the detail page: it hydrates with
// server-rendered data, then keeps itself current from the SSE stream.
// The replay scrubber is a pure view over the events already received.
export function LiveExecution({
  executionId,
  initialExecution,
  initialEvents,
}: {
  executionId: string;
  initialExecution: Execution;
  initialEvents: ExecutionEvent[];
}) {
  const queryClient = useQueryClient();
  // null means "live"; a number is how many events to replay.
  const [replayCount, setReplayCount] = useState<number | null>(null);

  const execution = useQuery({
    queryKey: ["execution", executionId],
    queryFn: () => api.getExecution(executionId),
    initialData: initialExecution,
  });
  const events = useQuery({
    queryKey: ["events", executionId],
    queryFn: () => api.getEvents(executionId),
    initialData: initialEvents,
  });

  // Stream events straight into the cache; no refetch per event.
  const onEvent = useCallback(
    (event: ExecutionEvent) => {
      queryClient.setQueryData<ExecutionEvent[]>(["events", executionId], (old) => {
        if (!old || old.some((e) => e.seq === event.seq)) return old;
        return [...old, event];
      });
    },
    [queryClient, executionId],
  );

  // Reconcile the projection once the stream ends.
  const onEnd = useCallback(() => {
    queryClient.invalidateQueries({ queryKey: ["execution", executionId] });
    queryClient.invalidateQueries({ queryKey: ["events", executionId] });
  }, [queryClient, executionId]);

  const streamState = useExecutionStream(executionId, { onEvent, onEnd });

  const total = events.data.length;
  const effectiveCount = replayCount === null ? total : Math.min(replayCount, total);
  const replaying = effectiveCount < total;
  const visibleEvents = useMemo(
    () => events.data.slice(0, effectiveCount),
    [events.data, effectiveCount],
  );
  const view = useMemo(
    () => deriveExecution(execution.data, visibleEvents),
    [execution.data, visibleEvents],
  );

  const terminal = ["completed", "failed", "cancelled"].includes(execution.data.status);
  const indicator = STREAM_LABEL[streamState];
  const lastVisibleSeq = visibleEvents.at(-1)?.seq ?? 0;

  return (
    <div className="space-y-10">
      <header className="flex flex-wrap items-end justify-between gap-6">
        <div>
          <Link
            href="/dashboard"
            className="inline-flex items-center gap-1.5 rounded-full border border-cloud bg-snow px-3.5 py-1 text-[13px] text-graphite transition-colors hover:border-mist"
          >
            <span>←</span>
            <span>Executions</span>
          </Link>
          <div className="mt-4 flex flex-wrap items-baseline gap-3">
            <h1 className="text-[40px] font-semibold leading-[1.12] text-obsidian sm:text-[56px]">
              {execution.data.workflow}
            </h1>
            <span className="rounded-[12px] border border-cloud bg-snow px-2.5 py-1 text-[13px] text-steel">
              v{execution.data.version}
            </span>
          </div>
          <p className="mt-2 font-mono text-[13px] text-fog">{executionId}</p>
        </div>

        <div className="flex items-center gap-2.5">
          <span className="inline-flex items-center gap-2 rounded-[12px] border border-cloud bg-snow px-3 py-1.5 text-[12px] font-medium text-graphite">
            <span className={`h-2 w-2 rounded-full ${indicator.dot}`} />
            {indicator.text}
          </span>
          <StatusBadge status={view.status} />
        </div>
      </header>

      <dl className="grid grid-cols-2 gap-4 rounded-[36px] border border-cloud bg-snow p-7 sm:grid-cols-4">
        <Stat label="Started" value={formatTime(view.startedAt)} />
        <Stat label="Finished" value={formatTime(view.finishedAt)} />
        <Stat label="Duration" value={view.durationMs === null ? "running…" : formatDuration(view.durationMs)} />
        <Stat label="Events" value={String(view.lastSeq)} />
      </dl>

      <div className="grid gap-8 lg:grid-cols-[1fr_360px]">
        <div className="space-y-8">
          <section className="overflow-hidden rounded-[36px] border border-cloud bg-snow">
            <div className="flex flex-wrap items-center gap-3 border-b border-cloud px-6 py-4 text-[13px] text-steel">
              <button
                type="button"
                onClick={() => setReplayCount(null)}
                disabled={!replaying}
                className={`rounded-[12px] px-3 py-1.5 text-[12px] font-medium transition-colors ${
                  replaying
                    ? "border border-cloud bg-snow text-graphite hover:border-obsidian"
                    : "bg-obsidian text-snow"
                }`}
              >
                ● Live
              </button>
              <input
                type="range"
                min={0}
                max={total}
                value={effectiveCount}
                onChange={(e) => {
                  const next = Number(e.target.value);
                  setReplayCount(next >= total ? null : next);
                }}
                aria-label="Replay position"
                className="min-w-[120px] flex-1 accent-obsidian"
              />
              <span className="font-mono text-[12px] tabular-nums text-fog">
                {effectiveCount}/{total} events
              </span>
              {replaying && (
                <span className="rounded-[12px] bg-ember px-2.5 py-1 text-[12px] font-medium leading-none text-snow">
                  Replay
                </span>
              )}
            </div>
            <div className="h-[360px]">
              <DAGView steps={view.steps} />
            </div>
          </section>

          <section className="rounded-[36px] border border-cloud bg-snow p-7">
            <h2 className="mb-4 text-[20px] font-semibold text-obsidian">Event timeline</h2>
            <EventTimeline
              events={events.data}
              upToSeq={replaying ? lastVisibleSeq : undefined}
              onSelect={(seq) => setReplayCount(seq >= total ? null : seq)}
            />
          </section>
        </div>

        <aside className="space-y-8">
          <section className="rounded-[36px] border border-cloud bg-snow p-7">
            <h2 className="mb-3 text-[20px] font-semibold text-obsidian">Outcome</h2>
            {execution.data.error ? (
              <p className="mb-4 rounded-[14px] border border-ember/30 bg-ember/5 px-4 py-3 text-[13px] text-ember">
                {execution.data.error}
              </p>
            ) : (
              <p className="mb-4 text-[14px] text-steel">
                {terminal ? "Execution reached a terminal state." : "Execution is still in progress."}
              </p>
            )}
            <pre className="max-h-44 overflow-auto rounded-[14px] border border-cloud bg-[#fafafa] p-4 font-mono text-[12px] text-graphite">
              {JSON.stringify(execution.data.output ?? execution.data.input ?? {}, null, 2)}
            </pre>
          </section>

          <section className="space-y-5 rounded-[36px] border border-cloud bg-snow p-7">
            <SignalComposer executionId={executionId} disabled={terminal} />
            <div className="border-t border-cloud pt-5">
              <CancelButton executionId={executionId} disabled={terminal} />
            </div>
          </section>

          <ChaosPanel />
        </aside>
      </div>
    </div>
  );
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div>
      <dt className="text-[12px] font-normal text-fog">{label}</dt>
      <dd className="mt-1 text-[15px] font-semibold text-obsidian">{value}</dd>
    </div>
  );
}
