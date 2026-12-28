"use client";

import { useState } from "react";
import Image from "next/image";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { AnimatePresence } from "motion/react";
import {
  ArrowsClockwise,
  ArrowLeft,
  PencilSimple,
  Scissors,
  Spinner,
  Trash,
  UserMinus,
  UserSwitch,
  UsersThree,
} from "@phosphor-icons/react";
import { useConfirm } from "@/shared/hooks/useConfirm";
import { Lightbox } from "./Lightbox";
import { MEDIA_GRID_CLASS } from "./library/mediaGridLayout";
import {
  deletePersonAction,
  fetchPeoplePageAction,
  fetchPersonMediaPageAction,
  reclusterPeopleAction,
  removePersonMediaAction,
  splitPersonMediaAction,
} from "../services/peopleActions";
import type { Folder, MediaItem, PersonDetail, PersonSummary } from "../types";
import { thumbUrl } from "../utils/mediaUrls";
import { PeopleEmptyState } from "./people/PeopleEmptyState";
import { PersonAvatar } from "./people/PersonAvatar";
import { PersonMergeModal } from "./people/PersonMergeModal";
import { PersonMoveModal } from "./people/PersonMoveModal";
import { PersonRenameModal } from "./people/PersonRenameModal";
import { personLabel } from "./people/personLabel";

interface PeopleViewProps {
  people: PersonSummary[];
  peopleTotal?: number;
  peopleHasMore?: boolean;
  detail: PersonDetail | null;
  personNotFound?: boolean;
  folders: Folder[];
}

