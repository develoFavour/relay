"use client";

import { useCallback, useMemo } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "@/lib/api";
import { deriveExecution } from "@/lib/derive";
import { formatDuration, formatTime } from "@/lib/format";
import type { Execution, ExecutionEvent } from "@/lib/types";
import { useExecutionStream, type StreamState } from "@/lib/useExecutionStream";
import { CancelButton } from "./CancelButton";
import { DAGView } from "./DAGView";
import { EventTimeline } from "./EventTimeline";
import { SignalComposer } from "./SignalComposer";
import { StatusBadge } from "./StatusBadge";

const STREAM_LABEL: Record<StreamState, { text: string; dot: string }> = {
  connecting: { text: "connecting", dot: "bg-amber-400 animate-pulse" },
  live: { text: "live", dot: "bg-emerald-400" },
  ended: { text: "stream ended", dot: "bg-zinc-500" },
  offline: { text: "reconnecting", dot: "bg-rose-400 animate-pulse" },
};

// LiveExecution is the client island of the detail page: it hydrates with
// server-rendered data, then keeps itself current from the SSE stream.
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
  const view = useMemo(
    () => deriveExecution(execution.data, events.data),
    [execution.data, events.data],
  );

  const terminal = ["completed", "failed", "cancelled"].includes(view.status);
  const indicator = STREAM_LABEL[streamState];

  return (
    <div className="space-y-6">
      <header className="flex flex-wrap items-start justify-between gap-4">
        <div>
          <p className="text-[11px] uppercase tracking-[0.2em] text-cyan-300">Execution</p>
          <h1 className="mt-1 text-3xl font-bold">
            {execution.data.workflow} <span className="text-lg text-zinc-500">v{execution.data.version}</span>
          </h1>
          <p className="mt-1 font-mono text-xs text-zinc-500">{executionId}</p>
        </div>
        <div className="flex items-center gap-4">
          <span className="flex items-center gap-2 text-xs uppercase tracking-wider text-zinc-400">
            <span className={`h-2 w-2 rounded-full ${indicator.dot}`} />
            {indicator.text}
          </span>
          <StatusBadge status={view.status} />
        </div>
      </header>

      <dl className="grid grid-cols-2 gap-3 text-sm sm:grid-cols-4">
        <Stat label="Started" value={formatTime(view.startedAt)} />
        <Stat label="Finished" value={formatTime(view.finishedAt)} />
        <Stat label="Duration" value={view.durationMs === null ? "running…" : formatDuration(view.durationMs)} />
        <Stat label="Events" value={String(view.lastSeq)} />
      </dl>

      <div className="grid gap-6 lg:grid-cols-[1fr_340px]">
        <div className="space-y-6">
          <section className="h-[380px] overflow-hidden rounded-2xl border border-white/10 bg-white/[0.02]">
            <DAGView steps={view.steps} />
          </section>

          <section className="rounded-2xl border border-white/10 bg-white/[0.02] p-4">
            <h2 className="mb-3 text-sm font-semibold uppercase tracking-wider text-zinc-400">
              Event timeline
            </h2>
            <EventTimeline events={events.data} />
          </section>
        </div>

        <aside className="space-y-6">
          <section className="rounded-2xl border border-white/10 bg-white/[0.02] p-4">
            <h2 className="mb-3 text-sm font-semibold uppercase tracking-wider text-zinc-400">
              Outcome
            </h2>
            {execution.data.error ? (
              <p className="mb-3 rounded-lg border border-rose-500/20 bg-rose-500/10 px-3 py-2 text-xs text-rose-200">
                {execution.data.error}
              </p>
            ) : (
              <p className="mb-3 text-xs text-zinc-500">
                {terminal ? "Execution reached a terminal state." : "Execution is still in progress."}
              </p>
            )}
            <pre className="max-h-40 overflow-auto rounded-lg bg-black/30 p-3 text-xs text-zinc-300">
              {JSON.stringify(execution.data.output ?? execution.data.input ?? {}, null, 2)}
            </pre>
          </section>

          <section className="space-y-6 rounded-2xl border border-white/10 bg-white/[0.02] p-4">
            <SignalComposer executionId={executionId} disabled={terminal} />
            <CancelButton executionId={executionId} disabled={terminal} />
          </section>
        </aside>
      </div>
    </div>
  );
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-xl border border-white/5 bg-white/[0.02] px-3 py-2">
      <dt className="text-[10px] uppercase tracking-wider text-zinc-500">{label}</dt>
      <dd className="mt-0.5 text-sm text-zinc-200">{value}</dd>
    </div>
  );
}
