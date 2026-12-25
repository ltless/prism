"use client";

import { useEffect, useState } from "react";
import type { TimelineBucket } from "../utils/timeline";

type FetchTimelineBucketsAction = typeof import("../services/mediaSearch")["fetchTimelineBucketsAction"];

interface TimelineSummaryArgs {
  enabled: boolean;
  summaryKey: string;
  initialFolderId: string | null;
  initialFavorite: boolean;
  initialSmartFilter: { categories: string[]; minScore: number } | null;
  allFolders: boolean;
  timezone: string;
}

/**
 * Full-library year/month counts for the timeline rail. Fetched once per
 * scope; until the request lands, callers fall back to buckets derived from
 * the already loaded items.
 */
export function useTimelineSummary({
  enabled,
  summaryKey,
  initialFolderId,
  initialFavorite,
  initialSmartFilter,
  allFolders,
  timezone,
}: TimelineSummaryArgs) {
  const [summary, setSummary] = useState<{ key: string; buckets: TimelineBucket[] } | null>(null);

  useEffect(() => {
    if (!enabled) return;
    const controller = new AbortController();
    import("../services/mediaSearch")
      .then((mod: { fetchTimelineBucketsAction: FetchTimelineBucketsAction }) =>
        mod.fetchTimelineBucketsAction(
          initialFolderId,
          initialFavorite,
          initialSmartFilter,
          allFolders,
          timezone,
        ),
      )
      .then((res) => {
        if (!controller.signal.aborted && res.success) {
          setSummary({ key: summaryKey, buckets: res.buckets });
        }
      })
      .catch(() => {
        // Keep the loaded-items fallback.
      });
    return () => controller.abort();
  }, [enabled, initialFolderId, initialFavorite, initialSmartFilter, allFolders, timezone, summaryKey]);

  return summary;
}
