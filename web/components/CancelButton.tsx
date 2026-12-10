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
      className="w-full rounded-[14px] border border-cloud bg-snow px-4 py-3 text-[14px] font-medium text-ember transition-colors hover:border-ember hover:bg-ember hover:text-snow disabled:pointer-events-none disabled:opacity-40"
    >
      {mutation.isPending ? "Cancelling…" : "Cancel execution"}
    </button>
  );
}
