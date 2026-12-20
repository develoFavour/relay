import { ApiError, createApi, parseBody, toApiError, type Requester } from "./api-shared";

// Browser-side transport: everything goes through the dashboard's BFF,
// which holds the session cookie and forwards it to the Go API.
const BASE = "/api/relay";

const request: Requester = async <T>(path: string, init?: RequestInit): Promise<T> => {
  const res = await fetch(`${BASE}${path}`, {
    ...init,
    headers: {
      ...(init?.body ? { "Content-Type": "application/json" } : {}),
      ...init?.headers,
    },
  });
  const body = parseBody(await res.text());
  if (!res.ok) {
    throw toApiError(res.status, body);
  }
  // Revocations and other no-content responses carry no envelope.
  if (res.status === 204 || body === null) {
    return undefined as T;
  }
  return (body as { data: T }).data;
};

export const api = createApi(request);
export { ApiError };
export type { Me } from "./api-shared";
