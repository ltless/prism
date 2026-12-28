"use client";

import { useMemo, useEffect, useRef, useCallback, useState } from "react";
import { useSearchParams, useRouter, usePathname } from "next/navigation";
import { Spinner } from "@phosphor-icons/react";
import { AnimatePresence } from "motion/react";
import { Lightbox } from "./Lightbox";
import { UploadZone } from "./UploadZone";
import { MediaItem, Folder as FolderType } from "../types";
import { LibraryHeader } from "./library/LibraryHeader";
import { EmptyLibrary } from "./library/EmptyLibrary";
import { MediaGrid } from "./library/MediaGrid";
import { TimelineGrid, type TimelineGridHandle } from "./library/TimelineGrid";
import { TimelineNav } from "./library/TimelineNav";
import { LibrarySearchView, useClearSearch } from "./library/LibrarySearchView";
import { SelectionBox } from "./library/SelectionBox";
import { BulkActionBar } from "./library/BulkActionBar";
import { useMediaSearch } from "../hooks/useMediaSearch";
import { useMediaSelection } from "../hooks/useMediaSelection";
import { useMediaLibraryState } from "../hooks/useMediaLibraryState";
import { downloadBatchAsZip } from "../utils/zipHelper";
import { hasTimelineMonth } from "../utils/timeline";
import { normalizeMediaSort } from "../utils/sort";
import type { MediaSort } from "../types";

interface MediaLibraryProps {
  initialItems: MediaItem[];
  folders: FolderType[];
  total: number;
  initialCursor?: string;
  initialFolderId: string | null;
  initialFavorite: boolean;
  initialSmartFilter: { categories: string[]; minScore: number } | null;
  /** Overrides the "Library" fallback — the vault reuses this component. */
  title?: string;
  /** The vault lists a different scope, so the timeline layout is disabled there. */
  enableTimelineLayout?: boolean;
}

const EMPTY_FOLDERS: FolderType[] = [];
const EMPTY_IDS: Set<string> = new Set();

interface LibraryPaneProps {
  q: string | null;
  searchMode: "name" | "describe";
  searchLoading: boolean;
  searchQuery: string | null;
  items: MediaItem[];
  folders: FolderType[];
  selectedIds: Set<string>;
  clipboardIds: Set<string>;
  isCut: boolean;
  timelineLayout: boolean;
  hasMore: boolean;
  loadingMore: boolean;
  timelineBuckets: React.ComponentProps<typeof TimelineNav>["buckets"];
  activeTimeline: { year: number | null; month: number | null };
  jumpTarget: React.ComponentProps<typeof TimelineGrid>["jumpTarget"];
  jumpLoadingKey: string | null;
  selectedId: string | null;
  hasFolder: boolean;
  sentinelRef: React.RefObject<HTMLDivElement | null>;
  scrollRef: React.RefObject<HTMLDivElement | null>;
  timelineGridRef: React.RefObject<TimelineGridHandle | null>;
  timelineNavRef: React.RefObject<HTMLDivElement | null>;
  onItemSelect: (id: string, isShift: boolean, isCtrl: boolean) => void;
  onItemClick: (item: MediaItem, e: React.MouseEvent) => void;
  onDelete: (id: string) => void;
  onClearSearch: () => void;
  onJump: (year: number, month: number) => void;
  onActiveGroupChange: (year: number | null, month: number | null) => void;
  onJumpHandled: () => void;
  onCloseLightbox: () => void;
  onNextItem: (id: string) => void;
  onPrevItem: (id: string) => void;
}

function SearchPane({
  q, searchMode, searchLoading, searchQuery, items, folders, selectedIds, clipboardIds, isCut,
  scrollRef, onItemSelect, onDelete, onItemClick, onClearSearch,
}: LibraryPaneProps) {
  if (!q) return null;
  return (
    <LibrarySearchView
      q={q}
      mode={searchMode}
      searchLoading={searchLoading}
      searchQuery={searchQuery ?? ""}
      items={items}
      grid={{
        selectedIds,
        clipboardIds,
        isCut,
        folders,
        onItemSelect,
        onDelete,
        scrollRef,
        onItemClick,
      }}
      onClear={onClearSearch}
    />
  );
}

