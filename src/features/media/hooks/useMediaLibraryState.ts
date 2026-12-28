"use client";

import { useCallback, useMemo, useRef, useState } from "react";
import { toast } from "sonner";
import type { MediaItem, MediaSort } from "../types";
import {
  hasTimelineMonth,
  sortItemsByTimeline,
  timelineMonthKey,
  bucketsFromItems,
  type TimelineBucket,
} from "../utils/timeline";
import { useTimelineSummary } from "./useTimelineSummary";

interface MediaLibraryDataArgs {
  initialItems: MediaItem[];
  total: number;
  initialCursor?: string;
  initialFolderId: string | null;
  initialFavorite: boolean;
  initialSmartFilter: { categories: string[]; minScore: number } | null;
  allFolders: boolean;
  timelineLayout: boolean;
  sort: MediaSort;
  q: string | null;
  view: string | null;
}

type FetchLibraryPageAction = typeof import("../services/mediaSearch")["fetchLibraryPageAction"];

async function fetchPage(args: {
  folderId: string | null;
  favorite: boolean;
  smartFilter: { categories: string[]; minScore: number } | null;
  page: number;
  timeline: boolean;
  allFolders: boolean;
  sort: MediaSort;
  cursor?: string | null;
}) {
  const { fetchLibraryPageAction }: { fetchLibraryPageAction: FetchLibraryPageAction } =
    await import("../services/mediaSearch");
  return fetchLibraryPageAction(args.folderId, args.favorite, args.smartFilter, args.page, {
    timeline: args.timeline,
    allFolders: args.allFolders,
    sort: args.sort,
    cursor: args.cursor,
  });
}

/**
 * Item pagination, timeline jump-loading, and the timeline summary for the
 * media library. Keeps MediaLibrary focused on composition.
 */
