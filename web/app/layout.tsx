import type { Metadata } from "next";
import { DM_Sans } from "next/font/google";
import Link from "next/link";
import { Providers } from "./providers";
import "./globals.css";

const dmSans = DM_Sans({
  subsets: ["latin"],
  weight: ["300", "400", "500", "600", "700"],
  variable: "--font-dm-sans",
  display: "swap",
});

export const metadata: Metadata = {
  title: "Relay — Durable Execution",
  description: "Observability and control plane for Relay durable executions",
};

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="en" className={dmSans.variable}>
      <body className="min-h-screen bg-paper text-graphite antialiased">
        <Providers>
          <header className="sticky top-0 z-20 bg-snow/95 backdrop-blur-sm">
            <div className="mx-auto flex max-w-[1200px] items-center justify-between px-6 py-4">
              <Link
                href="/"
                className="flex items-center gap-2.5 text-[18px] font-semibold tracking-tight text-obsidian"
              >
                <span className="inline-flex h-7 w-7 items-center justify-center rounded-[12px] bg-obsidian text-xs font-bold text-snow">
                  R
                </span>
                <span>Relay</span>
              </Link>

              <nav className="hidden items-center gap-8 text-[14px] font-normal text-graphite sm:flex">
                <Link href="/dashboard" className="transition-colors hover:text-obsidian">
                  Dashboard
                </Link>
                <Link href="/dashboard?status=running" className="transition-colors hover:text-obsidian">
                  Active
                </Link>
                <Link href="/dashboard?status=failed" className="transition-colors hover:text-obsidian">
                  Failed
                </Link>
              </nav>

              <div className="flex items-center gap-2">
                <Link
                  href="/dashboard"
                  className="btn-obsidian inline-flex items-center gap-2 !rounded-full px-4 py-2 text-[14px] font-normal"
                >
                  <span>Open dashboard</span>
                </Link>
              </div>
            </div>
          </header>

          <main className="mx-auto max-w-[1200px] px-6 py-12 sm:py-16">{children}</main>
        </Providers>
      </body>
    </html>
  );
}
