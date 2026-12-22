"use client";

import { Warning } from "@phosphor-icons/react";
interface ErrorDisplayProps {
  title: string;
  message?: string;
  action?: React.ReactNode;
}
export default function ErrorDisplay({ title, message, action }: ErrorDisplayProps) {
  return (
    <div className="relative flex items-center justify-center min-h-screen p-6">
      <div className="text-center max-w-sm">
        <div className="glass-chip mx-auto mb-4 flex h-10 w-10 items-center justify-center rounded-md">
          <Warning size={20} weight="light" className="text-main-text" />
        </div>
        <h1 className="text-sm font-medium text-main-text mb-1.5">{title}</h1>
        {message && (
          <p className="text-[11px] text-muted-text mb-5">{message}</p>
        )}
        {action}
      </div>
    </div>
  );
}
