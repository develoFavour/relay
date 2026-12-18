"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

type AuthMode = "signin" | "signup";

// AuthForm posts to the login or signup BFF route, which sets the session
// cookie. Signup starts a session immediately, so reviewers land in the
// dashboard without a second form.
export function SignInForm({ next, mode = "signin" }: { next: string; mode?: AuthMode }) {
  const router = useRouter();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [pending, setPending] = useState(false);
  const signup = mode === "signup";
  const endpoint = signup ? "/api/auth/signup" : "/api/auth/login";
  const nextQuery = next && next !== "/dashboard" ? `?next=${encodeURIComponent(next)}` : "";

  async function submit(event: React.FormEvent) {
    event.preventDefault();
    setPending(true);
    setError(null);
    try {
      const res = await fetch(endpoint, {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({ email, password }),
      });
      const body = await res.json().catch(() => null);
      if (!res.ok) {
        throw new Error(body?.error?.message ?? (signup ? "Sign up failed" : "Sign in failed"));
      }
      router.push(next);
      router.refresh();
    } catch (err) {
      setError(
        err instanceof Error ? err.message : signup ? "Sign up failed" : "Sign in failed",
      );
      setPending(false);
    }
  }

  return (
    <form onSubmit={submit} className="mt-8 space-y-4">
      <div className="space-y-2">
        <label htmlFor="email" className="text-[13px] font-medium text-graphite">
          Email
        </label>
        <Input
          id="email"
          type="email"
          autoComplete="username"
          required
          value={email}
          onChange={(e) => setEmail(e.target.value)}
          placeholder="you@example.com"
          className="!rounded-[14px] border-cloud bg-snow text-[14px]"
        />
      </div>
      <div className="space-y-2">
        <label htmlFor="password" className="text-[13px] font-medium text-graphite">
          Password
        </label>
        <Input
          id="password"
          type="password"
          autoComplete={signup ? "new-password" : "current-password"}
          required
          minLength={signup ? 8 : undefined}
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          placeholder="••••••••"
          className="!rounded-[14px] border-cloud bg-snow text-[14px]"
        />
        {signup && <p className="text-[12px] text-fog">At least 8 characters.</p>}
      </div>

      {error && (
        <p className="rounded-[14px] border border-ember/30 bg-ember/5 px-4 py-3 text-[13px] text-ember">
          {error}
        </p>
      )}

      <Button
        type="submit"
        disabled={pending}
        className="w-full !rounded-[14px] bg-obsidian py-3 text-[14px] text-snow hover:bg-graphite"
      >
        {pending
          ? signup
            ? "Creating account…"
            : "Signing in…"
          : signup
            ? "Create account"
            : "Sign in"}
      </Button>

      <p className="pt-1 text-center text-[13px] text-steel">
        {signup ? "Already have an account? " : "New to Relay? "}
        <Link
          href={signup ? `/signin${nextQuery}` : `/signup${nextQuery}`}
          className="font-medium text-obsidian underline decoration-mist underline-offset-4 transition-colors hover:decoration-obsidian"
        >
          {signup ? "Sign in" : "Create an account"}
        </Link>
      </p>
    </form>
  );
}
