import Link from "next/link";

export const GITHUB_URL = "https://github.com/develoFavour/relay";

type Section = "docs" | "dashboard";

function navClass(section: Section, active?: Section) {
  return `transition-colors ${active === section ? "text-obsidian" : "hover:text-obsidian"}`;
}

// SiteHeader and SiteFooter are the public shell shared by the landing page
// and the developer docs.
export function SiteHeader({ active }: { active?: Section }) {
  return (
    <header className="sticky top-0 z-20 border-b border-cloud bg-snow/95 backdrop-blur-sm">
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
          <Link href="/docs" className={navClass("docs", active)}>
            Docs
          </Link>
          <Link href="/dashboard" className={navClass("dashboard", active)}>
            Dashboard
          </Link>
          <a href={GITHUB_URL} className="transition-colors hover:text-obsidian">
            GitHub
          </a>
        </nav>

        <Link
          href="/dashboard"
          className="btn-obsidian inline-flex items-center gap-2 !rounded-full px-4 py-2 text-[14px] font-normal"
        >
          Open dashboard
        </Link>
      </div>
    </header>
  );
}

export function SiteFooter() {
  return (
    <footer className="mt-20 flex flex-wrap items-center justify-between gap-4 border-t border-cloud pt-8 pb-4 text-[13px] text-fog">
      <div className="flex items-center gap-2.5">
        <span className="inline-flex h-6 w-6 items-center justify-center rounded-[8px] bg-obsidian text-[11px] font-bold text-snow">
          R
        </span>
        <span>Relay · durable execution for Go</span>
      </div>
      <nav className="flex flex-wrap items-center gap-6">
        <Link href="/docs" className="transition-colors hover:text-obsidian">
          Docs
        </Link>
        <Link href="/dashboard" className="transition-colors hover:text-obsidian">
          Dashboard
        </Link>
        <a href={GITHUB_URL} className="transition-colors hover:text-obsidian">
          GitHub
        </a>
        <a href={`${GITHUB_URL}/tree/main/docs/adr`} className="transition-colors hover:text-obsidian">
          ADRs
        </a>
        <span>MIT</span>
      </nav>
    </footer>
  );
}
