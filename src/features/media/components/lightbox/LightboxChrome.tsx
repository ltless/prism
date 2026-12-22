"use client";

import type { ButtonHTMLAttributes, ReactNode } from "react";
import { cn } from "@/core/utils/cn";

const EASE = "cubic-bezier(0.32,0.72,0,1)";

/** Floating dark glass island over the full-bleed lightbox stage. */
export function ChromeIsland({
  className,
  children,
}: {
  className?: string;
  children: ReactNode;
}) {
  return (
    <div
      className={cn(
        "pointer-events-auto rounded-full p-1",
        "bg-[#0c0c0e]/60 ring-1 ring-white/15 backdrop-blur-2xl backdrop-saturate-150",
        "shadow-[inset_0_1px_0_rgba(255,255,255,0.18),0_12px_36px_rgba(0,0,0,0.35)]",
        className,
      )}
      style={{ transition: `transform 500ms ${EASE}, opacity 500ms ${EASE}` }}
    >
      <div className="flex items-center gap-0.5">{children}</div>
    </div>
  );
}

export function IslandButton({
  active,
  className,
  children,
  ...props
}: ButtonHTMLAttributes<HTMLButtonElement> & { active?: boolean }) {
  return (
    <button
      type="button"
      className={cn(
        "group relative flex h-9 w-9 items-center justify-center rounded-full cursor-pointer",
        "text-white/75 hover:text-white",
        "active:scale-[0.96]",
        active ? "bg-white text-[#0c0c0e]" : "hover:bg-white/10",
        className,
      )}
      style={{ transition: `transform 400ms ${EASE}, background-color 400ms ${EASE}, color 400ms ${EASE}` }}
      {...props}
    >
      {children}
    </button>
  );
}

export const CHROME_EASE = EASE;
