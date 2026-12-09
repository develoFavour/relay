import type { Metadata } from "next";
import Link from "next/link";
import { Providers } from "./providers";
import "./globals.css";

export const metadata: Metadata = {
  title: "Relay Dashboard",
  description: "Observability for Relay durable executions",
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en">
      <body className="antialiased">
        <Providers>
          <header className="sticky top-0 z-20 border-b border-white/10 bg-[#05060f]/80 backdrop-blur">
            <div className="mx-auto flex max-w-6xl items-center justify-between px-6 py-3">
              <Link href="/" className="font-extrabold tracking-[0.2em] text-cyan-300">
                ◈ RELAY
              </Link>
              <nav className="flex gap-5 text-sm font-semibold text-zinc-400">
                <Link href="/" className="hover:text-zinc-100">
                  Executions
                </Link>
              </nav>
            </div>
          </header>
          <main className="mx-auto max-w-6xl px-6 py-8">{children}</main>
        </Providers>
      </body>
    </html>
  );
}
