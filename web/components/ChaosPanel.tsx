"use client";

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { api } from "@/lib/api";
import type { ChaosState } from "@/lib/types";

// ChaosPanel injects failures into the running engine. Styled as an
// editorial dark feature block to contrast with the light canvas.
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
      <div className="rounded-[36px] bg-slate p-7 text-snow">
        <div className="flex items-center justify-between gap-2">
          <h2 className="text-[20px] font-semibold">Chaos</h2>
          <span className="rounded-[12px] bg-iron px-2.5 py-1 text-[12px] text-snow">
            Disabled
          </span>
        </div>
        <p className="mt-3 text-[13px] leading-relaxed text-mist">
          Start <code className="rounded-[12px] bg-graphite px-2 py-0.5 font-mono text-snow">relayd</code> with{" "}
          <code className="rounded-[12px] bg-graphite px-2 py-0.5 font-mono text-snow">CHAOS_ENABLED=true</code>{" "}
          to inject activity failures and delays.
        </p>
      </div>
    );
  }

  const state = chaos.data ?? { failActivities: 0, activityDelayMs: 0 };

  return (
    <div className="rounded-[36px] bg-slate p-7 text-snow">
      <div className="flex items-center justify-between gap-2">
        <h2 className="text-[20px] font-semibold">Chaos</h2>
        <span className="rounded-[12px] bg-ember px-2.5 py-1 text-[12px] font-medium text-snow">
          Global
        </span>
      </div>
      <p className="mt-2 text-[13px] text-mist">Applies to every execution on this server.</p>

      <div className="mt-4 flex flex-wrap gap-2 text-[12px]">
        <span className="rounded-[12px] bg-iron px-2.5 py-1 text-snow">
          Failures queued: <span className="font-semibold tabular-nums">{state.failActivities}</span>
        </span>
        <span className="rounded-[12px] bg-iron px-2.5 py-1 text-snow">
          Delay: <span className="font-semibold tabular-nums">{state.activityDelayMs}ms</span>
        </span>
      </div>

      <div className="mt-5 flex flex-col gap-2">
        <button
          type="button"
          onClick={() => mutation.mutate({ ...state, failActivities: state.failActivities + 1 })}
          disabled={mutation.isPending}
          className="flex items-center justify-between rounded-[14px] bg-graphite px-4 py-3 text-left text-[14px] font-medium text-snow transition-colors hover:bg-iron disabled:opacity-40"
        >
          <span>Fail next activity</span>
          <span className="text-ember">→</span>
        </button>
        <button
          type="button"
          onClick={() =>
            mutation.mutate({ ...state, activityDelayMs: state.activityDelayMs === 0 ? 2000 : 0 })
          }
          disabled={mutation.isPending}
          className="flex items-center justify-between rounded-[14px] bg-graphite px-4 py-3 text-left text-[14px] font-medium text-snow transition-colors hover:bg-iron disabled:opacity-40"
        >
          <span>{state.activityDelayMs === 0 ? "Slow activities 2s" : "Remove 2s delay"}</span>
          <span className="text-mist">→</span>
        </button>
        <button
          type="button"
          onClick={() => mutation.mutate({ failActivities: 0, activityDelayMs: 0 })}
          disabled={mutation.isPending}
          className="rounded-[14px] border border-iron px-4 py-2.5 text-[13px] font-normal text-mist transition-colors hover:border-fog hover:text-snow disabled:opacity-40"
        >
          Reset chaos
        </button>
      </div>

      {mutation.isError && (
        <p className="mt-3 text-[13px] text-ember">
          {mutation.error instanceof Error ? mutation.error.message : "chaos request failed"}
        </p>
      )}
    </div>
  );
}
