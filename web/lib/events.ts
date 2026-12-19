// eventSubject returns the human-readable subject of a history event so
// the timeline can say *which* activity or signal an entry belongs to.
// It is pure and defensive: payloads are JSON from the API and may be
// missing or malformed.
import { formatDuration } from "./format";
import type { ExecutionEvent } from "./types";

export function eventSubject(event: ExecutionEvent): string | null {
  const payload = event.payload ?? {};

  switch (event.type) {
    case "ActivityScheduled":
    case "ActivityCompleted":
    case "ActivityFailed":
    case "SignalReceived":
      return text(payload.name);

    case "TimerStarted": {
      const ns = Number(payload.durationNs ?? 0);
      return ns > 0 ? `sleep ${formatDuration(ns / 1e6)}` : null;
    }

    default:
      return null;
  }
}

function text(value: unknown): string | null {
  if (typeof value !== "string") return null;
  const trimmed = value.trim();
  return trimmed === "" ? null : trimmed;
}
