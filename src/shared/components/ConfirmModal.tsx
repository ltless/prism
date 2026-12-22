"use client";

import { useRef } from "react";
import { createPortal } from "react-dom";
import { m, AnimatePresence } from "motion/react";
import { Warning, X } from "@phosphor-icons/react";
import { useFocusTrap } from "../hooks/useFocusTrap";
import { useScrollLock } from "../hooks/useScrollLock";
import { useReducedMotion } from "../hooks/useReducedMotion";

interface ConfirmModalProps {
  isOpen: boolean;
  title: string;
  message: string;
  confirmLabel?: string;
  cancelLabel?: string;
  onConfirm: () => void;
  onCancel: () => void;
}

export function ConfirmModal({
  isOpen,
  title,
  message,
  confirmLabel = "Confirm",
  cancelLabel = "Cancel",
  onConfirm,
  onCancel,
}: ConfirmModalProps) {
  const modalRef = useRef<HTMLDivElement>(null);
  useFocusTrap(modalRef, isOpen);
  useScrollLock(isOpen);
  const reduced = useReducedMotion();

  if (typeof document === "undefined") return null;

  return createPortal(
    <AnimatePresence>
      {isOpen && (
        <div ref={modalRef} role="dialog" aria-modal="true" aria-labelledby="confirm-modal-title" className="fixed inset-0 z-modal flex items-center justify-center p-4">
          <m.div
            initial={{ opacity: 0 }}
            animate={{ opacity: 1 }}
            exit={{ opacity: 0 }}
            transition={{ duration: reduced ? 0 : 0.15 }}
            onClick={onCancel}
            className="glass-overlay absolute inset-0"
          />

          <m.div
            initial={{ scale: reduced ? 1 : 0.97, opacity: 0, y: reduced ? 0 : 6 }}
            animate={{ scale: 1, opacity: 1, y: 0 }}
            exit={{ scale: reduced ? 1 : 0.97, opacity: 0, y: reduced ? 0 : 6 }}
            transition={{ duration: reduced ? 0 : 0.15 }}
            className="glass-strong relative z-10 flex w-full max-w-sm flex-col overflow-hidden rounded-[2rem] p-5 sm:p-6"
          >
            <div className="mb-4 flex items-center justify-between gap-3">
              <div className="flex min-w-0 items-center gap-2.5">
                <div className="glass-chip flex h-8 w-8 shrink-0 items-center justify-center rounded-full text-main-text">
                  <Warning size={14} weight="fill" />
                </div>
                <h3 id="confirm-modal-title" className="truncate text-[13px] font-medium tracking-[-0.01em] text-main-text">
                  {title}
                </h3>
              </div>
              <button
                type="button"
                onClick={onCancel}
                aria-label="Close"
                className="flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-full text-muted-text transition-colors hover:bg-main-text/[0.06] hover:text-main-text"
              >
                <X size={14} weight="light" />
              </button>
            </div>

            <p className="mb-5 whitespace-normal text-[12px] leading-relaxed text-muted-text">
              {message}
            </p>

            <div className="flex gap-2">
              <button
                type="button"
                onClick={onCancel}
                className="glass-chip h-10 flex-1 cursor-pointer rounded-full text-[12px] font-medium text-main-text transition-colors hover:bg-main-text/[0.06]"
              >
                {cancelLabel}
              </button>
              <button
                type="button"
                onClick={onConfirm}
                className="h-10 flex-1 cursor-pointer rounded-full bg-main-text text-[12px] font-medium text-app-bg transition-opacity hover:opacity-90"
              >
                {confirmLabel}
              </button>
            </div>
          </m.div>
        </div>
      )}
    </AnimatePresence>,
    document.body
  );
}
