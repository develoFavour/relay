import { NextRequest, NextResponse } from "next/server";
import { SESSION_COOKIE } from "@/lib/session";

const API_URL = process.env.API_URL ?? "http://localhost:8080";

// exchangeSession forwards credentials to the Go API's login or signup
// endpoint and turns the returned token into the first-party HttpOnly cookie.
// The token itself is never exposed to browser JavaScript.
export async function exchangeSession(
  request: NextRequest,
  path: "login" | "signup",
): Promise<NextResponse> {
  const body = await request.text();

  let upstream: Response;
  try {
    upstream = await fetch(`${API_URL}/api/v1/auth/${path}`, {
      method: "POST",
      headers: { "content-type": "application/json" },
      body,
      cache: "no-store",
    });
  } catch {
    return NextResponse.json(
      { error: { code: "bad_gateway", message: "the Relay API is unreachable" } },
      { status: 502 },
    );
  }

  const data = await upstream.json().catch(() => null);
  if (!upstream.ok || !data?.data?.token) {
    return NextResponse.json(
      data ?? { error: { code: "auth_failed", message: "authentication failed" } },
      { status: upstream.status },
    );
  }

  const absoluteExpiry = data.data.absoluteExpiresAt
    ? new Date(data.data.absoluteExpiresAt).getTime()
    : Date.now() + 30 * 24 * 60 * 60 * 1000;

  const response = NextResponse.json({ data: data.data.user });
  response.cookies.set(SESSION_COOKIE, data.data.token, {
    httpOnly: true,
    sameSite: "lax",
    secure: process.env.NODE_ENV === "production",
    path: "/",
    maxAge: Math.max(60, Math.floor((absoluteExpiry - Date.now()) / 1000)),
  });
  return response;
}
