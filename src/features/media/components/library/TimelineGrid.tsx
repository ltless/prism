"use client";

import {
  forwardRef,
  memo,
  useCallback,
  useEffect,
  useImperativeHandle,
  useMemo,
  useRef,
  useState,
} from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import { MediaItem, Folder } from "../../types";
import { cn } from "@/core/utils/cn";
import { THUMB_URL, setDragSelection } from "../../utils/dragGhost";
import { MediaCell } from "./MediaGrid";
import { MEDIA_GRID_CLASS, getMediaRowHeight } from "./mediaGridLayout";
import { useColumnCount } from "./useColumnCount";
import {
  TIMELINE_MONTH_NAMES,
  TIMELINE_NAV_HEIGHT,
  groupItemsByTimeline,
  timelineMonthKey,
  type TimelineYearGroup,
} from "../../utils/timeline";

const YEAR_HEADER_HEIGHT = 64;
const MONTH_HEADER_HEIGHT = 44;

type TimelineRow =
  | {
      type: "year";
      key: string;
      year: number | null;
      month: number | null;
      count: number;
    }
  | {
      type: "month";
      key: string;
      year: number | null;
      month: number | null;
      count: number;
      groupKey: string;
    }
  | {
      type: "media";
      key: string;
      groupKey: string;
      year: number | null;
      month: number | null;
      items: MediaItem[];
    };

function buildRows(groups: TimelineYearGroup[], cols: number): TimelineRow[] {
  const rows: TimelineRow[] = [];
  for (const yearGroup of groups) {
    rows.push({
      type: "year",
      key: yearGroup.year === null ? "year-undated" : `year-${yearGroup.year}`,
      year: yearGroup.year,
      month: null,
      count: yearGroup.count,
    });
    for (const monthGroup of yearGroup.months) {
      if (monthGroup.year !== null && monthGroup.month !== null) {
        rows.push({
          type: "month",
          key: `month-${monthGroup.key}`,
          year: monthGroup.year,
          month: monthGroup.month,
          count: monthGroup.items.length,
          groupKey: monthGroup.key,
        });
      }
      for (let i = 0; i < monthGroup.items.length; i += cols) {
        rows.push({
          type: "media",
          key: `media-${monthGroup.key}-${i}`,
          groupKey: monthGroup.key,
          year: monthGroup.year,
          month: monthGroup.month,
          items: monthGroup.items.slice(i, i + cols),
        });
      }
    }
  }
  return rows;
}

export interface TimelineGridHandle {
  /** Scroll to a loaded month header; false when that month isn't loaded yet. */
  scrollToGroup: (year: number, month: number) => boolean;
}

interface TimelineGridProps {
  items: MediaItem[];
  selectedIds: Set<string>;
  clipboardIds: Set<string>;
  isCut: boolean;
  folders: Folder[];
  onItemClick: (item: MediaItem, e: React.MouseEvent) => void;
  onItemSelect: (id: string, isShift: boolean, isCtrl: boolean) => void;
  onDelete?: (id: string) => void;
  scrollRef?: React.RefObject<HTMLDivElement | null>;
  navRef?: React.RefObject<HTMLDivElement | null>;
  onActiveGroupChange?: (year: number | null, month: number | null) => void;
  jumpTarget?: { year: number; month: number } | null;
  onJumpHandled?: () => void;
}