export function useMediaLibraryState({
  initialItems, total, initialCursor, initialFolderId, initialFavorite, initialSmartFilter,
  allFolders, timelineLayout, sort, q, view,
}: MediaLibraryDataArgs) {
  const [allItems, setAllItems] = useState<MediaItem[]>(initialItems);
  const [page, setPage] = useState(1);
  const [cursor, setCursor] = useState(initialCursor ?? "");
  const [loadingMore, setLoadingMore] = useState(false);
  const loadingRef = useRef(false);
  const [prevInitial, setPrevInitial] = useState(initialItems);
  const [jumpTarget, setJumpTarget] = useState<{ year: number; month: number } | null>(null);
  const [jumpLoadingKey, setJumpLoadingKey] = useState<string | null>(null);

  const timezone = useMemo(() => {
    try { return Intl.DateTimeFormat().resolvedOptions().timeZone || "UTC"; }
    catch { return "UTC"; }
  }, []);

  // Reset accumulated pages when the server sends fresh page-1 data
  // (router.refresh / folder switch). Render-phase reset — the pattern
  // ImageEditor.tsx already uses — instead of set-state-in-effect.
  const [prevInitialCursor, setPrevInitialCursor] = useState(initialCursor);
  if (initialItems !== prevInitial) {
    setPrevInitial(initialItems);
    setAllItems(initialItems);
    setPage(1);
  }
  if (initialCursor !== prevInitialCursor) {
    setPrevInitialCursor(initialCursor);
    setCursor(initialCursor ?? "");
  }

  const hasMore = allItems.length < total;

  const loadMore = useCallback(async () => {
    if (loadingRef.current || !hasMore) return;
    loadingRef.current = true;
    setLoadingMore(true);
    try {
      const res = await fetchPage({
        folderId: initialFolderId,
        favorite: initialFavorite,
        smartFilter: initialSmartFilter,
        page: page + 1,
        timeline: timelineLayout,
        allFolders,
        sort,
        cursor: cursor || null,
      });
      if (res.success) {
        setAllItems(prev => {
          const seen = new Set(prev.map(i => i.id));
          return [...prev, ...res.items.filter((i: MediaItem) => !seen.has(i.id))];
        });
        setPage(p => p + 1);
        setCursor(res.nextCursor);
      } else {
        toast.error("Failed to load more: " + (res.error || "Unknown error"));
      }
    } catch {
      toast.error("Failed to load more");
    } finally {
      loadingRef.current = false;
      setLoadingMore(false);
    }
  }, [page, cursor, hasMore, initialFolderId, initialFavorite, initialSmartFilter, timelineLayout, allFolders, sort]);

  const removeItem = useCallback((id: string) => {
    setAllItems(prev => prev.filter(item => item.id !== id));
  }, []);

  // When q is set the caller renders search results instead, so this only
  // matters for the non-search views.
  const filteredItems = useMemo(() => {
    if (view === "favorite") return allItems.filter(i => i.isFavorite);
    if (view === "places") return allItems.filter(i => (i as { location?: unknown }).location);
    return allItems;
  }, [allItems, view]);

  const summaryKey = `${view ?? ""}|${initialFolderId ?? ""}|${initialFavorite ? "1" : "0"}|${allFolders ? "all" : "scoped"}|${initialSmartFilter ? JSON.stringify(initialSmartFilter) : ""}|${timezone}`;

  const summary = useTimelineSummary({
    enabled: timelineLayout && !q,
    summaryKey,
    initialFolderId,
    initialFavorite,
    initialSmartFilter,
    allFolders,
    timezone,
  });

  const displayedItems = useMemo(
    () => (timelineLayout ? sortItemsByTimeline(filteredItems) : filteredItems),
    [filteredItems, timelineLayout],
  );

  const fallbackBuckets = useMemo(() => bucketsFromItems(displayedItems), [displayedItems]);
  const timelineBuckets: TimelineBucket[] =
    summary?.key === summaryKey ? summary.buckets : fallbackBuckets;

  const handleTimelineJump = useCallback(async (year: number, month: number) => {
    if (q || hasTimelineMonth(displayedItems, year, month)) return false;
    if (loadingRef.current) return true;

    loadingRef.current = true;
    setLoadingMore(true);
    setJumpTarget({ year, month });
    setJumpLoadingKey(timelineMonthKey(year, month));

    let accumulated = allItems;
    let reached = hasTimelineMonth(accumulated, year, month);
    try {
      const seen = new Set(accumulated.map(i => i.id));
      let nextPage = page + 1;
      let nextCursor = cursor || null;
      while (!reached && accumulated.length < total) {
        const res = await fetchPage({
          folderId: initialFolderId,
          favorite: initialFavorite,
          smartFilter: initialSmartFilter,
          page: nextPage,
          timeline: true,
          allFolders,
          sort: "timeline",
          cursor: nextCursor,
        });
        if (!res.success) {
          toast.error("Failed to load timeline: " + (res.error || "Unknown error"));
          break;
        }
        if (res.items.length === 0) break;
        const fresh = res.items.filter((i: MediaItem) => !seen.has(i.id));
        if (fresh.length === 0) break;
        fresh.forEach(i => seen.add(i.id));
        accumulated = [...accumulated, ...fresh];
        setAllItems(accumulated);
        setPage(nextPage);
        setCursor(res.nextCursor);
        nextPage++;
        nextCursor = res.nextCursor || null;
        reached = hasTimelineMonth(accumulated, year, month);
      }
    } finally {
      if (!reached) setJumpTarget(null);
      loadingRef.current = false;
      setLoadingMore(false);
      setJumpLoadingKey(null);
    }
    return true;
  }, [q, displayedItems, allItems, page, cursor, total, initialFolderId, initialFavorite, initialSmartFilter, allFolders]);

  const handleJumpHandled = useCallback(() => setJumpTarget(null), []);

  return {
    hasMore,
    loadingMore,
    displayedItems,
    timelineBuckets,
    jumpTarget,
    jumpLoadingKey,
    handleJumpHandled,
    handleTimelineJump,
    loadMore,
    removeItem,
  };
}
