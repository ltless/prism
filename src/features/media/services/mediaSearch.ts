"use server";

import { goFetch } from "@/lib/api";
import { safeAction } from "@/core/utils/action";
import { timelineSummarySchema } from "@/lib/apiSchemas";
import { mapMedia, type GoMediaListResponse } from "@/types/goApi";
import type { TimelineBucket } from "../utils/timeline";

export async function searchMediaAction(
  query: string,
  folderId?: string | null,
  filters?: { mimeType?: string | null; dateFrom?: string | null; dateTo?: string | null; mode?: "name" | "describe" | null; dateField?: "captured" | "uploaded" | null },
) {
  return safeAction("searchMedia", async () => {
    const params = new URLSearchParams();
    if (query) params.set("q", query);
    if (filters?.mode === "name") params.set("mode", "name");
    if (folderId) params.set("folder_id", folderId);
    if (filters?.mimeType) params.set("mime_type", filters.mimeType);
    if (filters?.dateFrom) {
      params.set("date_from", String(new Date(filters.dateFrom).getTime()));
    }
    if (filters?.dateTo) {
      params.set("date_to", String(new Date(filters.dateTo).getTime()));
    }
    if (filters?.dateField === "uploaded") params.set("date_field", "uploaded");

    const resp = await goFetch<GoMediaListResponse>(
      `/api/v1/media/search?${params.toString()}`,
    );

    const items = resp.items.map(mapMedia);

    return { items, total: resp.total, query, mode: "keyword" as const };
  });
}

// Infinite scroll for the library grid — the dashboard endpoint caps each
// page at 200 items, so the client pulls successive pages.
export async function fetchLibraryPageAction(
  folderId: string | null,
  favorite: boolean,
  smart: { categories: string[]; minScore: number } | null,
  page: number,
  options?: { timeline?: boolean; allFolders?: boolean; sort?: string; cursor?: string | null },
) {
  return safeAction("fetchLibraryPage", async () => {
    const params = new URLSearchParams({ page: String(page), limit: "200" });
    if (options?.sort) params.set("sort", options.sort);
    else if (options?.timeline) params.set("sort", "timeline");
    if (options?.allFolders) params.set("all_folders", "true");
    else if (folderId) params.set("folder_id", folderId);
    if (favorite) params.set("is_favorite", "true");
    if (smart) {
      params.set("smart", "true");
      params.set("categories", smart.categories.join(","));
      params.set("minScore", String(smart.minScore));
    }
    if (options?.cursor) params.set("cursor", options.cursor);

    const resp = await goFetch<GoMediaListResponse>(`/api/v1/media/dashboard?${params.toString()}`);
    return { items: resp.items.map(mapMedia), total: resp.total, nextCursor: resp.nextCursor ?? "" };
  });
}

// Full-library year/month counts for the timeline quick-jump rail. The
// browser's IANA timezone buckets the same way the client-side grouping does.
export async function fetchTimelineBucketsAction(
  folderId: string | null,
  favorite: boolean,
  smart: { categories: string[]; minScore: number } | null,
  allFolders: boolean,
  timezone: string,
) {
  return safeAction("fetchTimelineBuckets", async () => {
    const params = new URLSearchParams({ sort: "timeline", summary: "true" });
    const tz = /^[A-Za-z0-9_+\-/]{1,100}$/.test(timezone) ? timezone : "UTC";
    params.set("tz", tz);
    if (allFolders) params.set("all_folders", "true");
    else if (folderId) params.set("folder_id", folderId);
    if (favorite) params.set("is_favorite", "true");
    if (smart) {
      params.set("smart", "true");
      params.set("categories", smart.categories.join(","));
      params.set("minScore", String(smart.minScore));
    }

    const resp = await goFetch<{ timeline: TimelineBucket[] }>(
      `/api/v1/media/dashboard?${params.toString()}`,
      {},
      timelineSummarySchema,
    );
    return { buckets: Array.isArray(resp.timeline) ? resp.timeline : [] };
  });
}
