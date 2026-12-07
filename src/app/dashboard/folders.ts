import { cache } from "react";
import { goFetch } from "@/lib/api";
import { mapFolder, type FolderListResponse } from "@/types/goApi";

/**
 * Folders for the dashboard shell and every page under it. Memoized per
 * request: the layout and the page render in parallel in App Router, so
 * without this each of them fires its own /folders round trip.
 */
export const getDashboardFolders = cache(async () => {
  const res = await goFetch<FolderListResponse>("/api/v1/folders");
  return (res.items ?? []).map(mapFolder);
});
