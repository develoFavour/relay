import { NextRequest } from "next/server";
import { exchangeSession } from "@/lib/auth-proxy";

// Creates an account at the Go API and immediately starts its session.
export async function POST(request: NextRequest) {
  return exchangeSession(request, "signup");
}
