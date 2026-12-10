"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import { usePathname } from "next/navigation";
import {
  AlertTriangle,
  CheckCircle2,
  CircleDot,
  Clock,
  ExternalLink,
  LayoutDashboard,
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

export function AppSidebar() {
  const pathname = usePathname();
  // Read the status filter from the URL after hydration (useSearchParams
  // would suspend the client render and mismatch the server HTML).
  const [activeStatus, setActiveStatus] = useState<string | null>(null);
  useEffect(() => {
    setActiveStatus(new URLSearchParams(window.location.search).get("status"));
  }, [pathname]);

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
      </SidebarContent>

      <SidebarFooter>
        <SidebarMenu>
          <SidebarMenuItem>
            <SidebarMenuButton asChild tooltip="GitHub">
              <a href={GITHUB_URL} target="_blank" rel="noreferrer">
                <ExternalLink />
                <span>Source code</span>
              </a>
            </SidebarMenuButton>
          </SidebarMenuItem>
        </SidebarMenu>
      </SidebarFooter>
      <SidebarRail />
    </Sidebar>
  );
}
