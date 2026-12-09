"use client";

import { useRouter } from "next/navigation";
import { useEffect, useState } from "react";

// RefreshControls re-renders the server component on demand or on a
// timer. Server rendering stays the source of truth; this only nudges it.
export function RefreshControls() {
  const router = useRouter();
  const [auto, setAuto] = useState(true);

  useEffect(() => {
    if (!auto) return;
    const timer = setInterval(() => router.refresh(), 5000);
    return () => clearInterval(timer);
  }, [auto, router]);

  return (
    <div className="flex items-center gap-3 text-sm text-zinc-400">
      <button
        type="button"
        onClick={() => router.refresh()}
        className="rounded-lg border border-white/10 bg-white/5 px-3 py-1.5 font-medium text-zinc-200 transition-colors hover:bg-white/10"
      >
        Refresh
      </button>
      <label className="flex cursor-pointer items-center gap-2">
        <input
          type="checkbox"
          checked={auto}
          onChange={(event) => setAuto(event.target.checked)}
          className="accent-cyan-400"
        />
        Auto-refresh
      </label>
    </div>
  );
}
