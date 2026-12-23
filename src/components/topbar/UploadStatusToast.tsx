"use client";

import { m, AnimatePresence } from "motion/react";
import { createPortal } from "react-dom";
import { Spinner, CheckCircle, Warning, X } from "@phosphor-icons/react";
import { cn } from "@/core/utils/cn";

interface UploadStatusToastProps {
  isUploading: boolean;
  uploadProgress: number;
  uploadResult: {
    success: boolean;
    message: string;
    successCount?: number;
    errorCount?: number;
  } | null;
  waitingCount: number;
  onDismiss: () => void;
}

type ToastVariant = {
  header: string;
  Icon: typeof Spinner;
  iconProps?: { weight?: "fill" | "bold" };
};

// The toast has exactly four visual states; one lookup replaces the three
// nested ternary chains (icon / header) the component used to branch on.
function toastVariant(isUploading: boolean, result: UploadStatusToastProps["uploadResult"]): ToastVariant {
  if (isUploading) {
    return { header: "Processing", Icon: Spinner, iconProps: { weight: "bold" } };
  }
  if (result?.success) {
    return { header: "Done", Icon: CheckCircle, iconProps: { weight: "fill" } };
  }
  const isPartial = !result?.success && (result?.successCount ?? 0) > 0;
  if (isPartial) {
    return { header: "Partial", Icon: Warning, iconProps: { weight: "fill" } };
  }
  return { header: "Failed", Icon: Warning, iconProps: { weight: "fill" } };
}

export function UploadStatusToast({ isUploading, uploadProgress, uploadResult, waitingCount, onDismiss }: UploadStatusToastProps) {
  const show = isUploading || uploadResult || waitingCount > 0;
  if (!show) return null;
  if (typeof window === "undefined") return null;

  const { header, Icon, iconProps } = toastVariant(isUploading, uploadResult);

  if (typeof document === "undefined") return null;

  return createPortal(
    <AnimatePresence mode="wait">
      <m.div
        initial={{ x: 80, opacity: 0 }}
        animate={{ x: 0, opacity: 1 }}
        exit={{ x: 80, opacity: 0 }}
        transition={{ duration: 0.3, ease: [0.16, 1, 0.3, 1] }}
        className="fixed bottom-[calc(var(--mobile-nav-h)+1rem)] right-4 md:bottom-5 md:right-5 z-toast w-[calc(100vw-2rem)] md:w-80 flex flex-col items-end gap-2"
      >
        {waitingCount > 0 && (
          <m.div
            initial={{ y: 8, opacity: 0 }}
            animate={{ y: 0, opacity: 1 }}
            exit={{ y: 8, opacity: 0 }}
            className="glass-chip flex items-center gap-1.5 rounded-full px-2.5 py-1 text-[10px] font-medium uppercase tracking-[0.14em] text-main-text"
          >
            <span className="h-1 w-1 rounded-full bg-main-text/70 animate-pulse" />
            {waitingCount} queued
          </m.div>
        )}

        <div className="glass-strong relative flex w-full flex-col gap-2.5 overflow-hidden rounded-2xl p-3">
          <div className="flex items-start gap-2.5">
            <div className="flex h-[30px] w-[30px] shrink-0 items-center justify-center rounded-full bg-surface-bg text-main-text">
              <Icon size={15} className={cn(isUploading && "animate-spin")} weight={iconProps?.weight} />
            </div>
            <div className="min-w-0 flex-1 pr-6">
              <p className="text-[12px] font-medium leading-snug tracking-[-0.01em] text-main-text">
                {header}
              </p>
              <p className="mt-0.5 break-words text-[11px] leading-relaxed text-muted-text whitespace-normal">
                {isUploading ? `${Math.round(uploadProgress)}%` : uploadResult?.message}
              </p>
            </div>
            {!isUploading && (
              <button
                type="button"
                onClick={onDismiss}
                aria-label="Dismiss"
                className="absolute right-2 top-2 flex h-[22px] w-[22px] items-center justify-center rounded-full text-muted-text transition-colors duration-200 hover:bg-surface-bg hover:text-main-text cursor-pointer"
              >
                <X size={12} weight="light" />
              </button>
            )}
          </div>

          {isUploading && (
            <div className="h-1 w-full bg-surface-bg rounded-full overflow-hidden">
              <m.div initial={{ scaleX: 0 }} animate={{ scaleX: uploadProgress / 100 }}
                className="h-full bg-primary rounded-full origin-left" transition={{ type: "spring", bounce: 0, duration: 0.3 }}
              />
            </div>
          )}
        </div>
      </m.div>
    </AnimatePresence>,
    document.body
  );
}
