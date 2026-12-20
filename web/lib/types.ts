// DTOs mirroring the Go API responses (internal/api).

export type ExecutionStatus =
  | "pending"
  | "running"
  | "waiting"
  | "compensating"
  | "cancelling"
  | "completed"
  | "failed"
  | "cancelled";

export interface Execution {
  id: string;
  workflow: string;
  version: number;
  status: ExecutionStatus;
  input?: unknown;
  output?: unknown;
  error?: string;
  createdAt: string;
  updatedAt: string;
}

export interface WorkflowInfo {
  name: string;
  version: number;
}

export interface StartExecutionRequest {
  workflow: string;
  version: number;
  input: unknown;
}

export interface ListExecutionsParams {
  status?: string;
  limit?: number;
  cursor?: string;
}

export interface ExecutionPage {
  items: Execution[];
  nextCursor?: string;
}

export type EventType =
  | "ExecutionStarted"
  | "ActivityScheduled"
  | "ActivityCompleted"
  | "ActivityFailed"
  | "TimerStarted"
  | "TimerFired"
  | "SignalReceived"
  | "WorkflowCancelRequested"
  | "WorkflowCompleted"
  | "WorkflowFailed"
  | "WorkflowCancelled";

export interface ExecutionEvent {
  seq: number;
  type: EventType;
  // Payload shapes depend on the event type; see internal/domain/event.go.
  payload: Record<string, unknown> | null;
  createdAt: string;
}

export interface ApiErrorBody {
  error: { code: string; message: string };
}

export interface Stats {
  executionsByStatus: Record<string, number>;
  pendingTasksByKind: Record<string, number>;
  leasedTasks: number;
}

export interface ChaosState {
  failActivities: number;
  activityDelayMs: number;
}

// Per-account API keys. The plaintext token is returned once, at creation.
export interface APIKey {
  id: string;
  name: string;
  prefix: string;
  createdAt: string;
  expiresAt: string;
  lastUsedAt?: string;
}

export interface CreatedAPIKey extends APIKey {
  token: string;
}

export interface CreateAPIKeyRequest {
  name: string;
  expiresInDays?: number;
}
