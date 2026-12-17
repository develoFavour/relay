import { cookies } from "next/headers";
import { redirect } from "next/navigation";
import { createApi, parseBody, toApiError, type Requester } from "./api-shared";
import { SESSION_COOKIE } from "./session";

// Server-side transport for server components: calls the Go API directly
// and forwards the incoming session cookie. A 401 sends the user to sign in.
// Server-side only: the browser talks exclusively to the BFF proxy, so the
// API origin is never exposed as a NEXT_PUBLIC_ variable.
const API_URL = process.env.API_URL ?? "http://localhost:8080";

const request: Requester = async <T>(path: string, init?: RequestInit): Promise<T> => {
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
  return (body as { data: T }).data;
};

export const api = createApi(request);
export { ApiError } from "./api-shared";
