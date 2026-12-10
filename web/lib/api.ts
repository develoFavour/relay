import type { ChaosState, Execution, ExecutionEvent, Stats } from "./types";

// apiBase resolves the API URL for both runtimes: the server can use an
// internal address (API_URL), the browser needs the public one.
function apiBase(): string {
  if (typeof window === "undefined") {
    return process.env.API_URL ?? process.env.NEXT_PUBLIC_API_URL ?? "http://localhost:8080";
  }
  return process.env.NEXT_PUBLIC_API_URL ?? "http://localhost:8080";
}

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

function parseBody(raw: string): unknown {
  if (!raw) return null;
  try {
    return JSON.parse(raw);
  } catch {
    return null;
  }
}

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const res = await fetch(`${apiBase()}${path}`, {
    cache: "no-store",
    ...init,
    headers: {
      ...(init?.body ? { "Content-Type": "application/json" } : {}),
      ...init?.headers,
    },
  });

  const body = parseBody(await res.text());
  if (!res.ok) {
    const err = (body as { error?: { code: string; message: string } } | null)?.error;
    throw new ApiError(res.status, err?.code ?? "http_error", err?.message ?? `request failed (${res.status})`);
  }
  return (body as { data: T }).data;
}

export const api = {
  listExecutions: () => request<Execution[]>("/api/v1/executions"),
  getExecution: (id: string) => request<Execution>(`/api/v1/executions/${id}`),
  getEvents: (id: string) => request<ExecutionEvent[]>(`/api/v1/executions/${id}/events`),
  getStats: () => request<Stats>("/api/v1/stats"),
  getChaos: () => request<ChaosState>("/api/v1/chaos"),
  setChaos: (state: ChaosState) =>
    request<ChaosState>("/api/v1/chaos", { method: "POST", body: JSON.stringify(state) }),
  cancel: (id: string, reason?: string) =>
    request<Execution>(`/api/v1/executions/${id}/cancel`, {
      method: "POST",
      body: JSON.stringify({ reason }),
    }),
  signal: (id: string, name: string, payload: unknown) =>
    request<{ status: string }>(`/api/v1/executions/${id}/signals/${encodeURIComponent(name)}`, {
      method: "POST",
      body: JSON.stringify(payload),
    }),
};
