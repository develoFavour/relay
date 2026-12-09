"use client";

import { useMutation, useQueryClient } from "@tanstack/react-query";
import { api } from "@/lib/api";

// CancelButton stops an execution after confirmation.
export function CancelButton({ executionId, disabled }: { executionId: string; disabled: boolean }) {
  const queryClient = useQueryClient();
  const mutation = useMutation({
    mutationFn: () => api.cancel(executionId, "cancelled from dashboard"),
    onSuccess: () => {
      queryClient.invalidateQueries({ queryKey: ["execution", executionId] });
      queryClient.invalidateQueries({ queryKey: ["events", executionId] });
    },
  });

  return (
    <button
      type="button"
      disabled={disabled || mutation.isPending}
      onClick={() => {
        if (window.confirm("Cancel this execution? In-flight work will be ignored.")) {
          mutation.mutate();
        }
      }}
      className="w-full rounded-lg border border-rose-500/40 bg-rose-500/10 px-3 py-2 text-sm font-semibold text-rose-200 transition-colors hover:bg-rose-500/20 disabled:opacity-40"
    >
      {mutation.isPending ? "Cancelling…" : "Cancel execution"}
    </button>
  );
}