function LibraryBody(props: LibraryPaneProps) {
  const {
    q, items, folders, selectedIds, clipboardIds, isCut, timelineLayout, hasMore, loadingMore,
    timelineBuckets, activeTimeline, jumpTarget, jumpLoadingKey, selectedId, hasFolder,
    sentinelRef, scrollRef, timelineGridRef, timelineNavRef,
    onItemSelect, onItemClick, onDelete, onJump, onActiveGroupChange, onJumpHandled,
  } = props;

  if (q) return <SearchPane {...props} />;
  if (items.length === 0) return <EmptyLibrary isFolder={hasFolder} />;

  return (
    <>
      {timelineLayout && (
        <TimelineNav
          navRef={timelineNavRef}
          buckets={timelineBuckets}
          activeYear={activeTimeline.year}
          activeMonth={activeTimeline.month}
          loadingKey={jumpLoadingKey}
          onJump={onJump}
        />
      )}
      {timelineLayout ? (
        <TimelineGrid
          ref={timelineGridRef}
          items={items}
          selectedIds={selectedIds}
          clipboardIds={clipboardIds}
          isCut={isCut}
          folders={folders}
          onItemSelect={onItemSelect}
          onDelete={onDelete}
          scrollRef={scrollRef}
          navRef={timelineNavRef}
          onItemClick={onItemClick}
          onActiveGroupChange={onActiveGroupChange}
          jumpTarget={jumpTarget}
          onJumpHandled={onJumpHandled}
        />
      ) : (
        <MediaGrid
          items={items}
          selectedIds={selectedIds}
          clipboardIds={clipboardIds}
          isCut={isCut}
          folders={folders}
          onItemSelect={onItemSelect}
          onDelete={onDelete}
          scrollRef={scrollRef}
          onItemClick={onItemClick}
        />
      )}
      {hasMore && (
        <div ref={sentinelRef} className="flex justify-center py-16">
          {loadingMore && <Spinner size={18} weight="light" className="animate-spin text-muted-text" />}
        </div>
      )}
      <LightboxSlot
        items={items}
        selectedId={selectedId}
        folders={folders}
        onClose={props.onCloseLightbox}
        onNext={props.onNextItem}
        onPrev={props.onPrevItem}
      />
    </>
  );
}

function LightboxSlot({
  items, selectedId, folders, onClose, onNext, onPrev,
}: {
  items: MediaItem[];
  selectedId: string | null;
  folders: FolderType[];
  onClose: () => void;
  onNext: (id: string) => void;
  onPrev: (id: string) => void;
}) {
  const idx = selectedId !== null ? items.findIndex(i => i.id === selectedId) : -1;
  if (idx === -1) return null;
  return (
    <AnimatePresence>
      <Lightbox
        item={items[idx]}
        onClose={onClose}
        onNext={idx < items.length - 1 ? () => onNext(items[idx + 1].id) : undefined}
        onPrev={idx > 0 ? () => onPrev(items[idx - 1].id) : undefined}
        currentIndex={idx}
        totalItems={items.length}
        folders={folders}
      />
    </AnimatePresence>
  );
}

function parseLibraryScope(searchParams: URLSearchParams, enableTimelineLayout: boolean) {
  const view = searchParams.get('v');
  const q = searchParams.get('q');
  const timelineView = view === "timeline";
  const activeFolderId = timelineView ? null : searchParams.get('f');
  const rawSort = searchParams.get('sort');
  const sort: MediaSort = rawSort
    ? normalizeMediaSort(rawSort)
    : enableTimelineLayout
      ? "timeline"
      : "newest";
  // Timeline grouping is the default presentation for Library; vault opts out.
  // Any explicit sort order other than timeline renders a flat server-sorted grid.
  const timelineLayout = enableTimelineLayout && !q && sort === "timeline";
  // Root Library spans every folder; folder/favorite views keep their scope,
  // matching the backend's folder_id behavior.
  const allFolders = timelineView || (enableTimelineLayout && !activeFolderId && !view);
  const isLibraryMode = view === null || view === "timeline" || view === "recent" || view === "favorite";
  return {
    view,
    q,
    filterType: searchParams.get('type'),
    filterFrom: searchParams.get('from'),
    filterTo: searchParams.get('to'),
    filterDateField: searchParams.get('date_field') === 'uploaded' ? 'uploaded' as const : 'captured' as const,
    searchMode: searchParams.get('mode') === 'name' ? 'name' as const : 'describe' as const,
    activeFolderId,
    sort,
    timelineLayout,
    allFolders,
    showModeTabs: enableTimelineLayout && !q && !activeFolderId && isLibraryMode,
  };
}