export function PeopleView({
  people,
  peopleTotal,
  peopleHasMore,
  detail,
  personNotFound,
  folders,
}: PeopleViewProps) {
  const router = useRouter();
  const { confirm, ConfirmDialog } = useConfirm();
  const [selectedIdx, setSelectedIdx] = useState<number | null>(null);
  const [renameOpen, setRenameOpen] = useState(false);
  const [mergeOpen, setMergeOpen] = useState(false);
  const [moveItem, setMoveItem] = useState<MediaItem | null>(null);
  const [displayName, setDisplayName] = useState(detail?.name ?? "");
  const [actionError, setActionError] = useState<string | null>(null);
  const [peopleList, setPeopleList] = useState(people);
  const [peopleCount, setPeopleCount] = useState(peopleTotal ?? people.length);
  const [listHasMore, setListHasMore] = useState(peopleHasMore ?? false);
  const [peoplePage, setPeoplePage] = useState(1);
  const [loadingPeople, setLoadingPeople] = useState(false);
  const [prevPeople, setPrevPeople] = useState(people);
  const [mediaItems, setMediaItems] = useState<MediaItem[]>(detail?.items ?? []);
  const [mediaPage, setMediaPage] = useState(detail?.page ?? 1);
  const [mediaHasMore, setMediaHasMore] = useState(detail?.hasMore ?? false);
  const [loadingMedia, setLoadingMedia] = useState(false);
  const [prevDetail, setPrevDetail] = useState(detail);

  if (people !== prevPeople) {
    setPrevPeople(people);
    setPeopleList(people);
    setPeopleCount(peopleTotal ?? people.length);
    setListHasMore(peopleHasMore ?? false);
    setPeoplePage(1);
  }
  if (detail !== prevDetail) {
    setPrevDetail(detail);
    setMediaItems(detail?.items ?? []);
    setMediaPage(detail?.page ?? 1);
    setMediaHasMore(detail?.hasMore ?? false);
  }

  const handleLoadMorePeople = async () => {
    if (loadingPeople || !listHasMore) return;
    setLoadingPeople(true);
    setActionError(null);
    const res = await fetchPeoplePageAction(peoplePage + 1);
    setLoadingPeople(false);
    if (!res.success) {
      setActionError(res.error);
      return;
    }
    setPeopleList((prev) => {
      const seen = new Set(prev.map((p) => p.id));
      return [...prev, ...res.items.filter((p) => !seen.has(p.id))];
    });
    setPeopleCount(res.total);
    setListHasMore(res.hasMore);
    setPeoplePage((p) => p + 1);
  };

  const handleLoadMoreMedia = async () => {
    if (!detail || loadingMedia || !mediaHasMore) return;
    setLoadingMedia(true);
    setActionError(null);
    const res = await fetchPersonMediaPageAction(detail.id, mediaPage + 1);
    setLoadingMedia(false);
    if (!res.success) {
      setActionError(res.error);
      return;
    }
    setMediaItems((prev) => {
      const seen = new Set(prev.map((item) => item.id));
      return [...prev, ...res.items.filter((item) => !seen.has(item.id))];
    });
    setMediaHasMore(res.hasMore);
    setMediaPage((p) => p + 1);
  };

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
            {!personNotFound && peopleList.length > 0 && (
              <div className="flex items-center gap-2">
                <span className="glass-chip rounded-full px-3 py-1.5 text-[11px] font-medium tabular-nums text-muted-text">
                  {peopleCount} {peopleCount === 1 ? "person" : "people"}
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
          ) : peopleList.length === 0 ? (
            <PeopleEmptyState />
          ) : (
            <div className="px-4 pb-24 md:px-10 md:pb-32">
              <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 lg:grid-cols-5">
                {peopleList.map((person, idx) => (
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
              {listHasMore && (
                <div className="mt-8 flex justify-center">
                  <button
                    type="button"
                    onClick={handleLoadMorePeople}
                    disabled={loadingPeople}
                    className="glass-chip inline-flex h-9 cursor-pointer items-center gap-2 rounded-full px-4 text-[12px] font-medium text-main-text hover:bg-main-text/5 disabled:cursor-not-allowed disabled:opacity-50"
                  >
                    {loadingPeople ? (
                      <>
                        <Spinner size={13} className="animate-spin" />
                        Loading...
                      </>
                    ) : (
                      `Load more people (${peopleCount - peopleList.length})`
                    )}
                  </button>
                </div>
              )}
            </div>
          )}
        </div>
        {ConfirmDialog}
      </main>
    );
  }

  const current = detail;
  const items = mediaItems;
  const candidates = peopleList.filter((p) => p.id !== current.id);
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

  const handleMoved = (targetId: string, sourceDeleted: boolean) => {
    setMoveItem(null);
    setActionError(null);
    if (sourceDeleted) {
      router.push("/dashboard/people");
      router.refresh();
      return;
    }
    router.push(`/dashboard/people?person=${encodeURIComponent(targetId)}`);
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
              disabled={peopleCount < 2}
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
                        src={thumbUrl(item.filePath)}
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
                      aria-label={`Move ${item.title} to another person`}
                      title="Move this photo to another person"
                      disabled={peopleCount < 2}
                      onClick={() => setMoveItem(item)}
                      className="glass-chip flex h-7 w-7 cursor-pointer items-center justify-center rounded-full text-main-text hover:bg-main-text/10 disabled:cursor-not-allowed disabled:opacity-40"
                    >
                      <UserSwitch size={13} weight="light" />
                    </button>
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
            {mediaHasMore && (
              <div className="mt-8 flex justify-center">
                <button
                  type="button"
                  onClick={handleLoadMoreMedia}
                  disabled={loadingMedia}
                  className="glass-chip inline-flex h-9 cursor-pointer items-center gap-2 rounded-full px-4 text-[12px] font-medium text-main-text hover:bg-main-text/5 disabled:cursor-not-allowed disabled:opacity-50"
                >
                  {loadingMedia ? (
                    <>
                      <Spinner size={13} className="animate-spin" />
                      Loading...
                    </>
                  ) : (
                    `Load more photos (${current.total - items.length})`
                  )}
                </button>
              </div>
            )}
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
      {moveItem && (
        <PersonMoveModal
          person={{ ...current, name: displayName }}
          item={moveItem}
          candidates={candidates}
          totalPeople={peopleCount}
          hasMore={listHasMore}
          loadingMore={loadingPeople}
          onLoadMore={handleLoadMorePeople}
          onClose={() => setMoveItem(null)}
          onMoved={handleMoved}
        />
      )}
      {ConfirmDialog}
    </main>
  );
}
