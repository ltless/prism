"use client";

import { useMemo, useEffect, useState, useRef, useCallback } from "react";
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
import { downloadBatchAsZip } from "../utils/zipHelper";
import {
  bucketsFromItems,
  hasTimelineMonth,
  sortItemsByTimeline,
  timelineMonthKey,
  type TimelineBucket,
} from "../utils/timeline";

interface MediaLibraryProps {
  initialItems: MediaItem[];
  folders: FolderType[];
  total: number;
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

export default function MediaLibrary({ initialItems, folders = EMPTY_FOLDERS, total, initialFolderId, initialFavorite, initialSmartFilter, title, enableTimelineLayout = true }: MediaLibraryProps) {
  const clearSearch = useClearSearch();
  const searchParams = useSearchParams();
  const router = useRouter();
  const pathname = usePathname();
  const view = searchParams.get('v');
  const q = searchParams.get('q');
  const filterType = searchParams.get('type');
  const filterFrom = searchParams.get('from');
  const filterTo = searchParams.get('to');
  const searchMode = searchParams.get('mode') === 'name' ? 'name' as const : 'describe' as const;
  const timelineView = view === "timeline";
  const activeFolderId = timelineView ? null : searchParams.get('f');
  // Timeline grouping is the default presentation for Library; vault opts out.
  const timelineLayout = enableTimelineLayout && !q;
  // Root Library spans every folder; folder/favorite views keep their scope,
  // matching the backend's folder_id behavior.
  const allFolders = timelineView || (timelineLayout && !activeFolderId && !view);
  const isLibraryMode = view === null || view === "timeline" || view === "recent" || view === "favorite";
  const showModeTabs = enableTimelineLayout && !q && !activeFolderId && isLibraryMode;

  const [allItems, setAllItems] = useState<MediaItem[]>(initialItems);
  const scrollContainerRef = useRef<HTMLDivElement>(null);
  const sentinelRef = useRef<HTMLDivElement>(null);
  const [page, setPage] = useState(1);
  const [loadingMore, setLoadingMore] = useState(false);
  const loadingRef = useRef(false);
  const [prevInitial, setPrevInitial] = useState(initialItems);
  const timelineGridRef = useRef<TimelineGridHandle>(null);
  const timelineNavRef = useRef<HTMLDivElement>(null);
  const [activeTimeline, setActiveTimeline] = useState<{ year: number | null; month: number | null }>({ year: null, month: null });
  const [jumpTarget, setJumpTarget] = useState<{ year: number; month: number } | null>(null);
  const [jumpLoadingKey, setJumpLoadingKey] = useState<string | null>(null);
  const [summary, setSummary] = useState<{ key: string; buckets: TimelineBucket[] } | null>(null);
  const timezone = useMemo(() => {
    try { return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC"; }
    catch { return "UTC"; }
  }, []);

  // Reset accumulated pages when the server sends fresh page-1 data
  // (router.refresh / folder switch). Render-phase reset — the pattern
  // ImageEditor.tsx already uses — instead of set-state-in-effect.
  if (initialItems !== prevInitial) {
    setPrevInitial(initialItems);
    setAllItems(initialItems);
    setPage(1);
  }

  const hasMore = allItems.length < total;

  const loadMore = useCallback(async () => {
    if (loadingRef.current || !hasMore) return;
    loadingRef.current = true;
    setLoadingMore(true);
    try {
      const { fetchLibraryPageAction } = await import("../services/mediaSearch");
      const res = await fetchLibraryPageAction(initialFolderId, initialFavorite, initialSmartFilter, page + 1, {
        timeline: timelineLayout,
        allFolders,
      });
      if (res.success) {
        setAllItems(prev => {
          const seen = new Set(prev.map(i => i.id));
          return [...prev, ...res.items.filter((i: MediaItem) => !seen.has(i.id))];
        });
        setPage(p => p + 1);
      }
    } finally {
      loadingRef.current = false;
      setLoadingMore(false);
    }
  }, [page, hasMore, initialFolderId, initialFavorite, initialSmartFilter, timelineLayout, allFolders]);

  useEffect(() => {
    const el = sentinelRef.current;
    if (!el || !hasMore) return;
    const io = new IntersectionObserver(entries => {
      if (entries.some(e => e.isIntersecting)) loadMore();
    }, { root: scrollContainerRef.current, rootMargin: "600px" });
    io.observe(el);
    return () => io.disconnect();
  }, [loadMore, hasMore]);

  const removeItem = useCallback((id: string) => {
    setAllItems(prev => prev.filter(item => item.id !== id));
  }, []);

 const { searchResults, searchLoading, searchQuery } = useMediaSearch(q, activeFolderId, {
 mimeType: filterType,
 dateFrom: filterFrom,
 dateTo: filterTo,
 mode: searchMode,
 });

  const activeFolder = folders.find(f => f.id === activeFolderId);
  const libraryTitle = view === "favorite" ? "Favorites"
    : view === "places" ? "Places"
    : activeFolder ? activeFolder.name
    : title ?? "Library";

  const filteredItems = useMemo(() => {
    if (q) return searchResults ?? [];
    if (view === 'favorite') return allItems.filter(i => i.isFavorite);
    if (view === 'places') return allItems.filter(i => (i as { location?: unknown }).location);
    return allItems;
  }, [allItems, view, q, searchResults]);

  const displayedItems = useMemo(
    () => (timelineLayout ? sortItemsByTimeline(filteredItems) : filteredItems),
    [filteredItems, timelineLayout],
  );

  const summaryKey = `${view ?? ""}|${initialFolderId ?? ""}|${initialFavorite ? "1" : "0"}|${allFolders ? "all" : "scoped"}|${initialSmartFilter ? JSON.stringify(initialSmartFilter) : ""}|${timezone}`;

  // Pull full-library year/month counts once per scope; until then the rail
  // falls back to buckets derived from the already loaded items.
  useEffect(() => {
    if (!timelineLayout || q) return;
    let cancelled = false;
    void (async () => {
      try {
        const { fetchTimelineBucketsAction } = await import("../services/mediaSearch");
        const res = await fetchTimelineBucketsAction(initialFolderId, initialFavorite, initialSmartFilter, allFolders, timezone);
        if (!cancelled && res.success) setSummary({ key: summaryKey, buckets: res.buckets });
      } catch {
        // Keep the loaded-items fallback.
      }
    })();
    return () => { cancelled = true; };
  }, [timelineLayout, q, initialFolderId, initialFavorite, initialSmartFilter, allFolders, timezone, summaryKey]);

  const fallbackBuckets = useMemo(() => bucketsFromItems(displayedItems), [displayedItems]);
  const timelineBuckets = summary?.key === summaryKey ? summary.buckets : fallbackBuckets;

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

  const handleActiveTimelineChange = useCallback((year: number | null, month: number | null) => {
    setActiveTimeline(prev => (prev.year === year && prev.month === month ? prev : { year, month }));
  }, []);

  const handleJumpHandled = useCallback(() => setJumpTarget(null), []);

  const handleTimelineJump = useCallback(async (year: number, month: number) => {
    if (q || hasTimelineMonth(displayedItems, year, month)) {
      timelineGridRef.current?.scrollToGroup(year, month);
      return;
    }
    if (loadingRef.current) return;

    loadingRef.current = true;
    setLoadingMore(true);
    setJumpTarget({ year, month });
    setJumpLoadingKey(timelineMonthKey(year, month));

    let accumulated = allItems;
    let reached = hasTimelineMonth(accumulated, year, month);
    try {
      const { fetchLibraryPageAction } = await import("../services/mediaSearch");
      const seen = new Set(accumulated.map(i => i.id));
      let nextPage = page + 1;
      while (!reached && accumulated.length < total) {
        const res = await fetchLibraryPageAction(initialFolderId, initialFavorite, initialSmartFilter, nextPage, {
          timeline: true,
          allFolders,
        });
        if (!res.success || res.items.length === 0) break;
        const fresh = res.items.filter((i: MediaItem) => !seen.has(i.id));
        if (fresh.length === 0) break;
        fresh.forEach(i => seen.add(i.id));
        accumulated = [...accumulated, ...fresh];
        setAllItems(accumulated);
        setPage(nextPage);
        nextPage++;
        reached = hasTimelineMonth(accumulated, year, month);
      }
    } finally {
      if (!reached) setJumpTarget(null);
      loadingRef.current = false;
      setLoadingMore(false);
      setJumpLoadingKey(null);
    }
  }, [q, displayedItems, allItems, page, total, initialFolderId, initialFavorite, initialSmartFilter, allFolders]);

  const {
  selectedId, setSelectedId,
  selectedIds, setSelectedIds,
  clipboard, setClipboard,
  isSelecting, selectionBoxRef,
  toggleSelect,
  handleBulkTrash,
   handleBulkFavorite,
   ConfirmDialog,
  } = useMediaSelection(displayedItems, activeFolderId, scrollContainerRef);

  // Stable handlers so MediaGrid's memo can actually skip re-renders: toggleSelect
  // only changes identity when the data changes, setSelectedId is a state setter.
  const handleItemClick = useCallback((item: MediaItem, e: React.MouseEvent) => {
    if (e.ctrlKey || e.metaKey || e.shiftKey) { e.preventDefault(); toggleSelect(item.id, e.shiftKey, e.ctrlKey || e.metaKey); }
    else setSelectedId(item.id);
  }, [toggleSelect, setSelectedId]);

 const handleBulkDownload = () => {
 const itemsToDownload = displayedItems.filter((item) => selectedIds.has(item.id));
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
  total={q ? displayedItems.length : total}
  shown={displayedItems.length}
  selectedCount={selectedIds.size}
  onClearSelection={() => setSelectedIds(new Set())}
  mode={view === "favorite" ? "favorite" : "library"}
  onModeChange={showModeTabs ? handleModeChange : undefined}
 />

  {q ? (
  <LibrarySearchView
  q={q}
  mode={searchMode}
  searchLoading={searchLoading}
  searchQuery={searchQuery}
  items={displayedItems}
  grid={{
  selectedIds,
  clipboardIds: clipboard?.ids ?? EMPTY_IDS,
  isCut: !!clipboard?.isCut,
  folders,
  onItemSelect: toggleSelect,
  onDelete: removeItem,
  scrollRef: scrollContainerRef,
onItemClick: handleItemClick,
  }}
  onClear={clearSearch}
  />
  ) : displayedItems.length === 0 ? <EmptyLibrary isFolder={!!activeFolderId} /> : (
  <>
  {timelineLayout && (
  <TimelineNav
  navRef={timelineNavRef}
  buckets={timelineBuckets}
  activeYear={activeTimeline.year}
  activeMonth={activeTimeline.month}
  loadingKey={jumpLoadingKey}
  onJump={handleTimelineJump}
  />
  )}
  {timelineLayout ? (
  <TimelineGrid
  ref={timelineGridRef}
  items={displayedItems}
  selectedIds={selectedIds}
  clipboardIds={clipboard?.ids ?? EMPTY_IDS}
  isCut={!!clipboard?.isCut}
  folders={folders}
  onItemSelect={toggleSelect}
  onDelete={removeItem}
  scrollRef={scrollContainerRef}
  navRef={timelineNavRef}
  onItemClick={handleItemClick}
  onActiveGroupChange={handleActiveTimelineChange}
  jumpTarget={jumpTarget}
  onJumpHandled={handleJumpHandled}
  />
  ) : (
  <MediaGrid
  items={displayedItems} selectedIds={selectedIds} clipboardIds={clipboard?.ids ?? EMPTY_IDS}
  isCut={!!clipboard?.isCut} folders={folders}
  onItemSelect={toggleSelect}
  onDelete={removeItem}
  scrollRef={scrollContainerRef}
onItemClick={handleItemClick}
   />
  )}
  {hasMore && (
  <div ref={sentinelRef} className="flex justify-center py-16">
  {loadingMore && <Spinner size={18} weight="light" className="animate-spin text-muted-text" />}
  </div>
  )}
  </>
  )}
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

 {(() => {
 const idx = selectedId !== null ? displayedItems.findIndex(i => i.id === selectedId) : -1;
 if (idx === -1) return null;
 return (
  <AnimatePresence>
  <Lightbox
  item={displayedItems[idx]} onClose={() => setSelectedId(null)}
  onNext={idx < displayedItems.length - 1 ? () => setSelectedId(displayedItems[idx + 1].id) : undefined}
  onPrev={idx > 0 ? () => setSelectedId(displayedItems[idx - 1].id) : undefined}
  currentIndex={idx}
  totalItems={displayedItems.length}
  folders={folders}
  />
  </AnimatePresence>
 );
 })()}
  
  {ConfirmDialog}
  </div>
  );
}