export const TimelineGrid = memo(
  forwardRef<TimelineGridHandle, TimelineGridProps>(function TimelineGrid(
    {
      items,
      selectedIds,
      clipboardIds,
      isCut,
      folders,
      onItemClick,
      onItemSelect,
      onDelete,
      scrollRef,
      navRef,
      onActiveGroupChange,
      jumpTarget,
      onJumpHandled,
    },
    ref,
  ) {
    const cols = useColumnCount();
    const fallbackRef = useRef<HTMLDivElement>(null);
    const parentRef = scrollRef ?? fallbackRef;
    const [containerWidth, setContainerWidth] = useState(0);

    const groups = useMemo(() => groupItemsByTimeline(items), [items]);
    const rows = useMemo(() => buildRows(groups, cols), [groups, cols]);

    const rowHeight = getMediaRowHeight(
      containerWidth || parentRef.current?.clientWidth || 0,
      cols,
    );
    const heights = useMemo(
      () =>
        rows.map((row) =>
          row.type === "year"
            ? YEAR_HEADER_HEIGHT
            : row.type === "month"
              ? MONTH_HEADER_HEIGHT
              : rowHeight,
        ),
      [rows, rowHeight],
    );
    const starts = useMemo(() => {
      const out = new Array<number>(heights.length);
      let acc = 0;
      for (let i = 0; i < heights.length; i++) {
        out[i] = acc;
        acc += heights[i];
      }
      return out;
    }, [heights]);

    // Latest multi-drag selection lives in a module-level snapshot (dragGhost)
    // so it does not have to be threaded into every card as a changing prop.
    const dragSelection = useMemo(
      () => ({
        ids: Array.from(selectedIds),
        thumbs: items
          .filter((i) => selectedIds.has(i.id))
          .map((i) => THUMB_URL(i.filePath)),
      }),
      [items, selectedIds],
    );
    useEffect(() => {
      setDragSelection(dragSelection);
    }, [dragSelection]);

    useEffect(() => {
      const el = fallbackRef.current;
      if (!el) return;
      const ro = new ResizeObserver(() => setContainerWidth(el.clientWidth));
      ro.observe(el);
      setContainerWidth(el.clientWidth);
      return () => ro.disconnect();
    }, []);

    // TanStack Virtual returns functions that cannot be safely memoized, so
    // the virtualizer manages its own instance lifecycle.
    const virtualizer = useVirtualizer({
      count: rows.length,
      getScrollElement: () => parentRef.current,
      estimateSize: (index) => heights[index] ?? rowHeight,
      getItemKey: (index) => rows[index]?.key ?? index,
      overscan: 3,
    });

    useEffect(() => {
      virtualizer.measure();
    }, [containerWidth, cols, virtualizer]);

    const gridTopInScrollContent = useCallback(() => {
      const gridEl = fallbackRef.current;
      const scrollEl = parentRef.current;
      if (!gridEl || !scrollEl) return 0;
      const gridRect = gridEl.getBoundingClientRect();
      const scrollRect = scrollEl.getBoundingClientRect();
      return gridRect.top - scrollRect.top + scrollEl.scrollTop;
    }, [parentRef]);

    // The sticky rail is flush against the bottom edge of the floating TopBar.
    // Sticky offsets in this scroll container are measured from its padded
    // content box, so add the container's padding-top to get the real bottom
    // edge of the rail in viewport coordinates.
    const stickyHeaderOffset = useCallback(() => {
      const desktop =
        typeof window !== "undefined" &&
        typeof window.matchMedia === "function" &&
        window.matchMedia("(min-width: 768px)").matches;
      // On mobile the rail scrolls away with the header, so only the TopBar
      // needs clearing; sticky offsets are measured from the padded content box.
      if (!desktop) return 72;
      const navEl = navRef?.current;
      const scrollEl = parentRef.current;
      if (navEl && typeof window !== "undefined") {
        const top = Number.parseFloat(window.getComputedStyle(navEl).top);
        const height =
          navEl.getBoundingClientRect().height || TIMELINE_NAV_HEIGHT;
        const padTop = scrollEl
          ? Number.parseFloat(window.getComputedStyle(scrollEl).paddingTop) || 0
          : 0;
        if (Number.isFinite(top)) return padTop + top + height;
      }
      return TIMELINE_NAV_HEIGHT + 74;
    }, [navRef, parentRef]);

    const scrollToGroup = useCallback(
      (year: number, month: number): boolean => {
        const rowIndex = rows.findIndex(
          (row) =>
            row.type === "month" && row.year === year && row.month === month,
        );
        const scrollEl = parentRef.current;
        if (rowIndex === -1 || !scrollEl) return false;
        const target =
          gridTopInScrollContent() +
          starts[rowIndex] -
          stickyHeaderOffset();
        scrollEl.scrollTo({ top: Math.max(0, target), behavior: "smooth" });
        return true;
      },
      [rows, starts, parentRef, gridTopInScrollContent, stickyHeaderOffset],
    );

    useImperativeHandle(ref, () => ({ scrollToGroup }), [scrollToGroup]);

    useEffect(() => {
      if (!jumpTarget) return;
      if (scrollToGroup(jumpTarget.year, jumpTarget.month)) {
        onJumpHandled?.();
      }
    }, [jumpTarget, scrollToGroup, onJumpHandled]);

    const activeKeyRef = useRef<string | null>(null);
    const notifyActive = useCallback(() => {
      const scrollEl = parentRef.current;
      if (!scrollEl || rows.length === 0) return;

      // One header height below the sticky nav is the row the user reads as
      // "current". Items above it belong to the previous section.
      const y =
        scrollEl.scrollTop -
        gridTopInScrollContent() +
        stickyHeaderOffset() +
        8;

      let rowIndex: number;
      if (y <= 0) {
        rowIndex = 0;
      } else if (y >= starts[starts.length - 1] + heights[heights.length - 1]) {
        rowIndex = rows.length - 1;
      } else {
        let lo = 0;
        let hi = rows.length - 1;
        rowIndex = 0;
        while (lo <= hi) {
          const mid = (lo + hi) >> 1;
          if (starts[mid] <= y) {
            rowIndex = mid;
            lo = mid + 1;
          } else {
            hi = mid - 1;
          }
        }
      }

      const row = rows[rowIndex];
      const activeKey =
        row.year === null
          ? "undated"
          : row.month === null
            ? `year-${row.year}`
            : timelineMonthKey(row.year, row.month);
      if (activeKey === activeKeyRef.current) return;
      activeKeyRef.current = activeKey;
      onActiveGroupChange?.(row.year, row.month);
    }, [
      parentRef,
      rows,
      starts,
      heights,
      gridTopInScrollContent,
      stickyHeaderOffset,
      onActiveGroupChange,
    ]);

    useEffect(() => {
      const scrollEl = parentRef.current;
      if (!scrollEl) return;
      let raf = 0;
      const onScroll = () => {
        if (raf) return;
        raf = requestAnimationFrame(() => {
          raf = 0;
          notifyActive();
        });
      };
      scrollEl.addEventListener("scroll", onScroll, { passive: true });
      notifyActive();
      return () => {
        scrollEl.removeEventListener("scroll", onScroll);
        if (raf) cancelAnimationFrame(raf);
      };
    }, [parentRef, notifyActive]);

    return (
      <div
        ref={fallbackRef}
        style={{ height: virtualizer.getTotalSize(), position: "relative" }}
      >
        {virtualizer.getVirtualItems().map((virtualRow) => {
          const row = rows[virtualRow.index];
          if (!row) return null;
          const style = {
            position: "absolute",
            top: 0,
            left: 0,
            width: "100%",
            transform: `translateY(${virtualRow.start}px)`,
          } as const;

          if (row.type === "year") {
            return (
              <div
                key={virtualRow.key}
                style={style}
                className="flex h-16 items-end gap-3 pb-3"
              >
                <h2 className="text-[1.75rem] font-medium leading-none tracking-[-0.04em] text-main-text">
                  {row.year === null ? "Undated" : row.year}
                </h2>
                <span className="pb-0.5 text-[11px] tabular-nums text-muted-text">
                  {row.count} {row.count === 1 ? "asset" : "assets"}
                </span>
                <span className="mb-1.5 h-px flex-1 bg-main-border/60" />
              </div>
            );
          }

          if (row.type === "month") {
            return (
              <div
                key={virtualRow.key}
                style={style}
                className="flex h-11 items-center gap-2"
              >
                <h3 className="text-[13px] font-medium tracking-[-0.01em] text-main-text">
                  {row.month === null
                    ? "Undated"
                    : TIMELINE_MONTH_NAMES[row.month - 1]}
                </h3>
                <span className="text-[11px] tabular-nums text-muted-text">
                  {row.count}
                </span>
              </div>
            );
          }

          return (
            <div key={virtualRow.key} style={style} className={cn(MEDIA_GRID_CLASS)}>
              {row.items.map((item, i) => (
                <MediaCell
                  key={item.id}
                  item={item}
                  priority={virtualRow.index <= 2 && i === 0}
                  onItemClick={onItemClick}
                  onItemSelect={onItemSelect}
                  onDelete={onDelete}
                  folders={folders}
                  isSelected={selectedIds.has(item.id)}
                  isCut={clipboardIds.has(item.id) && isCut}
                />
              ))}
            </div>
          );
        })}
      </div>
    );
  }),
);
