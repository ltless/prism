"use client";

import { useEffect, useRef, useState } from "react";
import { Check, X } from "@phosphor-icons/react";
import { useFocusTrap } from "@/shared/hooks/useFocusTrap";
import type { PersonSummary } from "../../types";
import { renamePersonAction } from "../../services/peopleActions";

export function PersonRenameModal({
  person,
  onClose,
  onSaved,
}: {
  person: PersonSummary;
  onClose: () => void;
  onSaved: (name: string) => void;
}) {
  const [name, setName] = useState(person.name);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const dialogRef = useRef<HTMLDivElement>(null);
  useFocusTrap(dialogRef, true);
  const trimmed = name.trim();
  const unchanged = trimmed === person.name.trim();

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !saving) onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose, saving]);

  const handleSubmit = async (e: React.FormEvent) => {
    e.preventDefault();
    if (saving || unchanged) return;
    setSaving(true);
    setError(null);
    const res = await renamePersonAction(person.id, trimmed);
    setSaving(false);
    if (!res.success) {
      setError(res.error);
      return;
    }
    onSaved(trimmed);
    onClose();
  };

  return (
    <div
      ref={dialogRef}
      role="dialog"
      aria-modal="true"
      aria-labelledby="person-rename-title"
      className="fixed inset-0 z-modal flex items-center justify-center p-4"
    >
      <div className="glass-overlay absolute inset-0" onClick={onClose} />
      <div className="glass-strong relative z-10 flex w-full max-w-md flex-col overflow-hidden rounded-[2rem] p-5 sm:p-6">
        <div className="mb-5 flex items-center justify-between gap-3 border-b border-main-border/50 pb-4">
          <h3 id="person-rename-title" className="text-[13px] font-medium tracking-[-0.01em] text-main-text">
            Rename person
          </h3>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close"
            className="flex h-8 w-8 cursor-pointer items-center justify-center rounded-full text-muted-text transition-colors hover:bg-main-text/[0.06] hover:text-main-text"
          >
            <X size={14} weight="light" />
          </button>
        </div>
        <form onSubmit={handleSubmit} className="space-y-5">
          <div className="space-y-2">
            <label
              htmlFor="person-rename-input"
              className="block px-1 text-[11px] font-medium uppercase tracking-[0.14em] text-muted-text"
            >
              Person name
            </label>
            <input
              id="person-rename-input"
              type="text"
              value={name}
              maxLength={80}
              autoFocus
              placeholder="Enter a name"
              onChange={(e) => setName(e.target.value)}
              className="glass-input h-11 w-full rounded-full px-4 text-[13px] font-medium text-main-text outline-none transition-shadow focus:ring-2 focus:ring-primary/40"
            />
            <p className="px-1 text-[11px] text-muted-text/70">Leave empty to keep this person unnamed.</p>
          </div>
          {error && (
            <p role="alert" className="text-[12px] text-main-text">
              {error}
            </p>
          )}
          <div className="flex gap-2">
            <button
              type="button"
              onClick={onClose}
              disabled={saving}
              className="glass-chip h-10 flex-1 cursor-pointer rounded-full text-[12px] font-medium text-main-text transition-colors hover:bg-main-text/[0.06] disabled:cursor-not-allowed disabled:opacity-50"
            >
              Cancel
            </button>
            <button
              type="submit"
              disabled={saving || unchanged}
              className="flex h-10 flex-1 cursor-pointer items-center justify-center gap-1.5 rounded-full bg-primary text-[12px] font-medium text-primary-foreground transition-opacity hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-50"
            >
              {saving ? (
                "Saving..."
              ) : (
                <>
                  <Check size={12} weight="fill" />
                  Save
                </>
              )}
            </button>
          </div>
        </form>
      </div>
    </div>
  );
}
