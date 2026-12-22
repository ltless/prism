import { describe, expect, it } from "vitest";
import type { MediaItem } from "../../types";
import {
  bucketsFromItems,
  groupBucketsByYear,
  groupItemsByTimeline,
  hasTimelineMonth,
  sortItemsByTimeline,
  timelineDate,
  timelineMonthKey,
} from "../timeline";

function media(
  id: string,
  dates: { capturedAt?: Date | null; createdAt?: Date | null } = {},
): MediaItem {
  return {
    id,
    title: id,
    filePath: `/media/${id}.jpg`,
    mimeType: "image/jpeg",
    size: 100,
    width: 100,
    height: 100,
    hash: id,
    capturedAt: dates.capturedAt ?? null,
    createdAt: dates.createdAt ?? null,
  };
}

describe("timeline utils", () => {
  it("prefers capturedAt and falls back to createdAt", () => {
    const captured = new Date(2024, 0, 15, 10);
    const created = new Date(2024, 5, 1, 10);
    expect(timelineDate(media("a", { capturedAt: captured, createdAt: created }))).toEqual(captured);
    expect(timelineDate(media("b", { createdAt: created }))).toEqual(created);
    expect(timelineDate(media("c"))).toBeNull();
    expect(timelineDate(media("d", { createdAt: new Date(0) }))).toBeNull();
  });

  it("sorts newest effective date first and keeps undated items last", () => {
    const sorted = sortItemsByTimeline([
      media("none"),
      media("old", { capturedAt: new Date(2023, 5, 1) }),
      media("fallback", { createdAt: new Date(2024, 1, 1) }),
      media("new", { capturedAt: new Date(2024, 10, 1) }),
    ]);
    expect(sorted.map((item) => item.id)).toEqual(["new", "fallback", "old", "none"]);
  });

  it("groups by descending year and month with undated at the end", () => {
    const groups = groupItemsByTimeline([
      media("jan", { capturedAt: new Date(2024, 0, 10) }),
      media("mar", { capturedAt: new Date(2024, 2, 5) }),
      media("dec", { createdAt: new Date(2023, 11, 20) }),
      media("undated"),
    ]);

    expect(groups.map((group) => group.year)).toEqual([2024, 2023, null]);
    expect(groups[0].count).toBe(2);
    expect(groups[0].months.map((month) => month.key)).toEqual(["2024-03", "2024-01"]);
    expect(groups[0].months[0].items.map((item) => item.id)).toEqual(["mar"]);
    expect(groups[1].months[0].key).toBe("2023-12");
    expect(groups[2].months[0].key).toBe("undated");
    expect(groups[2].count).toBe(1);
  });

  it("builds month keys and detects loaded months", () => {
    const items = [media("a", { capturedAt: new Date(2024, 1, 10) })];
    expect(timelineMonthKey(2024, 2)).toBe("2024-02");
    expect(hasTimelineMonth(items, 2024, 2)).toBe(true);
    expect(hasTimelineMonth(items, 2024, 3)).toBe(false);
  });

  it("derives buckets from loaded items and collapses them by year", () => {
    const buckets = bucketsFromItems([
      media("a", { capturedAt: new Date(2024, 0, 1) }),
      media("b", { capturedAt: new Date(2024, 0, 2) }),
      media("c", { capturedAt: new Date(2023, 11, 1) }),
      media("none"),
    ]);
    expect(buckets).toEqual([
      { year: 2024, month: 1, count: 2 },
      { year: 2023, month: 12, count: 1 },
    ]);

    expect(groupBucketsByYear([...buckets, { year: 2024, month: 1, count: 1 }])).toEqual([
      {
        year: 2024,
        count: 3,
        months: [{ month: 1, count: 3 }],
      },
      {
        year: 2023,
        count: 1,
        months: [{ month: 12, count: 1 }],
      },
    ]);
  });
});
