"use client";

import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { api } from "@/lib/api";

// SignalComposer sends a named signal with a JSON payload to a workflow.
export function SignalComposer({ executionId, disabled }: { executionId: string; disabled: boolean }) {
  const [name, setName] = useState("approval");
  const [payload, setPayload] = useState('{\n  "approved": true\n}');
  const [error, setError] = useState<string | null>(null);
  const queryClient = useQueryClient();

  const mutation = useMutation({
    mutationFn: async () => {
      if (!name.trim()) throw new Error("signal name is required");
      let parsed: unknown;
      try {
        parsed = JSON.parse(payload);
      } catch {
        throw new Error("payload must be valid JSON");
      }
      return api.signal(executionId, name.trim(), parsed);
    },
    onSuccess: () => {
      setError(null);
      queryClient.invalidateQueries({ queryKey: ["events", executionId] });
    },
    onError: (err) => setError(err instanceof Error ? err.message : "signal failed"),
  });

  return (
    <div>
      <h2 className="mb-3 text-sm font-semibold uppercase tracking-wider text-zinc-400">
        Send signal
      </h2>
      <div className="space-y-2">
        <input
          value={name}
          onChange={(event) => setName(event.target.value)}
          placeholder="signal name"
          disabled={disabled}
          className="w-full rounded-lg border border-white/10 bg-black/30 px-3 py-2 text-sm outline-none focus:border-cyan-400/50 disabled:opacity-40"
        />
        <textarea
          value={payload}
          onChange={(event) => setPayload(event.target.value)}
          rows={5}
          spellCheck={false}
          disabled={disabled}
          className="w-full rounded-lg border border-white/10 bg-black/30 px-3 py-2 font-mono text-xs outline-none focus:border-cyan-400/50 disabled:opacity-40"
        />
        <button
          type="button"
          onClick={() => mutation.mutate()}
          disabled={disabled || mutation.isPending}
          className="w-full rounded-lg bg-gradient-to-r from-cyan-500 to-indigo-500 px-3 py-2 text-sm font-semibold text-white transition-opacity hover:opacity-90 disabled:opacity-40"
        >
          {mutation.isPending ? "Sending…" : "Send"}
        </button>
        {error && <p className="text-xs text-rose-300">{error}</p>}
      </div>
    </div>
  );
}
