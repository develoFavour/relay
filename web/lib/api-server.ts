import { cookies } from "next/headers";
import { redirect } from "next/navigation";
import {
  createApi,
  listExecutionsPath,
  parseBody,
  toApiError,
  type Requester,
} from "./api-shared";
import { SESSION_COOKIE } from "./session";
import type { Execution, ExecutionPage, ListExecutionsParams } from "./types";

// Server-side transport for server components: calls the Go API directly
// and forwards the incoming session cookie. A 401 sends the user to sign in.
// Server-side only: the browser talks exclusively to the BFF proxy, so the
// API origin is never exposed as a NEXT_PUBLIC_ variable.
const API_URL = process.env.API_URL ?? "http://localhost:8080";

async function requestEnvelope<T, M = Record<string, unknown>>(
  path: string,
  init?: RequestInit,
): Promise<{ data: T; meta?: M }> {
  const session = (await cookies()).get(SESSION_COOKIE)?.value;
  const res = await fetch(`${API_URL}/api/v1${path}`, {
    cache: "no-store",
    ...init,
    headers: {
      ...(init?.body ? { "Content-Type": "application/json" } : {}),
      ...(session ? { cookie: `${SESSION_COOKIE}=${session}` } : {}),
      ...init?.headers,
    },
  });
  const body = parseBody(await res.text());
  if (res.status === 401) {
    redirect("/signin");
  }
  if (!res.ok) {
    throw toApiError(res.status, body);
  }
  if (res.status === 204 || body === null) {
    return { data: undefined as T };
  }
  return body as { data: T; meta?: M };
}

const request: Requester = async <T>(path: string, init?: RequestInit): Promise<T> => {
  const body = await requestEnvelope<T>(path, init);
  return body.data;
};

export const api = {
  ...createApi(request),
  listExecutionsPage: async (params?: ListExecutionsParams): Promise<ExecutionPage> => {
    const body = await requestEnvelope<Execution[], { nextCursor?: string }>(
      listExecutionsPath(params),
    );
    return {
      items: body.data ?? [],
      nextCursor: body.meta?.nextCursor,
    };
  },
};
export { ApiError } from "./api-shared";
