"use client";

import type { ReactNode } from "react";

/** Outer tray + inner plate. Radius concentric so the gap stays even. */
export function SettingsGroup({
  title,
  description,
  children,
}: {
  title?: string;
  description?: string;
  children: ReactNode;
}) {
  return (
    <section className="flex flex-col gap-3">
      {(title || description) && (
        <div className="px-1">
          {title && (
            <h3 className="text-[15px] font-medium tracking-tight text-main-text text-balance">{title}</h3>
          )}
          {description && (
            <p className="mt-1 max-w-[62ch] text-[13px] leading-relaxed text-muted-text">{description}</p>
          )}
        </div>
      )}
      <div className="glass-soft rounded-[1.75rem] p-1.5">
        <div className="glass-chip overflow-hidden rounded-[calc(1.75rem-0.375rem)]">
          {children}
        </div>
      </div>
    </section>
  );
}
