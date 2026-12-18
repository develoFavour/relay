import { NextRequest } from "next/server";
import { exchangeSession } from "@/lib/auth-proxy";

// Exchanges credentials for a session at the Go API and stores the token in
// a first-party HttpOnly cookie.
export async function POST(request: NextRequest) {
  return exchangeSession(request, "login");
}
