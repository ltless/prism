"use client";

import { useState, useEffect, useRef, useEffectEvent } from "react";
import { createPortal } from "react-dom";
import { m, AnimatePresence } from "motion/react";
import { X, Check } from "@phosphor-icons/react";
import { useFocusTrap } from "@/shared/hooks/useFocusTrap";
import { useScrollLock } from "@/shared/hooks/useScrollLock";
import { useReducedMotion } from "@/shared/hooks/useReducedMotion";

interface RenameModalProps {
 isOpen: boolean;
 onClose: () => void;
 onRename: (newTitle: string) => Promise<void>;
 initialTitle: string;
}

// Because window.prompt was too fast, too stable, and didn't consume enough CPU cycles,
// we spent half an hour building a custom Framer Motion modal just to feel premium.
export function RenameModal({ isOpen, onClose, onRename, initialTitle }: RenameModalProps) {
 const [title, setTitle] = useState(initialTitle);
 const [loading, setLoading] = useState(false);
  const inputRef = useRef<HTMLInputElement>(null);
  const modalRef = useRef<HTMLDivElement>(null);
  useFocusTrap(modalRef, isOpen);
  useScrollLock(isOpen);
  const reduced = useReducedMotion();

   useEffect(() => {
   if (isOpen) {
    // eslint-disable-next-line react-hooks/set-state-in-effect
    setTitle(initialTitle);
    inputRef.current?.focus();
   }
  }, [isOpen, initialTitle]);

 const onEscape = useEffectEvent(() => { onClose(); });
 useEffect(() => {
 if (!isOpen) return;
 // Listening to Escape because clicking the close button or clicking outside is too mainstream
 const handleKeyDown = (e: KeyboardEvent) => {
 if (e.key === "Escape") onEscape();
 };
 window.addEventListener("keydown", handleKeyDown);
 return () => window.removeEventListener("keydown", handleKeyDown);
 }, [isOpen]);

 const handleSubmit = async (e: React.FormEvent) => {
 e.preventDefault();
 if (!title.trim() || title.trim() === initialTitle) {
 onClose();
 return;
 }
 setLoading(true);
 try {
 await onRename(title.trim());
 onClose();
 } finally {
 setLoading(false);
 }
 };

if (typeof document === "undefined") return null;

return createPortal(
  <AnimatePresence>
  {isOpen && (
  <div ref={modalRef} role="dialog" aria-modal="true" aria-labelledby="rename-modal-title" className="fixed inset-0 z-modal flex items-center justify-center p-4">
  <m.div
  initial={{ opacity: 0 }}
  animate={{ opacity: 1 }}
  exit={{ opacity: 0 }}
  transition={{ duration: reduced ? 0 : 0.2 }}
  onClick={onClose}
  className="glass-overlay absolute inset-0"
  />

  <m.div
  initial={{ scale: reduced ? 1 : 0.95, opacity: 0, y: reduced ? 0 : 10 }}
  animate={{ scale: 1, opacity: 1, y: 0 }}
  exit={{ scale: reduced ? 1 : 0.95, opacity: 0, y: reduced ? 0 : 10 }}
  transition={{ duration: reduced ? 0 : 0.2 }}
 className="glass-strong relative flex w-full max-w-md flex-col overflow-hidden rounded-[2rem] p-5 sm:p-6"
 >
 <div className="mb-5 flex items-center justify-between gap-3 border-b border-main-border/50 pb-4">
 <h3 id="rename-modal-title" className="text-[13px] font-medium tracking-[-0.01em] text-main-text">
 Rename Asset
 </h3>
 <button
 	type="button"
 	onClick={onClose}
 	aria-label="Close"
 	className="flex h-8 w-8 items-center justify-center rounded-full text-muted-text transition-colors hover:bg-main-text/[0.06] hover:text-main-text cursor-pointer"
 >
 <X size={14} weight="light" />
 </button>
 </div>

 <form onSubmit={handleSubmit} className="space-y-5">
 <div className="space-y-2">
 <label htmlFor="rename-input" className="block px-1 text-[11px] font-medium uppercase tracking-[0.14em] text-muted-text">
 Asset Title
 </label>
 <input
 id="rename-input"
 ref={inputRef}
 type="text"
 value={title}
 onChange={(e) => setTitle(e.target.value)}
  className="glass-input h-11 w-full rounded-full px-4 text-[13px] font-medium text-main-text outline-none transition-shadow focus:ring-2 focus:ring-primary/40"
 />
 </div>

 <div className="flex gap-2">
 <button
 type="button"
 onClick={onClose}
 className="glass-chip h-10 flex-1 rounded-full text-[12px] font-medium text-main-text transition-colors hover:bg-main-text/[0.06] cursor-pointer"
 >
 Cancel
 </button>
 <button
 type="submit"
 disabled={loading || !title.trim() || title.trim() === initialTitle}
 className="flex h-10 flex-1 cursor-pointer items-center justify-center gap-1.5 rounded-full bg-primary text-[12px] font-medium text-primary-foreground transition-opacity hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-50"
 >
 {loading ? "Saving..." : <>
 <Check size={12} weight="fill" />
 Rename
 </>}
 </button>
 </div>
 </form>
 </m.div>
 </div>
)}
  </AnimatePresence>,
  document.body
 );
}