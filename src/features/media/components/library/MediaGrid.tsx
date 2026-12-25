"use client";

import { useMemo, memo, useState, useEffect, useRef } from "react";
import { useVirtualizer } from "@tanstack/react-virtual";
import { MediaCard } from "../MediaCard";
import { MediaItem, Folder } from "../../types";
import { cn } from "@/core/utils/cn";
import { THUMB_URL, setDragSelection } from "../../utils/dragGhost";
import { MEDIA_GRID_CLASS, getMediaRowHeight } from "./mediaGridLayout";
import { useColumnCount } from "./useColumnCount";

interface MediaGridProps {
  items: MediaItem[];
  selectedIds: Set<string>;
  clipboardIds: Set<string>;
  isCut: boolean;
  folders: Folder[];
  onItemClick: (item: MediaItem, e: React.MouseEvent) => void;
  onItemSelect: (id: string, isShift: boolean, isCtrl: boolean) => void;
  onDelete?: (id: string) => void;
  scrollRef?: React.RefObject<HTMLDivElement | null>;
}

export interface MediaCellProps {
  item: MediaItem;
  isSelected: boolean;
  isCut: boolean;
  folders: Folder[];
  priority: boolean;
  onItemClick: (item: MediaItem, e: React.MouseEvent) => void;
  onItemSelect: (id: string, isShift: boolean, isCtrl: boolean) => void;
  onDelete?: (id: string) => void;
}

// One grid cell. Memoized with stable handler props so a selection change only
// re-renders the cells whose isSelected/isCut actually flipped — not the whole
// visible window.
export const MediaCell = memo(function MediaCell({
  item, isSelected, isCut, folders, priority, onItemClick, onItemSelect, onDelete,
}: MediaCellProps) {
  const handleSelect = (shift: boolean, ctrl: boolean) => onItemSelect(item.id, shift, ctrl);
  return (
    <div data-media-id={item.id} className="no-press-scale relative">
      <MediaCard
        item={item}
        priority={priority}
        isSelected={isSelected}
        isCut={isCut}
        onSelect={handleSelect}
        onItemClick={(e) => onItemClick(item, e)}
        onDelete={onDelete}
        folders={folders}
      />
    </div>
  );
});

export const MediaGrid = memo(function MediaGrid({
  items, selectedIds, clipboardIds, isCut, folders, onItemClick, onItemSelect, onDelete, scrollRef
}: MediaGridProps) {
  const cols = useColumnCount();
  const fallbackRef = useRef<HTMLDivElement>(null);
  const parentRef = scrollRef ?? fallbackRef;
  const [containerWidth, setContainerWidth] = useState(0);

  // Latest multi-drag selection lives in a module-level snapshot (dragGhost) so
  // it does not have to be threaded into every card as a changing prop. Only the
  // card that actually starts the drag reads it.
  const dragSelection = useMemo(
    () => ({
      ids: Array.from(selectedIds),
      thumbs: items.filter(i => selectedIds.has(i.id)).map(i => THUMB_URL(i.filePath)),
    }),
    [items, selectedIds]
  );
  useEffect(() => {
    setDragSelection(dragSelection);
  }, [dragSelection]);

  // Track the shell (the actual row container) width, not the scroll element's
// clientWidth: the scroll element includes its horizontal padding, which would
// inflate the cell estimate and leave the vertical row gap wider than the
// horizontal gap-4.
useEffect(() => {
  const el = fallbackRef.current;
  if (!el) return;
  const ro = new ResizeObserver(() => setContainerWidth(el.clientWidth));
  ro.observe(el);
  setContainerWidth(el.clientWidth);
  return () => ro.disconnect();
}, []);

  const rowCount = Math.ceil(items.length / cols);
  // React Compiler skips memoizing this hook — TanStack Virtual returns
  // functions that can't be safely memoized. Intentional: the virtualizer
  // already handles its own instance lifecycle.
  const virtualizer = useVirtualizer({
    count: rowCount,
    getScrollElement: () => parentRef.current,
    // Exact track width, no flooring: the skeleton grid renders the same
    // cells in natural flow, so a rounded row step would drift the vertical
    // gap off the horizontal gap over many rows and make the grid look
    // different from the loading placeholder.
    estimateSize: () => getMediaRowHeight(containerWidth || parentRef.current?.clientWidth || 0, cols),
    overscan: 3,
  });

  useEffect(() => {
    virtualizer.measure();
  }, [containerWidth, cols, virtualizer]);

  return (
    <div ref={fallbackRef} style={{ height: virtualizer.getTotalSize(), position: "relative" }}>
      {virtualizer.getVirtualItems().map((row) => (
        <div
          key={row.key}
          className={cn(MEDIA_GRID_CLASS)}
          style={{
            position: "absolute",
            top: 0,
            left: 0,
            width: "100%",
            transform: `translateY(${row.start}px)`,
          }}
        >
          {items.slice(row.index * cols, row.index * cols + cols).map((item, i) => (
            <MediaCell
              key={item.id}
              item={item}
              priority={row.index * cols + i === 0}
              onItemClick={onItemClick}
              onItemSelect={onItemSelect}
              onDelete={onDelete}
              folders={folders}
              isSelected={selectedIds.has(item.id)}
              isCut={clipboardIds.has(item.id) && isCut}
            />
          ))}
        </div>
      ))}
    </div>
  );
});