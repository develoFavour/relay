"use client";

import { useRouter } from "next/navigation";
import { useState } from "react";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

// SignInForm posts to the BFF login route, which sets the session cookie.
export function SignInForm({ next }: { next: string }) {
  const router = useRouter();
  const [email, setEmail] = useState("");
  const [password, setPassword] = useState("");
  const [error, setError] = useState<string | null>(null);
  const [pending, setPending] = useState(false);

  async function submit(event: React.FormEvent) {
    event.preventDefault();
    setPending(true);
    setError(null);
    try {
      const res = await fetch("/api/auth/login", {
        method: "POST",
        headers: { "content-type": "application/json" },
        body: JSON.stringify({ email, password }),
      });
      const body = await res.json().catch(() => null);
      if (!res.ok) {
        throw new Error(body?.error?.message ?? "Sign in failed");
      }
      router.push(next);
      router.refresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Sign in failed");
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
          placeholder="admin@relay.local"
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
          autoComplete="current-password"
          required
          value={password}
          onChange={(e) => setPassword(e.target.value)}
          placeholder="••••••••"
          className="!rounded-[14px] border-cloud bg-snow text-[14px]"
        />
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
        {pending ? "Signing in…" : "Sign in"}
      </Button>
    </form>
  );
}
