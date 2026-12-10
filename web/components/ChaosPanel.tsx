"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "@/lib/api";
import type { ChaosState } from "@/lib/types";

// ChaosPanel injects failures into the running engine. The setting is
// global to the server; it is shown here so you can break the execution
// you are watching and see it recover.
export function ChaosPanel() {
  const queryClient = useQueryClient();
  const chaos = useQuery({
    queryKey: ["chaos"],
    queryFn: api.getChaos,
    retry: false,
    refetchInterval: 3000,
  });
  const mutation = useMutation({
    mutationFn: (next: ChaosState) => api.setChaos(next),
    onSuccess: (data) => queryClient.setQueryData(["chaos"], data),
  });

  if (chaos.isError) {
    return (
      <div>
        <h2 className="mb-3 text-sm font-semibold uppercase tracking-wider text-zinc-400">Chaos</h2>
        <p className="text-xs text-zinc-500">
          Disabled on this server. Start <code className="rounded bg-black/30 px-1">relayd</code> with{" "}
          <code className="rounded bg-black/30 px-1">CHAOS_ENABLED=true</code>.
        </p>
      </div>
    );
  }

  const state = chaos.data ?? { failActivities: 0, activityDelayMs: 0 };

  return (
    <div>
      <h2 className="mb-1 text-sm font-semibold uppercase tracking-wider text-zinc-400">Chaos</h2>
      <p className="mb-3 text-xs text-zinc-500">Applies to every execution on this server.</p>

      <div className="mb-3 flex flex-wrap gap-2 text-[11px] text-zinc-300">
        <span className="rounded-full bg-white/5 px-2 py-0.5">
          failures queued: <span className="font-semibold">{state.failActivities}</span>
        </span>
        <span className="rounded-full bg-white/5 px-2 py-0.5">
          delay: <span className="font-semibold">{state.activityDelayMs}ms</span>
        </span>
      </div>

      <div className="flex flex-wrap gap-2">
        <button
          type="button"
          onClick={() => mutation.mutate({ ...state, failActivities: state.failActivities + 1 })}
          disabled={mutation.isPending}
          className="rounded-lg border border-rose-500/40 bg-rose-500/10 px-2.5 py-1.5 text-xs font-semibold text-rose-200 transition-colors hover:bg-rose-500/20 disabled:opacity-40"
        >
          Fail next activity
        </button>
        <button
          type="button"
          onClick={() =>
            mutation.mutate({ ...state, activityDelayMs: state.activityDelayMs === 0 ? 2000 : 0 })
          }
          disabled={mutation.isPending}
          className="rounded-lg border border-amber-500/40 bg-amber-500/10 px-2.5 py-1.5 text-xs font-semibold text-amber-200 transition-colors hover:bg-amber-500/20 disabled:opacity-40"
        >
          {state.activityDelayMs === 0 ? "Slow activities 2s" : "Remove delay"}
        </button>
        <button
          type="button"
          onClick={() => mutation.mutate({ failActivities: 0, activityDelayMs: 0 })}
          disabled={mutation.isPending}
          className="rounded-lg border border-white/10 bg-white/5 px-2.5 py-1.5 text-xs font-semibold text-zinc-300 transition-colors hover:bg-white/10 disabled:opacity-40"
        >
          Reset
        </button>
      </div>

      {mutation.isError && (
        <p className="mt-2 text-xs text-rose-300">
          {mutation.error instanceof Error ? mutation.error.message : "chaos request failed"}
        </p>
      )}
    </div>
  );
}
