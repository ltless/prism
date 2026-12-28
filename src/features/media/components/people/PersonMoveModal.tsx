"use client";

import { useEffect, useRef, useState } from "react";
import { Check, Spinner, X } from "@phosphor-icons/react";
import { cn } from "@/core/utils/cn";
import { useFocusTrap } from "@/shared/hooks/useFocusTrap";
import type { MediaItem, PersonSummary } from "../../types";
import { movePersonMediaAction } from "../../services/peopleActions";
import { PersonAvatar } from "./PersonAvatar";
import { personLabel } from "./personLabel";

export function PersonMoveModal({
  person,
  item,
  candidates,
  totalPeople,
  hasMore = false,
  loadingMore = false,
  onLoadMore,
  onClose,
  onMoved,
}: {
  person: PersonSummary;
  item: MediaItem;
  candidates: PersonSummary[];
  totalPeople?: number;
  hasMore?: boolean;
  loadingMore?: boolean;
  onLoadMore?: () => void;
  onClose: () => void;
  onMoved: (targetId: string, sourceDeleted: boolean) => void;
}) {
  const [targetId, setTargetId] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const dialogRef = useRef<HTMLDivElement>(null);
  useFocusTrap(dialogRef, true);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !saving) onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose, saving]);

  const handleMove = async () => {
    if (!targetId || saving) return;
    setSaving(true);
    setError(null);
    const res = await movePersonMediaAction(person.id, item.id, targetId);
    setSaving(false);
    if (!res.success) {
      setError(res.error);
      return;
    }
    onClose();
    onMoved(res.targetId, res.sourceDeleted);
  };

  return (
    <div
      ref={dialogRef}
      role="dialog"
      aria-modal="true"
      aria-labelledby="person-move-title"
      className="fixed inset-0 z-modal flex items-center justify-center p-4"
    >
      <div className="glass-overlay absolute inset-0" onClick={onClose} />
      <div className="glass-strong relative z-10 flex max-h-[85vh] w-full max-w-md flex-col overflow-hidden rounded-[2rem] p-5 sm:p-6">
        <div className="mb-4 flex items-center justify-between gap-3 border-b border-main-border/50 pb-4">
          <h3 id="person-move-title" className="text-[13px] font-medium tracking-[-0.01em] text-main-text">
            Move photo to another person
          </h3>
          <button
            type="button"
            onClick={onClose}
            aria-label="Close"
            className="flex h-8 w-8 shrink-0 cursor-pointer items-center justify-center rounded-full text-muted-text transition-colors hover:bg-main-text/[0.06] hover:text-main-text"
          >
            <X size={14} weight="light" />
          </button>
        </div>
        <p className="mb-4 text-[12px] leading-relaxed text-muted-text">
          Move the faces in &ldquo;{item.title}&rdquo; from {personLabel(person)} to another person.
        </p>

        <div role="radiogroup" aria-label="Choose person" className="custom-scroll -mx-1 mb-4 flex-1 space-y-1.5 overflow-y-auto px-1">
          {candidates.filter((candidate) => candidate.id !== person.id).map((candidate) => {
            const selected = targetId === candidate.id;
            return (
              <label
                key={candidate.id}
                className={cn(
                  "flex cursor-pointer items-center gap-3 rounded-full p-1.5 pr-4 transition-colors",
                  selected ? "bg-main-text/[0.08]" : "hover:bg-main-text/[0.04]",
                )}
              >
                <input
                  type="radio"
                  name="move-target"
                  value={candidate.id}
                  checked={selected}
                  onChange={() => setTargetId(candidate.id)}
                  className="sr-only"
                />
                <PersonAvatar
                  person={candidate}
                  className="h-10 w-10 shrink-0"
                  sizes="40px"
                  decorative
                />
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-[12px] font-medium text-main-text">
                    {personLabel(candidate)}
                  </span>
                  <span className="block text-[11px] text-muted-text/70 tabular-nums">
                    {candidate.photoCount} {candidate.photoCount === 1 ? "photo" : "photos"}
                  </span>
                </span>
                <span
                  className={cn(
                    "flex h-4 w-4 shrink-0 items-center justify-center rounded-full border transition-colors",
                    selected
                      ? "border-main-text bg-main-text text-app-bg"
                      : "border-main-border text-transparent",
                  )}
                >
                  <Check size={10} weight="bold" />
                </span>
              </label>
            );
          })}
          {hasMore && onLoadMore && (
            <div className="flex justify-center pt-2">
              <button
                type="button"
                onClick={onLoadMore}
                disabled={loadingMore}
                className="glass-chip inline-flex h-8 cursor-pointer items-center gap-2 rounded-full px-3.5 text-[12px] font-medium text-main-text hover:bg-main-text/5 disabled:cursor-not-allowed disabled:opacity-50"
              >
                {loadingMore ? (
                  <>
                    <Spinner size={12} className="animate-spin" />
                    Loading...
                  </>
                ) : (
                  `Load more people${totalPeople ? ` (${Math.max(0, totalPeople - 1 - candidates.length)})` : ""}`
                )}
              </button>
            </div>
          )}
        </div>

        {error && (
          <p role="alert" className="mb-3 text-[12px] text-main-text">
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
            type="button"
            onClick={handleMove}
            disabled={!targetId || saving}
            className="flex h-10 flex-1 cursor-pointer items-center justify-center gap-1.5 rounded-full bg-primary text-[12px] font-medium text-primary-foreground transition-opacity hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-50"
          >
            {saving ? "Moving..." : "Move"}
          </button>
        </div>
      </div>
    </div>
  );
}
