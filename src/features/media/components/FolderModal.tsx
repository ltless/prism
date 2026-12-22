"use client";

import { useState, useEffect, useRef } from "react";
import { createPortal } from "react-dom";
import { useRouter } from "next/navigation";
import { X, FloppyDisk, Spinner, Folder, Sparkle } from "@phosphor-icons/react";
import { cn } from "@/core/utils/cn";
import { createFolderAction } from "../services/mediaFolderActions";
import { SMART_CATEGORIES } from "../utils/smartCategories";
import { toast } from "sonner";
import { useFocusTrap } from "@/shared/hooks/useFocusTrap";
import { useScrollLock } from "@/shared/hooks/useScrollLock";

const COLORS = [
  { id: 'zinc', hex: '#71717a' },
  { id: 'blue', hex: '#3b82f6' },
  { id: 'rose', hex: '#f43f5e' },
  { id: 'emerald', hex: '#10b981' },
  { id: 'amber', hex: '#f59e0b' },
  { id: 'indigo', hex: '#6366f1' },
  { id: 'violet', hex: '#8b5cf6' },
];

const MIN_SCORE = 0.6;

interface FolderModalProps {
  onClose: () => void;
}

export function FolderModal({ onClose }: FolderModalProps) {
  const router = useRouter();
  const [name, setName] = useState("");
  const [selectedColor, setSelectedColor] = useState("zinc");
  const [isSmart, setIsSmart] = useState(false);
  const [categories, setCategories] = useState<string[]>([]);
  const [isSaving, setIsSaving] = useState(false);
  const [error, setError] = useState("");
  const nameInputRef = useRef<HTMLInputElement>(null);
  const modalRef = useRef<HTMLDivElement>(null);

  useFocusTrap(modalRef, true);
  useScrollLock(true);

  useEffect(() => {
    nameInputRef.current?.focus();
  }, []);

  const toggleCategory = (cat: string) => {
    setCategories(prev => prev.includes(cat) ? prev.filter(c => c !== cat) : [...prev, cat]);
  };

  const handleSave = async () => {
    if (!name.trim()) { setError("Folder name is required"); return; }
    if (isSmart && categories.length === 0) { setError("Select at least one category"); return; }

    setIsSaving(true);
    setError("");

    try {
      const result = await createFolderAction(
        name.trim(),
        selectedColor,
        isSmart ? { categories, minScore: MIN_SCORE } : undefined,
      );
      if (!result.success) {
        setError(result.error || "Failed to create folder");
        return;
      }
      toast.success(isSmart ? "Smart folder created" : "Folder created");
      router.refresh();
      onClose();
    } finally {
      setIsSaving(false);
    }
  };

  if (typeof document === "undefined") return null;

  return createPortal(
    <div ref={modalRef} role="dialog" aria-modal="true" aria-labelledby="folder-modal-title" className="glass-overlay fixed inset-0 z-modal flex items-center justify-center p-4">
      <div className="glass-strong flex w-full max-w-sm flex-col overflow-hidden rounded-[2rem]">
        <div className="flex items-center justify-between gap-3 border-b border-main-border/50 px-5 py-4 sm:px-6">
          <h3 id="folder-modal-title" className="flex items-center gap-2 text-[13px] font-medium tracking-[-0.01em] text-main-text">
            <Folder size={14} weight="fill" className="text-main-text" />
            New Folder
          </h3>
          <button type="button" onClick={onClose} aria-label="Close" className="flex h-8 w-8 items-center justify-center rounded-full text-muted-text transition-colors duration-300 ease-out-expo hover:bg-main-text/[0.06] hover:text-main-text cursor-pointer">
            <X size={14} weight="light" />
          </button>
        </div>

        <div className="space-y-5 px-5 py-5 sm:px-6">
          {error && (
            <p className="glass-chip rounded-2xl px-4 py-2.5 text-[12px] font-medium text-main-text">
              {error}
            </p>
          )}

          <div className="space-y-2">
            <label htmlFor="folder-name-input" className="block px-1 text-[11px] font-medium uppercase tracking-[0.14em] text-muted-text">Folder Name</label>
            <input
              id="folder-name-input"
              ref={nameInputRef}
              value={name}
              onChange={e => setName(e.target.value)}
              onKeyDown={e => e.key === "Enter" && handleSave()}
              placeholder="e.g. Vacation 2024"
              className="glass-input h-11 w-full rounded-full px-4 text-[13px] text-main-text outline-none transition-shadow duration-300 ease-out-expo placeholder:text-muted-text/50 focus:ring-2 focus:ring-primary/40"
            />
          </div>

          <div className="space-y-2">
            <label id="folder-color-group" className="block px-1 text-[11px] font-medium uppercase tracking-[0.14em] text-muted-text">Label Color</label>
            <div className="glass-soft flex flex-wrap items-center gap-2 rounded-full px-3 py-2" role="group" aria-labelledby="folder-color-group">
              {COLORS.map(color => (
                <button
                  key={color.id}
                  type="button"
                  onClick={() => setSelectedColor(color.id)}
                  aria-label={`Color ${color.id}`}
                  className={cn("flex h-7 w-7 items-center justify-center rounded-full border-2 transition-[border-color,transform] duration-300 ease-out-expo cursor-pointer",
                    selectedColor === color.id ? "scale-110 border-main-text shadow-md" : "border-transparent hover:scale-105"
                  )}
                  style={{ backgroundColor: color.hex }}
                >
                  {selectedColor === color.id && <span className="h-1.5 w-1.5 rounded-full bg-white shadow-sm" />}
                </button>
              ))}
            </div>
          </div>

          <div className="space-y-2">
            <button
              type="button"
              onClick={() => { setIsSmart(v => !v); if (!isSmart) setCategories([]); }}
              aria-pressed={isSmart}
              className={cn(
                "glass-chip flex w-full items-center gap-2.5 rounded-2xl px-4 py-3 text-left transition-colors duration-300 ease-out-expo cursor-pointer",
                isSmart ? "ring-1 ring-main-text/25" : "hover:bg-main-text/[0.06]"
              )}
            >
              <Sparkle size={14} weight="fill" className={isSmart ? "text-main-text" : "text-muted-text"} />
              <span className={cn("flex-1 text-[12px] font-medium", isSmart ? "text-main-text" : "text-muted-text")}>
                Smart Folder
              </span>
              <span className={cn("text-[10px] font-medium uppercase tracking-[0.14em]", isSmart ? "text-main-text" : "text-muted-text/60")}>
                {isSmart ? "ON" : "OFF"}
              </span>
            </button>
            <p className={cn("px-1 text-[11px] leading-relaxed text-muted-text", !isSmart && "hidden")}>
              Auto-fills from AI tags. Minimum confidence {(MIN_SCORE * 100).toFixed(0)}%.
            </p>
            <div className={cn("flex flex-wrap gap-1.5", !isSmart && "hidden")} role="group" aria-label="Smart folder categories">
              {SMART_CATEGORIES.map(cat => (
                <button
                  key={cat}
                  type="button"
                  onClick={() => toggleCategory(cat)}
                  aria-pressed={categories.includes(cat)}
                  className={cn(
                    "h-7 cursor-pointer rounded-full px-3 text-[11px] font-medium capitalize transition-colors duration-300 ease-out-expo",
                    categories.includes(cat)
                      ? "bg-main-text text-app-bg"
                      : "glass-chip text-muted-text hover:text-main-text"
                  )}
                >
                  {cat}
                </button>
              ))}
            </div>
          </div>
        </div>

        <div className="flex gap-2 px-5 pb-5 sm:px-6 sm:pb-6">
          <button
            type="button"
            onClick={onClose}
            className="glass-chip h-10 flex-1 rounded-full text-[12px] font-medium text-muted-text transition-colors duration-300 ease-out-expo hover:text-main-text cursor-pointer"
          >
            Cancel
          </button>
          <button
            type="button"
            onClick={handleSave}
            disabled={isSaving}
            className="flex h-10 flex-[2] cursor-pointer items-center justify-center gap-2 rounded-full bg-primary text-[12px] font-medium text-primary-foreground transition-opacity duration-300 ease-out-expo hover:opacity-90 disabled:opacity-50"
          >
            {isSaving ? <Spinner size={13} weight="bold" className="animate-spin" /> : <FloppyDisk size={13} weight="light" />}
            {isSmart ? "Create Smart Folder" : "Create Folder"}
          </button>
        </div>
      </div>
    </div>,
    document.body
  );
}
