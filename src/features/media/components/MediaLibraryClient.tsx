"use client";

import dynamic from "next/dynamic";
import { MediaItem, Folder as FolderType } from "../types";
import { MEDIA_GRID_CLASS } from "./library/MediaGrid";

const MediaLibrary = dynamic(() => import("./MediaLibrary"), {
  ssr: false,
  loading: () => (
    <div className="flex-1 overflow-hidden">
      <div className="px-4 pb-mobile-nav pt-20 md:px-10 md:pb-28 md:pt-24">
        <div className="mb-8 flex flex-col gap-6 md:mb-12 md:flex-row md:items-end md:justify-between">
          <div>
            <div className="mb-4 h-[22px] w-16 animate-pulse rounded-full bg-main-text/[0.045]" />
            <div className="h-10 w-48 animate-pulse rounded-2xl bg-main-text/[0.045] md:h-16 md:w-64" />
          </div>
          <div className="flex items-center gap-2">
            <div className="h-9 w-36 animate-pulse rounded-full bg-main-text/[0.045]" />
            <div className="h-9 w-28 animate-pulse rounded-full bg-main-text/[0.045]" />
          </div>
        </div>
        <div className={MEDIA_GRID_CLASS}>
          {Array.from({ length: 18 }).map((_, i) => (
            <div key={i} className="aspect-[4/5] animate-pulse rounded-[1.75rem] bg-main-text/[0.045] p-1.5 ring-1 ring-main-text/[0.06]" />
          ))}
        </div>
      </div>
    </div>
  ),
});

interface MediaLibraryClientProps {
  initialItems: MediaItem[];
  folders: FolderType[];
  total?: number;
  initialFolderId?: string | null;
  initialFavorite?: boolean;
  initialSmartFilter?: { categories: string[]; minScore: number } | null;
  title?: string;
  enableTimelineLayout?: boolean;
}

export default function MediaLibraryClient({
  initialItems,
  folders,
  total = initialItems.length,
  initialFolderId = null,
  initialFavorite = false,
  initialSmartFilter = null,
  title,
  enableTimelineLayout = true,
}: MediaLibraryClientProps) {
  return (
    <MediaLibrary
      initialItems={initialItems}
      total={total}
      initialFolderId={initialFolderId === "" ? null : initialFolderId}
      initialFavorite={initialFavorite}
      initialSmartFilter={initialSmartFilter}
      folders={folders}
      title={title}
      enableTimelineLayout={enableTimelineLayout}
    />
  );
}
