"use client";

import { useEffect, useRef, useState } from "react";
import { Check, Spinner, X } from "@phosphor-icons/react";
import { cn } from "@/core/utils/cn";
import { useFocusTrap } from "@/shared/hooks/useFocusTrap";
import type { PersonMergeCandidate, PersonSummary } from "../../types";
import { fetchMergeCandidatesAction, mergePeopleAction } from "../../services/peopleActions";
import { PersonAvatar } from "./PersonAvatar";
import { personLabel } from "./personLabel";

function similarityLabel(similarity: number, clusterMatch?: boolean): string {
  const pct = Math.round(Math.max(0, Math.min(1, similarity)) * 100);
  return clusterMatch ? `${pct}% · likely match` : `${pct}% similar`;
}

export function PersonMergeModal({
  person,
  candidates,
  onClose,
  onMerged,
}: {
  person: PersonSummary;
  candidates: PersonSummary[];
  onClose: () => void;
  onMerged: (targetId: string) => void;
}) {
  const [targetId, setTargetId] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [ranked, setRanked] = useState<PersonMergeCandidate[] | null>(null);
  const [loadingRanked, setLoadingRanked] = useState(true);
  const dialogRef = useRef<HTMLDivElement>(null);
  useFocusTrap(dialogRef, true);

  useEffect(() => {
    let cancelled = false;
    fetchMergeCandidatesAction(person.id).then((res) => {
      if (cancelled) return;
      if (res.success) setRanked(res.items);
      setLoadingRanked(false);
    });
    return () => {
      cancelled = true;
    };
  }, [person.id]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && !saving) onClose();
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [onClose, saving]);

  const handleMerge = async () => {
    if (!targetId || saving) return;
    setSaving(true);
    setError(null);
    const res = await mergePeopleAction(person.id, targetId);
    setSaving(false);
    if (!res.success) {
      setError(res.error);
      return;
    }
    onClose();
    onMerged(targetId);
  };

  // Ranked candidates come from the backend across the whole library, not just
  // the first page of people loaded in the list. Keep page candidates as a
  // fallback for people the ranker could not score (e.g. missing centroid).
  const rankedIds = new Set((ranked ?? []).map((c) => c.id));
  const ordered: (PersonSummary & { similarity?: number; clusterMatch?: boolean })[] = ranked
    ? [
        ...ranked
          .filter((c) => c.id !== person.id)
          .sort((a, b) => b.similarity - a.similarity),
        ...candidates.filter((c) => c.id !== person.id && !rankedIds.has(c.id)),
      ]
    : candidates.filter((c) => c.id !== person.id);

  return (
    <div
      ref={dialogRef}
      role="dialog"
      aria-modal="true"
      aria-labelledby="person-merge-title"
      className="fixed inset-0 z-modal flex items-center justify-center p-4"
    >
      <div className="glass-overlay absolute inset-0" onClick={onClose} />
      <div className="glass-strong relative z-10 flex max-h-[85vh] w-full max-w-md flex-col overflow-hidden rounded-[2rem] p-5 sm:p-6">
        <div className="mb-4 flex items-center justify-between gap-3 border-b border-main-border/50 pb-4">
          <h3 id="person-merge-title" className="text-[13px] font-medium tracking-[-0.01em] text-main-text">
            Merge person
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
          Move the photos and faces from {personLabel(person)} into another person. The current person
          will be removed. Most similar people are listed first.
        </p>

        <div role="radiogroup" aria-label="Choose person" className="custom-scroll -mx-1 mb-4 flex-1 space-y-1.5 overflow-y-auto px-1">
          {loadingRanked && ordered.length === 0 && (
            <p className="flex items-center gap-2 px-2 py-3 text-[12px] text-muted-text">
              <Spinner size={13} className="animate-spin" />
              Ranking candidates...
            </p>
          )}
          {ordered.map((candidate) => {
            const selected = targetId === candidate.id;
            const hasSimilarity = typeof candidate.similarity === "number";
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
                  name="merge-target"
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
                    {hasSimilarity && (
                      <>
                        {" · "}
                        <span className={candidate.clusterMatch ? "text-main-text" : undefined}>
                          {similarityLabel(candidate.similarity as number, candidate.clusterMatch)}
                        </span>
                      </>
                    )}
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
            onClick={handleMerge}
            disabled={!targetId || saving}
            className="flex h-10 flex-1 cursor-pointer items-center justify-center gap-1.5 rounded-full bg-primary text-[12px] font-medium text-primary-foreground transition-opacity hover:opacity-90 disabled:cursor-not-allowed disabled:opacity-50"
          >
            {saving ? "Merging..." : "Merge"}
          </button>
        </div>
      </div>
    </div>
  );
}
