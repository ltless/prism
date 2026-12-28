"use client";

import dynamic from "next/dynamic";
import { useSidebar } from "@/components/sidebar-context";
import { HealthBanner } from "./HealthBanner";
import { SIDEBAR_WIDTH, SIDEBAR_COLLAPSED_WIDTH, SIDEBAR_TRANSITION_MS, SIDEBAR_LABEL_MS } from "@/components/sidebar/constants";

// No SSR: the bar measures itself on layout, so server markup would only
// hydrate into a different width.
const TopBar = dynamic(() => import("./TopBarClient").then(mod => mod.TopBar), {
  ssr: false,
  loading: () => (
    <div className="pointer-events-none fixed inset-x-0 top-[max(0.75rem,env(safe-area-inset-top))] z-topbar flex justify-center px-4 md:top-5 md:px-10 md:pl-[calc(var(--sidebar-w)+2.5rem)]">
      <div className="glass-pill h-12 w-[min(42rem,100%)] animate-pulse rounded-full" />
    </div>
  ),
});

export function MainContentWrapper({ children }: { children: React.ReactNode }) {
  const { isCollapsed } = useSidebar();

  return (
    <main
      id="main-content"
      style={{
        "--sidebar-w": `${isCollapsed ? SIDEBAR_COLLAPSED_WIDTH : SIDEBAR_WIDTH}px`,
        transition: `padding ${SIDEBAR_TRANSITION_MS}ms cubic-bezier(0.32, 0.72, 0, 1) ${SIDEBAR_LABEL_MS}ms`,
      } as React.CSSProperties}
      className="flex-1 flex flex-col min-h-0 relative h-full md:pl-[var(--sidebar-w)]"
    >
      <TopBar />
      <HealthBanner />
      <div className="flex-1 flex flex-col relative overflow-y-auto custom-scroll">
        {children}
      </div>
    </main>
  );
}
