"use client";

import { useEffect, useState } from "react";
import Image from "next/image";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { AnimatePresence } from "motion/react";
import {
  ArrowsClockwise,
  ArrowLeft,
  Check,
  PencilSimple,
  Scissors,
  Trash,
  UserMinus,
  UsersThree,
  X,
} from "@phosphor-icons/react";
import { cn } from "@/core/utils/cn";
import { useConfirm } from "@/shared/hooks/useConfirm";
import { Lightbox } from "./Lightbox";
import { MEDIA_GRID_CLASS } from "./library/mediaGridLayout";
import {
  deletePersonAction,
  mergePeopleAction,
  reclusterPeopleAction,
  removePersonMediaAction,
  renamePersonAction,
  splitPersonMediaAction,
} from "../services/peopleActions";
import type { Folder, MediaItem, PersonDetail, PersonSummary } from "../types";

interface PeopleViewProps {
  people: PersonSummary[];
  detail: PersonDetail | null;
  personNotFound?: boolean;
  folders: Folder[];
}

function faceCropUrl(faceId: string): string {
  return `/api/v1/people/faces/${encodeURIComponent(faceId)}/crop`;
}

function personLabel(person: PersonSummary): string {
  return person.name.trim() || "Unnamed person";
}

function PersonAvatar({
  person,
  className,
  sizes,
  priority,
  decorative = false,
}: {
  person: PersonSummary;
  className?: string;
  sizes: string;
  priority?: boolean;
  decorative?: boolean;
}) {
  return (
    <div className={cn("relative overflow-hidden rounded-full bg-surface-bg/70", className)}>
      {person.coverFaceId ? (
        <Image
          src={faceCropUrl(person.coverFaceId)}
          alt={decorative ? "" : personLabel(person)}
          fill
          sizes={sizes}
          className="object-cover"
          unoptimized
          priority={priority}
        />
      ) : (
        <div className="flex h-full w-full items-center justify-center text-muted-text/50">
          <UsersThree size={28} weight="light" />
        </div>
      )}
    </div>
  );
}

