import { describe, expect, it } from "vitest";
import { deriveExecution } from "./derive";
import type { Execution, ExecutionEvent } from "./types";

const execution: Execution = {
  id: "11111111-1111-1111-1111-111111111111",
  workflow: "test-workflow",
  version: 1,
  status: "running",
  createdAt: "2026-12-09T10:00:00Z",
  updatedAt: "2026-12-09T10:00:00Z",
};

function event(seq: number, type: ExecutionEvent["type"], payload: Record<string, unknown> = {}, createdAt = `2026-12-09T10:00:0${seq}Z`): ExecutionEvent {
  return { seq, type, payload, createdAt };
}

describe("deriveExecution", () => {
  it("derives a completed happy path", () => {
    const events = [
      event(1, "ExecutionStarted", { workflow: "test-workflow" }),
      event(2, "ActivityScheduled", { name: "greet" }),
      event(3, "ActivityCompleted", { name: "greet" }),
      event(4, "WorkflowCompleted", {}),
    ];
    const view = deriveExecution(execution, events);

    expect(view.status).toBe("completed");
    expect(view.steps.map((s) => [s.kind, s.name, s.state])).toEqual([
      ["workflow", "test-workflow", "completed"],
      ["activity", "greet", "completed"],
    ]);
    expect(view.durationMs).toBe(3000);
  });

  it("marks an in-flight activity as running", () => {
    const events = [
      event(1, "ExecutionStarted", { workflow: "wf" }),
      event(2, "ActivityScheduled", { name: "slow" }),
    ];
    const view = deriveExecution(execution, events);
    expect(view.steps.at(-1)?.state).toBe("running");
    expect(view.status).toBe("running");
  });

  it("records a failed activity with its error", () => {
    const events = [
      event(1, "ExecutionStarted", { workflow: "wf" }),
      event(2, "ActivityScheduled", { name: "boom" }),
      event(3, "ActivityFailed", { name: "boom", error: "kaput" }),
      event(4, "WorkflowFailed", {}),
    ];
    const view = deriveExecution(execution, events);
    const step = view.steps.at(-1);
    expect(step?.state).toBe("failed");
    expect(step?.error).toBe("kaput");
    expect(view.status).toBe("failed");
  });

  it("keeps compensation steps distinct and in execution order", () => {
    const events = [
      event(1, "ExecutionStarted", { workflow: "wf" }),
      event(2, "ActivityScheduled", { name: "charge" }),
      event(3, "ActivityCompleted", { name: "charge" }),
      event(4, "ActivityScheduled", { name: "refund", compensation: true }),
      event(5, "ActivityCompleted", { name: "refund" }),
      event(6, "ActivityScheduled", { name: "release", compensation: true }),
      event(7, "ActivityCompleted", { name: "release" }),
      event(8, "WorkflowFailed", {}),
    ];
    const view = deriveExecution(execution, events);
    const undo = view.steps.filter((s) => s.compensation);
    expect(undo.map((s) => [s.name, s.state])).toEqual([
      ["refund", "compensated"],
      ["release", "compensated"],
    ]);
    expect(view.status).toBe("failed");
  });

  it("tracks timers and signals", () => {
    const events = [
      event(1, "ExecutionStarted", { workflow: "wf" }),
      event(2, "TimerStarted", { durationNs: 2_000_000_000 }),
      event(3, "TimerFired", {}),
      event(4, "SignalReceived", { name: "approval" }),
    ];
    const view = deriveExecution(execution, events);
    expect(view.steps.map((s) => [s.kind, s.state])).toEqual([
      ["workflow", "completed"],
      ["timer", "completed"],
      ["signal", "completed"],
    ]);
    expect(view.steps[1].name).toBe("sleep 2.0s");
  });

  it("keeps a pending timer waiting", () => {
    const events = [
      event(1, "ExecutionStarted", { workflow: "wf" }),
      event(2, "TimerStarted", { durationNs: 60_000_000_000 }),
    ];
    const view = deriveExecution(execution, events);
    expect(view.steps.at(-1)?.state).toBe("waiting");
  });

  it("reports the last sequence number", () => {
    const events = [event(1, "ExecutionStarted", {}), event(2, "SignalReceived", { name: "x" })];
    expect(deriveExecution(execution, events).lastSeq).toBe(2);
  });
});
