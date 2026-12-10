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
      <h2 className="mb-3 text-[20px] font-semibold text-obsidian">Send signal</h2>
      <div className="space-y-3">
        <input
          value={name}
          onChange={(event) => setName(event.target.value)}
          placeholder="Signal name"
          disabled={disabled}
          className="w-full rounded-[14px] border border-cloud bg-snow px-4 py-3 text-[14px] text-graphite placeholder:text-ash outline-none transition-colors focus:border-obsidian disabled:bg-[#fafafa] disabled:opacity-50"
        />
        <textarea
          value={payload}
          onChange={(event) => setPayload(event.target.value)}
          rows={5}
          spellCheck={false}
          disabled={disabled}
          className="w-full rounded-[14px] border border-cloud bg-snow px-4 py-3 font-mono text-[13px] text-graphite outline-none transition-colors focus:border-obsidian disabled:bg-[#fafafa] disabled:opacity-50"
        />
        <button
          type="button"
          onClick={() => mutation.mutate()}
          disabled={disabled || mutation.isPending}
          className="btn-obsidian w-full px-4 py-3 text-[14px] font-normal disabled:opacity-40"
        >
          {mutation.isPending ? "Sending…" : "Send signal"}
        </button>
        {error && <p className="text-[13px] text-ember">{error}</p>}
      </div>
    </div>
  );
}
