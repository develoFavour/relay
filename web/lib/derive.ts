// deriveExecution turns the raw event log into a readable view model:
// the ordered steps with their states, plus the execution outcome.
// It is pure and has no React dependency, so it is unit tested directly.

import { formatDuration } from "./format";
import type { Execution, ExecutionEvent, ExecutionStatus } from "./types";

export type StepKind = "workflow" | "activity" | "timer" | "signal";
export type StepState = "running" | "waiting" | "completed" | "failed" | "compensated";

export interface Step {
  id: string;
  kind: StepKind;
  name: string;
  state: StepState;
  compensation: boolean;
  startedAt: string;
  finishedAt?: string;
  error?: string;
}

export interface ExecutionView {
  steps: Step[];
  status: ExecutionStatus;
  startedAt: string | null;
  finishedAt: string | null;
  durationMs: number | null;
  lastSeq: number;
}

export function deriveExecution(execution: Execution, events: ExecutionEvent[]): ExecutionView {
  const steps: Step[] = [];
  let status = execution.status;
  let startedAt: string | null = null;
  let finishedAt: string | null = null;

  // lastOpen finds the most recent unfinished step of a kind, mirroring
  // how the engine pairs scheduled events with their outcomes.
  const lastOpen = (kind: StepKind, name?: string): Step | undefined => {
    for (let i = steps.length - 1; i >= 0; i--) {
      const s = steps[i];
      if (s.kind !== kind) continue;
      if (name !== undefined && s.name !== name) continue;
      if (s.state === "running" || s.state === "waiting") return s;
    }
    return undefined;
  };

  for (const event of events) {
    const payload = event.payload ?? {};
    switch (event.type) {
      case "ExecutionStarted":
        startedAt = event.createdAt;
        steps.push({
          id: `wf-${event.seq}`,
          kind: "workflow",
          name: String(payload.workflow ?? "workflow"),
          state: "completed",
          compensation: false,
          startedAt: event.createdAt,
          finishedAt: event.createdAt,
        });
        break;

      case "ActivityScheduled":
        steps.push({
          id: `act-${event.seq}`,
          kind: "activity",
          name: String(payload.name ?? "activity"),
          state: "running",
          compensation: Boolean(payload.compensation),
          startedAt: event.createdAt,
        });
        break;

      case "ActivityCompleted": {
        const step = lastOpen("activity", String(payload.name ?? ""));
        if (step) {
          step.state = step.compensation ? "compensated" : "completed";
          step.finishedAt = event.createdAt;
        }
        break;
      }

      case "ActivityFailed": {
        const step = lastOpen("activity", String(payload.name ?? ""));
        if (step) {
          step.state = "failed";
          step.finishedAt = event.createdAt;
          step.error = String(payload.error ?? "activity failed");
        }
        break;
      }

      case "TimerStarted": {
        const ns = Number(payload.durationNs ?? 0);
        steps.push({
          id: `tmr-${event.seq}`,
          kind: "timer",
          name: `sleep ${formatDuration(ns / 1e6)}`,
          state: "waiting",
          compensation: false,
          startedAt: event.createdAt,
        });
        break;
      }

      case "TimerFired": {
        const step = lastOpen("timer");
        if (step) {
          step.state = "completed";
          step.finishedAt = event.createdAt;
        }
        break;
      }

      case "SignalReceived":
        steps.push({
          id: `sig-${event.seq}`,
          kind: "signal",
          name: String(payload.name ?? "signal"),
          state: "completed",
          compensation: false,
          startedAt: event.createdAt,
          finishedAt: event.createdAt,
        });
        break;

      case "WorkflowCompleted":
      case "WorkflowFailed":
      case "WorkflowCancelled":
        status =
          event.type === "WorkflowCompleted"
            ? "completed"
            : event.type === "WorkflowFailed"
              ? "failed"
              : "cancelled";
        finishedAt = event.createdAt;
        break;
    }
  }

  const durationMs =
    startedAt && finishedAt
      ? Math.max(0, new Date(finishedAt).getTime() - new Date(startedAt).getTime())
      : null;

  return {
    steps,
    status,
    startedAt,
    finishedAt,
    durationMs,
    lastSeq: events.length > 0 ? events[events.length - 1].seq : 0,
  };
}
