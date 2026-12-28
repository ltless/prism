"use client";

import dynamic from "next/dynamic";
import { MediaItem, Folder as FolderType } from "../types";
import { MediaLibrarySkeleton } from "./library/MediaLibrarySkeleton";

const MediaLibrary = dynamic(() => import("./MediaLibrary"), {
  ssr: false,
  loading: () => <MediaLibrarySkeleton />,
});

interface MediaLibraryClientProps {
  initialItems: MediaItem[];
  folders: FolderType[];
  total?: number;
  initialCursor?: string;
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
  initialCursor = "",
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
      initialCursor={initialCursor}
      initialFolderId={initialFolderId === "" ? null : initialFolderId}
      initialFavorite={initialFavorite}
      initialSmartFilter={initialSmartFilter}
      folders={folders}
      title={title}
      enableTimelineLayout={enableTimelineLayout}
    />
  );
}
