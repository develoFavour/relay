import Link from "next/link";
import { SignInForm } from "@/components/sign-in-form";

// Signup page: same shell as sign-in, without the dashboard sidebar.
export default async function SignUpPage({
  searchParams,
}: {
  searchParams: Promise<{ next?: string }>;
}) {
  const { next } = await searchParams;
  // Only allow internal redirects.
  const target = next && next.startsWith("/") && !next.startsWith("//") ? next : "/dashboard";

  return (
    <main className="grid min-h-screen place-items-center px-6 py-16">
      <div className="w-full max-w-[420px]">
        <Link
          href="/"
          className="mb-8 flex items-center justify-center gap-2.5 text-[18px] font-semibold tracking-tight text-obsidian"
        >
          <span className="inline-flex h-7 w-7 items-center justify-center rounded-[12px] bg-obsidian text-xs font-bold text-snow">
            R
          </span>
          Relay
        </Link>

        <div className="rounded-[36px] border border-cloud bg-snow p-8">
          <p className="text-[12px] uppercase tracking-[0.2em] text-ember">Control plane</p>
          <h1 className="mt-3 text-[32px] font-semibold leading-[1.2] text-obsidian">
            Create account
          </h1>
          <p className="mt-2 text-[14px] leading-[1.5] text-steel">
            Start durable workflows, send signals, and watch replay and compensation from the
            dashboard.
          </p>
          <SignInForm next={target} mode="signup" />
        </div>

        <p className="mt-6 text-center text-[13px] text-fog">
          Relay is open source ·{" "}
          <Link
            href="/"
            className="underline decoration-mist underline-offset-4 transition-colors hover:text-obsidian"
          >
            back to the landing page
          </Link>
        </p>
      </div>
    </main>
  );
}
