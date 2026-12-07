"use client";

import dynamic from "next/dynamic";
import { useSidebar } from "@/components/sidebar-context";
import { SIDEBAR_WIDTH, SIDEBAR_COLLAPSED_WIDTH, SIDEBAR_TRANSITION_MS, SIDEBAR_LABEL_MS } from "@/components/sidebar/constants";

// No SSR: the bar measures itself on layout, so server markup would only
// hydrate into a different width.
const TopBar = dynamic(() => import("./TopBarClient").then(mod => mod.TopBar), {
  ssr: false,
  loading: () => (
    <div className="sticky top-0 z-topbar w-full bg-app-bg px-4 md:px-6 py-2">
      <div className="w-full h-8 bg-surface-bg/50 rounded-md animate-pulse" />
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
      <div className="flex-1 flex flex-col relative overflow-y-auto custom-scroll">
        {children}
      </div>
    </main>
  );
}