function PeopleEmptyState() {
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

function PersonRenameModal({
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

function PersonMergeModal({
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

  return (
    <div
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
          will be removed.
        </p>

        <div role="radiogroup" aria-label="Choose person" className="custom-scroll -mx-1 mb-4 flex-1 space-y-1.5 overflow-y-auto px-1">
          {candidates.map((candidate) => {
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

export function PeopleView({ people, detail, personNotFound, folders }: PeopleViewProps) {
  const router = useRouter();
  const { confirm, ConfirmDialog } = useConfirm();
  const [selectedIdx, setSelectedIdx] = useState<number | null>(null);
  const [renameOpen, setRenameOpen] = useState(false);
  const [mergeOpen, setMergeOpen] = useState(false);
  const [displayName, setDisplayName] = useState(detail?.name ?? "");
  const [actionError, setActionError] = useState<string | null>(null);

  const handleRecluster = async () => {
    const ok = await confirm({
      title: "Recluster people?",
      message:
        "Rebuild groups from stored faces using the current matching rules. Manual splits and removals are kept, and names follow clusters by shared faces.",
      confirmLabel: "Recluster",
    });
    if (!ok) return;
    setActionError(null);
    const res = await reclusterPeopleAction();
    if (!res.success) {
      setActionError(res.error);
      return;
    }
    router.refresh();
  };

  if (!detail) {
    return (
      <main className="flex-1 flex flex-col min-w-0 overflow-hidden">
        <div className="custom-scroll flex-1 overflow-y-auto pb-mobile-nav pt-20 md:pb-0 md:pt-24">
          <div className="mb-6 flex flex-wrap items-end justify-between gap-4 px-4 md:px-10">
            <div className="space-y-1.5">
              <h1 className="text-[2rem] font-medium leading-none tracking-[-0.045em] text-main-text">People</h1>
              <p className="text-[12px] text-muted-text">
                Faces grouped automatically across your photo library.
              </p>
            </div>
            {!personNotFound && people.length > 0 && (
              <div className="flex items-center gap-2">
                <span className="glass-chip rounded-full px-3 py-1.5 text-[11px] font-medium tabular-nums text-muted-text">
                  {people.length} {people.length === 1 ? "person" : "people"}
                </span>
                <button
                  type="button"
                  onClick={handleRecluster}
                  className="glass-chip inline-flex h-8 cursor-pointer items-center gap-2 rounded-full px-3.5 text-[12px] font-medium text-main-text hover:bg-main-text/5"
                >
                  <ArrowsClockwise size={13} weight="light" />
                  Recluster
                </button>
              </div>
            )}
          </div>

          {actionError && (
            <p role="alert" className="mx-4 mb-4 text-[12px] text-main-text md:mx-10">
              {actionError}
            </p>
          )}

          {personNotFound ? (
            <div className="flex min-h-[45vh] items-center justify-center p-6">
              <div className="flex w-full max-w-md flex-col items-center gap-5 text-center">
                <div className="relative flex h-20 w-20 items-center justify-center">
                  <div className="glass-chip absolute inset-0 rounded-full" />
                  <UsersThree size={32} weight="light" className="relative text-main-text/50" />
                </div>
                <div className="space-y-2">
                  <p className="text-[15px] font-medium tracking-tight text-main-text">Person not found</p>
                  <p className="mx-auto max-w-[320px] text-[13px] leading-relaxed text-muted-text">
                    This person may have been merged, deleted, or only appears in locked vault media.
                  </p>
                </div>
                <Link
                  href="/dashboard/people"
                  className="glass-chip inline-flex h-9 items-center gap-2 rounded-full px-4 text-[12px] font-medium text-main-text hover:bg-main-text/5"
                >
                  <ArrowLeft size={13} weight="light" />
                  Back to people
                </Link>
              </div>
            </div>
          ) : people.length === 0 ? (
            <PeopleEmptyState />
          ) : (
            <div className="grid grid-cols-2 gap-4 px-4 pb-24 sm:grid-cols-3 lg:grid-cols-5 md:px-10 md:pb-32">
              {people.map((person, idx) => (
                <Link
                  key={person.id}
                  href={`/dashboard/people?person=${encodeURIComponent(person.id)}`}
                  className="glass-chip group cursor-pointer rounded-[1.75rem] p-3 text-left transition-colors hover:bg-main-text/[0.04]"
                >
                  <PersonAvatar
                    person={person}
                    className="aspect-square w-full"
                    sizes="(max-width: 640px) 45vw, (max-width: 1024px) 28vw, 16vw"
                    priority={idx < 5}
                  />
                  <div className="mt-3 space-y-0.5 px-1.5 pb-1">
                    <p className="truncate text-[13px] font-medium text-main-text">{personLabel(person)}</p>
                    <p className="text-[11px] text-muted-text/70 tabular-nums">
                      {person.photoCount} {person.photoCount === 1 ? "photo" : "photos"} &middot;{" "}
                      {person.faceCount} {person.faceCount === 1 ? "face" : "faces"}
                    </p>
                  </div>
                </Link>
              ))}
            </div>
          )}
        </div>
        {ConfirmDialog}
      </main>
    );
  }

  const current = detail;
  const items = current.items;
  const candidates = people.filter((p) => p.id !== current.id);
  const label = displayName.trim() || "Unnamed person";

  const handleSplit = async (item: MediaItem) => {
    const ok = await confirm({
      title: "Split into a new person?",
      message: `Move the faces in "${item.title}" out of ${label} into a new unnamed person. Manual splits stay separate on re-index.`,
      confirmLabel: "Split",
    });
    if (!ok) return;
    setActionError(null);
    const res = await splitPersonMediaAction(current.id, item.id);
    if (!res.success) {
      setActionError(res.error);
      return;
    }
    if (res.sourceDeleted) {
      router.push("/dashboard/people");
      router.refresh();
      return;
    }
    router.push(`/dashboard/people?person=${encodeURIComponent(res.personId)}`);
    router.refresh();
  };

  const handleRemove = async (item: MediaItem) => {
    const ok = await confirm({
      title: "Remove from person?",
      message: `Remove "${item.title}" from ${label}. Its faces stay hidden from People and are not grouped back automatically on re-index.`,
      confirmLabel: "Remove",
    });
    if (!ok) return;
    setActionError(null);
    const res = await removePersonMediaAction(current.id, item.id);
    if (!res.success) {
      setActionError(res.error);
      return;
    }
    if (res.sourceDeleted) {
      router.push("/dashboard/people");
      router.refresh();
      return;
    }
    router.refresh();
  };

  const handleDelete = async () => {
    const ok = await confirm({
      title: "Delete person?",
      message:
        "This removes the person grouping. Their photos stay in your library, and their faces can be grouped again on a future re-index.",
      confirmLabel: "Delete person",
    });
    if (!ok) return;
    setActionError(null);
    const res = await deletePersonAction(current.id);
    if (!res.success) {
      setActionError(res.error);
      return;
    }
    router.push("/dashboard/people");
    router.refresh();
  };

  return (
    <main className="flex-1 flex flex-col min-w-0 overflow-hidden">
      <div className="custom-scroll flex-1 overflow-y-auto pb-mobile-nav pt-20 md:pb-0 md:pt-24">
        <div className="mb-6 px-4 md:px-10">
          <Link
            href="/dashboard/people"
            className="glass-chip inline-flex h-9 items-center gap-2 rounded-full px-4 text-[12px] font-medium text-muted-text hover:text-main-text"
          >
            <ArrowLeft size={13} weight="light" />
            All people
          </Link>
        </div>

        <section className="glass mx-4 mb-8 flex flex-col gap-4 rounded-[1.75rem] p-4 md:mx-10 md:flex-row md:items-center md:gap-6 md:p-5">
          <PersonAvatar
            person={{ ...current, name: displayName }}
            className="mx-auto h-24 w-24 shrink-0 md:mx-0 md:h-28 md:w-28"
            sizes="112px"
            priority
          />
          <div className="min-w-0 flex-1 space-y-1.5 text-center md:text-left">
            <p className="text-[10px] font-medium uppercase tracking-[0.16em] text-muted-text/70">Person</p>
            <h1 className="truncate text-[1.6rem] font-medium leading-none tracking-[-0.04em] text-main-text">
              {label}
            </h1>
            <p className="text-[12px] text-muted-text tabular-nums">
              {current.photoCount} {current.photoCount === 1 ? "photo" : "photos"} &middot;{" "}
              {current.faceCount} {current.faceCount === 1 ? "face" : "faces"}
            </p>
          </div>
          <div className="flex flex-wrap items-center justify-center gap-2">
            <button
              type="button"
              onClick={() => setRenameOpen(true)}
              className="glass-chip inline-flex h-9 cursor-pointer items-center gap-2 rounded-full px-4 text-[12px] font-medium text-main-text hover:bg-main-text/5"
            >
              <PencilSimple size={13} weight="light" />
              Rename
            </button>
            <button
              type="button"
              onClick={() => setMergeOpen(true)}
              disabled={people.length < 2}
              className="glass-chip inline-flex h-9 cursor-pointer items-center gap-2 rounded-full px-4 text-[12px] font-medium text-main-text hover:bg-main-text/5 disabled:cursor-not-allowed disabled:opacity-40"
            >
              <UsersThree size={13} weight="light" />
              Merge
            </button>
            <button
              type="button"
              onClick={handleDelete}
              className="glass-chip inline-flex h-9 cursor-pointer items-center gap-2 rounded-full px-4 text-[12px] font-medium text-muted-text hover:bg-main-text/5 hover:text-main-text"
            >
              <Trash size={13} weight="light" />
              Delete
            </button>
          </div>
        </section>

        {actionError && (
          <p role="alert" className="mx-4 mb-4 text-[12px] text-main-text md:mx-10">
            {actionError}
          </p>
        )}

        {items.length === 0 ? (
          <div className="flex min-h-[30vh] items-center justify-center p-6">
            <div className="flex w-full max-w-md flex-col items-center gap-4 text-center">
              <p className="text-[15px] font-medium tracking-tight text-main-text">No photos to show</p>
              <p className="mx-auto max-w-[320px] text-[13px] leading-relaxed text-muted-text">
                Photos featuring this person will appear here once they are visible in the library.
              </p>
            </div>
          </div>
        ) : (
          <div className="px-4 pb-24 md:px-10 md:pb-32">
            <div className={MEDIA_GRID_CLASS}>
              {items.map((item, idx) => (
                <div
                  key={item.id}
                  className="glass-chip group relative rounded-[1.75rem] p-1.5 transition-colors hover:bg-main-text/[0.04]"
                >
                  <button
                    type="button"
                    aria-label={`Open ${item.title}`}
                    onClick={() => setSelectedIdx(idx)}
                    className="block w-full cursor-pointer text-left"
                  >
                    <div className="relative aspect-[4/5] overflow-hidden rounded-[calc(1.75rem-0.375rem)] bg-surface-bg/70">
                      <Image
                        src={`/api/v1/media/files/${item.filePath}?thumb=1`}
                        alt={item.title}
                        fill
                        sizes="(max-width: 768px) 50vw, (max-width: 1024px) 33vw, 20vw"
                        className="object-cover transition-transform duration-500 ease-[cubic-bezier(0.32,0.72,0,1)] group-hover:scale-[1.02]"
                        unoptimized
                        priority={idx < 5}
                      />
                    </div>
                    <div className="space-y-0.5 px-1.5 pb-1 pt-2.5">
                      <p className="truncate text-[12px] font-medium text-main-text">{item.title}</p>
                    </div>
                  </button>
                  <div className="absolute right-3 top-3 flex gap-1 opacity-100 transition-opacity focus-within:opacity-100 md:opacity-0 md:group-hover:opacity-100">
                    <button
                      type="button"
                      aria-label={`Split ${item.title} from ${label}`}
                      title="Move this photo's faces to a new person"
                      onClick={() => handleSplit(item)}
                      className="glass-chip flex h-7 w-7 cursor-pointer items-center justify-center rounded-full text-main-text hover:bg-main-text/10"
                    >
                      <Scissors size={13} weight="light" />
                    </button>
                    <button
                      type="button"
                      aria-label={`Remove ${item.title} from ${label}`}
                      title="Remove this photo from this person"
                      onClick={() => handleRemove(item)}
                      className="glass-chip flex h-7 w-7 cursor-pointer items-center justify-center rounded-full text-main-text hover:bg-main-text/10"
                    >
                      <UserMinus size={13} weight="light" />
                    </button>
                  </div>
                </div>
              ))}
            </div>
          </div>
        )}
      </div>

      <AnimatePresence>
        {selectedIdx !== null && items[selectedIdx] ? (
          <Lightbox
            item={items[selectedIdx]}
            onClose={() => setSelectedIdx(null)}
            onNext={selectedIdx < items.length - 1 ? () => setSelectedIdx(selectedIdx + 1) : undefined}
            onPrev={selectedIdx > 0 ? () => setSelectedIdx(selectedIdx - 1) : undefined}
            currentIndex={selectedIdx}
            totalItems={items.length}
            folders={folders}
          />
        ) : null}
      </AnimatePresence>

      {renameOpen && (
        <PersonRenameModal
          person={{ ...current, name: displayName }}
          onClose={() => setRenameOpen(false)}
          onSaved={setDisplayName}
        />
      )}
      {mergeOpen && (
        <PersonMergeModal
          person={{ ...current, name: displayName }}
          candidates={candidates}
          onClose={() => setMergeOpen(false)}
          onMerged={(targetId) => {
            router.push(`/dashboard/people?person=${encodeURIComponent(targetId)}`);
            router.refresh();
          }}
        />
      )}
      {ConfirmDialog}
    </main>
  );
}
