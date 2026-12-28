"use client";

import { UsersThree } from "@phosphor-icons/react";

export function PeopleEmptyState() {
  return (
    <div className="flex min-h-[45vh] items-center justify-center p-6">
      <div className="flex w-full max-w-md flex-col items-center gap-5 text-center">
        <div className="relative flex h-20 w-20 items-center justify-center">
          <div className="glass-chip absolute inset-0 rounded-full" />
          <UsersThree size={32} weight="light" className="relative text-main-text/50" />
        </div>
        <div className="space-y-2">
          <p className="text-[15px] font-medium tracking-tight text-main-text">No people yet</p>
          <p className="mx-auto max-w-[330px] text-[13px] leading-relaxed text-muted-text">
            People are grouped automatically as AI indexing detects faces in your photos. Make sure
            AI indexing is enabled and the optional face models are installed.
          </p>
        </div>
      </div>
    </div>
  );
}
