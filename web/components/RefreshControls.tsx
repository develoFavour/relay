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
    <div className="flex items-center gap-2 text-[14px]">
      <label className="inline-flex cursor-pointer items-center gap-2 rounded-[14px] border border-cloud bg-snow px-3.5 py-2.5 text-graphite transition-colors hover:border-mist">
        <input
          type="checkbox"
          checked={auto}
          onChange={(event) => setAuto(event.target.checked)}
          className="h-3.5 w-3.5 accent-obsidian"
        />
        <span>Auto-refresh</span>
      </label>
      <button
        type="button"
        onClick={() => router.refresh()}
        className="btn-obsidian px-4 py-2.5 text-[14px] font-normal"
      >
        Refresh
      </button>
    </div>
  );
}
