import { cookies } from "next/headers";
import { redirect } from "next/navigation";
import { AppSidebar } from "@/components/app-sidebar";
import { SidebarInset, SidebarProvider, SidebarTrigger } from "@/components/ui/sidebar";
import { api } from "@/lib/api-server";
import { SESSION_COOKIE } from "@/lib/session";

// The (dashboard) route group shares this shell: a collapsible sidebar
// and a content inset. The landing page stays outside it.
export default async function DashboardLayout({ children }: { children: React.ReactNode }) {
  const session = (await cookies()).get(SESSION_COOKIE)?.value;
  if (!session) {
    redirect("/signin");
  }
  // Also validates the session: an expired one redirects to /signin.
  const me = await api.me();

  return (
    <SidebarProvider>
      <AppSidebar userEmail={me.user?.email} />
      <SidebarInset>
        <header className="flex h-14 shrink-0 items-center gap-2 border-b border-cloud px-4">
          <SidebarTrigger className="-ml-1" />
          <span className="text-sm text-fog">Relay control plane</span>
        </header>
        <main className="flex-1 p-6">
          <div className="mx-auto w-full max-w-6xl">{children}</div>
        </main>
      </SidebarInset>
    </SidebarProvider>
  );
}
