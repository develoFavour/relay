import type {
  APIKey,
  ChaosState,
  CreateAPIKeyRequest,
  CreatedAPIKey,
  Execution,
  ExecutionEvent,
  ListExecutionsParams,
  StartExecutionRequest,
  Stats,
  WorkflowInfo,
} from "./types";

// ApiError carries the API's error envelope in a typed form.
export class ApiError extends Error {
  constructor(
    readonly status: number,
    readonly code: string,
    message: string,
  ) {
    super(message);
    this.name = "ApiError";
  }
}

// Requester performs one API call. The browser and the server implement it
// differently (BFF proxy vs direct call with the session cookie).
export type Requester = <T>(path: string, init?: RequestInit) => Promise<T>;

export interface Me {
  kind: string;
  user?: { id: string; email: string };
  expiresAt?: string;
  absoluteExpiresAt?: string;
}

export function listExecutionsPath(params?: ListExecutionsParams): string {
  if (!params) return "/executions";
  const search = new URLSearchParams();
  if (params.status) search.set("status", params.status);
  if (params.limit) search.set("limit", String(params.limit));
  if (params.cursor) search.set("cursor", params.cursor);
  const qs = search.toString();
  return qs ? `/executions?${qs}` : "/executions";
}

// createApi defines the endpoint surface once; transports only differ in
// how a request is sent.
export function createApi(request: Requester) {
  return {
    me: () => request<Me>("/auth/me"),
    listWorkflows: () => request<WorkflowInfo[]>("/workflows"),
    listExecutions: (params?: ListExecutionsParams) =>
      request<Execution[]>(listExecutionsPath(params)),
    startExecution: (req: StartExecutionRequest) =>
      request<Execution>("/executions", { method: "POST", body: JSON.stringify(req) }),
    getExecution: (id: string) => request<Execution>(`/executions/${id}`),
    getEvents: (id: string) => request<ExecutionEvent[]>(`/executions/${id}/events`),
    getStats: () => request<Stats>("/stats"),
    getChaos: () => request<ChaosState>("/chaos"),
    setChaos: (state: ChaosState) =>
      request<ChaosState>("/chaos", { method: "POST", body: JSON.stringify(state) }),
    cancel: (id: string, reason?: string) =>
      request<Execution>(`/executions/${id}/cancel`, {
        method: "POST",
        body: JSON.stringify({ reason }),
      }),
    signal: (id: string, name: string, payload: unknown) =>
      request<{ status: string }>(`/executions/${id}/signals/${encodeURIComponent(name)}`, {
        method: "POST",
        body: JSON.stringify(payload),
      }),
    listAPIKeys: () => request<APIKey[]>("/auth/api-keys"),
    createAPIKey: (req: CreateAPIKeyRequest) =>
      request<CreatedAPIKey>("/auth/api-keys", {
        method: "POST",
        body: JSON.stringify(req),
      }),
    revokeAPIKey: (id: string) =>
      request<void>(`/auth/api-keys/${encodeURIComponent(id)}`, { method: "DELETE" }),
  };
}

export function parseBody(raw: string): unknown {
  if (!raw) return null;
  try {
    return JSON.parse(raw);
  } catch {
    return null;
  }
}

export function toApiError(status: number, body: unknown): ApiError {
  const err = (body as { error?: { code: string; message: string } } | null)?.error;
  return new ApiError(status, err?.code ?? "http_error", err?.message ?? `request failed (${status})`);
}
