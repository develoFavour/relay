import { describe, expect, it } from "vitest";
import { eventSubject } from "./events";
import type { ExecutionEvent } from "./types";

function event(
  type: ExecutionEvent["type"],
  payload: Record<string, unknown> | null,
): ExecutionEvent {
  return { seq: 1, type, payload, createdAt: "2026-12-09T10:00:00Z" };
}

describe("eventSubject", () => {
  it("names the activity on every activity lifecycle event", () => {
    expect(eventSubject(event("ActivityScheduled", { name: "travel.reserve-flight" }))).toBe(
      "travel.reserve-flight",
    );
    expect(eventSubject(event("ActivityCompleted", { name: "travel.reserve-flight" }))).toBe(
      "travel.reserve-flight",
    );
    expect(
      eventSubject(event("ActivityFailed", { name: "travel.charge-card", error: "declined" })),
    ).toBe("travel.charge-card");
  });

  it("names signals and describes durable timers", () => {
    expect(eventSubject(event("SignalReceived", { name: "approval" }))).toBe("approval");
    expect(eventSubject(event("TimerStarted", { durationNs: 2_000_000_000 }))).toBe("sleep 2.0s");
  });

  it("returns null when an event has no subject", () => {
    expect(eventSubject(event("ExecutionStarted", { workflow: "travel-booking" }))).toBeNull();
    expect(eventSubject(event("TimerFired", { firedAt: "2026-12-09T10:00:02Z" }))).toBeNull();
    expect(eventSubject(event("WorkflowCompleted", { result: {} }))).toBeNull();
  });

  it("tolerates missing, blank, or malformed payloads", () => {
    expect(eventSubject(event("ActivityScheduled", null))).toBeNull();
    expect(eventSubject(event("ActivityCompleted", { name: "   " }))).toBeNull();
    expect(eventSubject(event("ActivityFailed", { name: 42 }))).toBeNull();
    expect(eventSubject(event("TimerStarted", { durationNs: "nope" }))).toBeNull();
  });
});