function resolveLibraryTitle(
  view: string | null,
  activeFolder: FolderType | undefined,
  fallbackTitle: string | undefined,
): string {
  if (view === "favorite") return "Favorites";
  if (view === "places") return "Places";
  if (activeFolder) return activeFolder.name;
  return fallbackTitle ?? "Library";
}

export default function MediaLibrary({ initialItems, folders = EMPTY_FOLDERS, total, initialCursor, initialFolderId, initialFavorite, initialSmartFilter, title, enableTimelineLayout = true }: MediaLibraryProps) {
  const clearSearch = useClearSearch();
  const searchParams = useSearchParams();
  const router = useRouter();
  const pathname = usePathname();
  const {
    view, q, filterType, filterFrom, filterTo, filterDateField, searchMode,
    activeFolderId, sort, timelineLayout, allFolders, showModeTabs,
  } = parseLibraryScope(searchParams, enableTimelineLayout);

  const scrollContainerRef = useRef<HTMLDivElement>(null);
  const sentinelRef = useRef<HTMLDivElement>(null);
  const timelineGridRef = useRef<TimelineGridHandle>(null);
  const timelineNavRef = useRef<HTMLDivElement>(null);
  const [activeTimeline, setActiveTimeline] = useState<{ year: number | null; month: number | null }>({ year: null, month: null });

  const {
    hasMore, loadingMore, displayedItems, timelineBuckets, jumpTarget, jumpLoadingKey,
    handleJumpHandled, handleTimelineJump, loadMore, removeItem,
  } = useMediaLibraryState({
    initialItems, total, initialCursor, initialFolderId, initialFavorite, initialSmartFilter,
    allFolders, timelineLayout, sort, q, view,
  });

  useEffect(() => {
    const el = sentinelRef.current;
    if (!el || !hasMore) return;
    const io = new IntersectionObserver(entries => {
      if (entries.some(e => e.isIntersecting)) loadMore();
    }, { root: scrollContainerRef.current, rootMargin: "600px" });
    io.observe(el);
    return () => io.disconnect();
  }, [loadMore, hasMore]);

  const { searchResults, searchLoading, searchQuery } = useMediaSearch(q, activeFolderId, {
    mimeType: filterType,
    dateFrom: filterFrom,
    dateTo: filterTo,
    dateField: filterDateField,
    mode: searchMode,
  });

  const libraryTitle = resolveLibraryTitle(view, folders.find(f => f.id === activeFolderId), title);

  const items = useMemo(
    () => (q ? (searchResults ?? []) : displayedItems),
    [q, searchResults, displayedItems],
  );

  const pushParams = useCallback((p: URLSearchParams) => {
    const query = p.toString();
    router.push(query ? `${pathname}?${query}` : pathname);
  }, [router, pathname]);

  const handleModeChange = useCallback((next: "library" | "favorite") => {
    const p = new URLSearchParams(searchParams.toString());
    // Timeline is always on now; drop legacy layout/view params.
    p.delete("layout");
    if (next === "library") p.delete("v");
    else p.set("v", next);
    pushParams(p);
  }, [searchParams, pushParams]);

  const handleSortChange = useCallback((next: MediaSort) => {
    const p = new URLSearchParams(searchParams.toString());
    if (next === "timeline") p.delete("sort");
    else p.set("sort", next);
    pushParams(p);
  }, [searchParams, pushParams]);

  const handleActiveTimelineChange = useCallback((year: number | null, month: number | null) => {
    setActiveTimeline(prev => (prev.year === year && prev.month === month ? prev : { year, month }));
  }, [setActiveTimeline]);

  const handleJump = useCallback(async (year: number, month: number) => {
    const handledByScroll = !q && hasTimelineMonth(items, year, month);
    if (handledByScroll) {
      timelineGridRef.current?.scrollToGroup(year, month);
      return;
    }
    const jumped = await handleTimelineJump(year, month);
    if (!jumped) timelineGridRef.current?.scrollToGroup(year, month);
  }, [q, items, handleTimelineJump]);

  const {
    selectedId, setSelectedId,
    selectedIds, setSelectedIds,
    clipboard, setClipboard,
    isSelecting, selectionBoxRef,
    toggleSelect,
    handleBulkTrash,
    handleBulkFavorite,
    ConfirmDialog,
  } = useMediaSelection(items, activeFolderId, scrollContainerRef);

  // Stable handlers so MediaGrid's memo can actually skip re-renders: toggleSelect
  // only changes identity when the data changes, setSelectedId is a state setter.
  const handleItemClick = useCallback((item: MediaItem, e: React.MouseEvent) => {
    if (e.ctrlKey || e.metaKey || e.shiftKey) { e.preventDefault(); toggleSelect(item.id, e.shiftKey, e.ctrlKey || e.metaKey); }
    else setSelectedId(item.id);
  }, [toggleSelect, setSelectedId]);

  const handleBulkDownload = () => {
    const itemsToDownload = items.filter((item) => selectedIds.has(item.id));
    downloadBatchAsZip(itemsToDownload);
  };

  return (
  <div className="flex flex-col h-full w-full relative select-none overflow-hidden">

 <div className="flex-1 flex flex-col min-h-0 relative overflow-hidden">
 <UploadZone className="flex-1 flex flex-col h-full">
<div
          ref={scrollContainerRef}
          className="flex-1 overflow-y-auto custom-scroll px-4 pb-mobile-nav pt-20 relative md:px-10 md:pb-28 md:pt-24"
        >
 <SelectionBox ref={selectionBoxRef} />
 <LibraryHeader
  title={q ? "Search" : libraryTitle}
  total={q ? items.length : total}
  shown={items.length}
  selectedCount={selectedIds.size}
  onClearSelection={() => setSelectedIds(new Set())}
  mode={view === "favorite" ? "favorite" : "library"}
  onModeChange={showModeTabs ? handleModeChange : undefined}
  sort={sort}
  onSortChange={enableTimelineLayout && !q ? handleSortChange : undefined}
 />

  <LibraryBody
    q={q}
    searchMode={searchMode}
    searchLoading={searchLoading}
    searchQuery={searchQuery}
    items={items}
    folders={folders}
    selectedIds={selectedIds}
    clipboardIds={clipboard?.ids ?? EMPTY_IDS}
    isCut={!!clipboard?.isCut}
    timelineLayout={!!timelineLayout}
    hasMore={hasMore}
    loadingMore={loadingMore}
    timelineBuckets={timelineBuckets}
    activeTimeline={activeTimeline}
    jumpTarget={jumpTarget}
    jumpLoadingKey={jumpLoadingKey}
    selectedId={selectedId}
    hasFolder={!!activeFolderId}
    sentinelRef={sentinelRef}
    scrollRef={scrollContainerRef}
    timelineGridRef={timelineGridRef}
    timelineNavRef={timelineNavRef}
    onItemSelect={toggleSelect}
    onItemClick={handleItemClick}
    onDelete={removeItem}
    onClearSearch={clearSearch}
    onJump={handleJump}
    onActiveGroupChange={handleActiveTimelineChange}
    onJumpHandled={handleJumpHandled}
    onCloseLightbox={() => setSelectedId(null)}
    onNextItem={setSelectedId}
    onPrevItem={setSelectedId}
  />
  </div>
 </UploadZone>

 </div>

 <BulkActionBar
 selectedIds={selectedIds}
 isSelecting={isSelecting}
 onFavorite={handleBulkFavorite}
 onCopy={() => setClipboard({ ids: new Set(selectedIds), isCut: false })}
 onCut={() => setClipboard({ ids: new Set(selectedIds), isCut: true })}
 onTrash={handleBulkTrash}
 onClear={() => setSelectedIds(new Set())}
 onDownload={handleBulkDownload}
 />

  {ConfirmDialog}
  </div>
  );
}
