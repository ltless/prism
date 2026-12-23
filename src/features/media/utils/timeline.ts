import type { MediaItem } from "../types";

/** Height of the sticky timeline nav, used to offset jumps and active rows. */
export const TIMELINE_NAV_HEIGHT = 50;

export const TIMELINE_MONTH_NAMES = [
  "January",
  "February",
  "March",
  "April",
  "May",
  "June",
  "July",
  "August",
  "September",
  "October",
  "November",
  "December",
] as const;

export const TIMELINE_MONTH_SHORT = [
  "Jan",
  "Feb",
  "Mar",
  "Apr",
  "May",
  "Jun",
  "Jul",
  "Aug",
  "Sep",
  "Oct",
  "Nov",
  "Dec",
] as const;

export interface TimelineBucket {
  year: number;
  month: number;
  count: number;
}

export interface TimelineMonthGroup {
  /** `YYYY-MM` for dated groups, `"undated"` for items without a usable date. */
  key: string;
  year: number | null;
  month: number | null;
  items: MediaItem[];
}

export interface TimelineYearGroup {
  year: number | null;
  count: number;
  months: TimelineMonthGroup[];
}

export interface TimelineYearBuckets {
  year: number;
  count: number;
  months: { month: number; count: number }[];
}

export function timelineMonthKey(year: number, month: number): string {
  return `${year}-${String(month).padStart(2, "0")}`;
}

/** Capture time when present, otherwise upload time; null when unusable. */
export function timelineDate(item: MediaItem): Date | null {
  const date = item.capturedAt ?? item.createdAt ?? null;
  if (!date) return null;
  const ms = date.getTime();
  if (!Number.isFinite(ms) || ms <= 0) return null;
  return date;
}

/** Newest effective date first; undated items keep their relative order at the end. */
export function sortItemsByTimeline(items: MediaItem[]): MediaItem[] {
  return items
    .map((item, index) => ({
      item,
      index,
      ts: timelineDate(item)?.getTime() ?? null,
    }))
    .sort((a, b) => {
      if (a.ts === null && b.ts === null) return a.index - b.index;
      if (a.ts === null) return 1;
      if (b.ts === null) return -1;
      return b.ts - a.ts || a.index - b.index;
    })
    .map((entry) => entry.item);
}

export function groupItemsByTimeline(items: MediaItem[]): TimelineYearGroup[] {
  const years: TimelineYearGroup[] = [];
  const yearMap = new Map<number | "unknown", TimelineYearGroup>();
  const monthMaps = new Map<TimelineYearGroup, Map<string, TimelineMonthGroup>>();

  for (const item of sortItemsByTimeline(items)) {
    const date = timelineDate(item);
    const year = date ? date.getFullYear() : null;
    const month = date ? date.getMonth() + 1 : null;
    const yearKey: number | "unknown" = year ?? "unknown";

    let yearGroup = yearMap.get(yearKey);
    if (!yearGroup) {
      yearGroup = { year, count: 0, months: [] };
      yearMap.set(yearKey, yearGroup);
      monthMaps.set(yearGroup, new Map());
      years.push(yearGroup);
    }
    yearGroup.count++;

    const key = year !== null && month !== null ? timelineMonthKey(year, month) : "undated";
    const months = monthMaps.get(yearGroup)!;
    let monthGroup = months.get(key);
    if (!monthGroup) {
      monthGroup = { key, year, month, items: [] };
      months.set(key, monthGroup);
      yearGroup.months.push(monthGroup);
    }
    monthGroup.items.push(item);
  }

  return years;
}

export function hasTimelineMonth(items: MediaItem[], year: number, month: number): boolean {
  return items.some((item) => {
    const date = timelineDate(item);
    return date !== null && date.getFullYear() === year && date.getMonth() + 1 === month;
  });
}

/** Buckets derived from loaded items, used until the full summary arrives. */
export function bucketsFromItems(items: MediaItem[]): TimelineBucket[] {
  const counts = new Map<string, TimelineBucket>();
  for (const item of items) {
    const date = timelineDate(item);
    if (!date) continue;
    const year = date.getFullYear();
    const month = date.getMonth() + 1;
    const key = timelineMonthKey(year, month);
    const bucket = counts.get(key);
    if (bucket) bucket.count++;
    else counts.set(key, { year, month, count: 1 });
  }
  return [...counts.values()].sort((a, b) => b.year - a.year || b.month - a.month);
}

/** Collapse a flat bucket list into descending years with descending months. */
export function groupBucketsByYear(buckets: TimelineBucket[]): TimelineYearBuckets[] {
  const counts = new Map<string, TimelineBucket>();
  for (const bucket of buckets) {
    if (!Number.isFinite(bucket.year) || !Number.isFinite(bucket.month)) continue;
    const key = timelineMonthKey(bucket.year, bucket.month);
    const existing = counts.get(key);
    if (existing) existing.count += bucket.count;
    else counts.set(key, { ...bucket });
  }

  const years = new Map<number, TimelineYearBuckets>();
  for (const bucket of [...counts.values()].sort((a, b) => b.year - a.year || b.month - a.month)) {
    let year = years.get(bucket.year);
    if (!year) {
      year = { year: bucket.year, count: 0, months: [] };
      years.set(bucket.year, year);
    }
    year.count += bucket.count;
    year.months.push({ month: bucket.month, count: bucket.count });
  }
  return [...years.values()];
}
