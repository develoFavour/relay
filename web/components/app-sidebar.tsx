"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { usePathname, useRouter } from "next/navigation";
import {
  AlertTriangle,
  BookOpen,
  CheckCircle2,
  CircleDot,
  Clock,
  ExternalLink,
  KeyRound,
  LayoutDashboard,
  LogOut,
} from "lucide-react";
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarGroup,
  SidebarGroupContent,
  SidebarGroupLabel,
  SidebarHeader,
  SidebarMenu,
  SidebarMenuButton,
  SidebarMenuItem,
  SidebarRail,
} from "@/components/ui/sidebar";

const GITHUB_URL = "https://github.com/develoFavour/relay";

const NAV = [
  { label: "Overview", href: "/dashboard", icon: LayoutDashboard, status: null },
  { label: "Running", href: "/dashboard?status=running", icon: CircleDot, status: "running" },
  { label: "Waiting", href: "/dashboard?status=waiting", icon: Clock, status: "waiting" },
  { label: "Completed", href: "/dashboard?status=completed", icon: CheckCircle2, status: "completed" },
  { label: "Failed", href: "/dashboard?status=failed", icon: AlertTriangle, status: "failed" },
] as const;

export function AppSidebar({ userEmail }: { userEmail?: string }) {
  const pathname = usePathname();
  const router = useRouter();
  const [signingOut, setSigningOut] = useState(false);
  // Read the status filter from the URL after hydration (useSearchParams
  // would suspend the client render and mismatch the server HTML).
  const [activeStatus, setActiveStatus] = useState<string | null>(null);
  useEffect(() => {
    setActiveStatus(new URLSearchParams(window.location.search).get("status"));
  }, [pathname]);

  async function signOut() {
    setSigningOut(true);
    try {
      await fetch("/api/auth/logout", { method: "POST" });
    } finally {
      router.push("/signin");
      router.refresh();
    }
  }

  return (
    <Sidebar>
      <SidebarHeader>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton size="lg" asChild>
              <Link href="/">
                <div className="flex aspect-square size-8 items-center justify-center rounded-[10px] bg-obsidian text-snow">
                  <span className="text-xs font-bold">R</span>
                </div>
                <div className="grid flex-1 text-left text-sm leading-tight">
                  <span className="truncate font-semibold text-obsidian">Relay</span>
                  <span className="truncate text-xs text-fog">Durable execution</span>
                </div>
              </Link>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarHeader>

      <SidebarContent>
        <SidebarGroup>
          <SidebarGroupLabel>Executions</SidebarGroupLabel>
          <SidebarGroupContent>
            <SidebarMenu>
              {NAV.map((item) => {
                const isActive = pathname === "/dashboard" && (item.status ?? null) === activeStatus;
                return (
                  <SidebarMenuItem key={item.label}>
                    <SidebarMenuButton asChild isActive={isActive} tooltip={item.label}>
                      <Link href={item.href} onClick={() => setActiveStatus(item.status)}>
                        <item.icon />
                        <span>{item.label}</span>
                      </Link>
                    </SidebarMenuButton>
                  </SidebarMenuItem>
                );
              })}
            </SidebarMenu>
          </SidebarGroupContent>
        </SidebarGroup>
        <SidebarGroup>
          <SidebarGroupLabel>Account</SidebarGroupLabel>
          <SidebarGroupContent>
            <SidebarMenu>
              <SidebarMenuItem>
                <SidebarMenuButton
                  asChild
                  isActive={pathname === "/api-keys"}
                  tooltip="API keys"
                >
                  <Link href="/api-keys">
                    <KeyRound />
                    <span>API keys</span>
                  </Link>
                </SidebarMenuButton>
              </SidebarMenuItem>
            </SidebarMenu>
          </SidebarGroupContent>
        </SidebarGroup>
      </SidebarContent>

      <SidebarFooter>
        {userEmail && (
          <div className="truncate px-2 pb-1 text-[12px] text-fog" title={userEmail}>
            {userEmail}
          </div>
        )}
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton asChild tooltip="Developer docs">
              <Link href="/docs">
                <BookOpen />
                <span>Docs</span>
              </Link>
            </SidebarMenuButton>
          </SidebarMenuItem>
          <SidebarMenuItem>
            <SidebarMenuButton asChild tooltip="GitHub">
              <a href={GITHUB_URL} target="_blank" rel="noreferrer">
                <ExternalLink />
                <span>Source code</span>
              </a>
            </SidebarMenuButton>
          </SidebarMenuItem>
          <SidebarMenuItem>
            <SidebarMenuButton onClick={signOut} disabled={signingOut} tooltip="Sign out">
              <LogOut />
              <span>{signingOut ? "Signing out…" : "Sign out"}</span>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarFooter>
      <SidebarRail />
    </Sidebar>
  );
}
