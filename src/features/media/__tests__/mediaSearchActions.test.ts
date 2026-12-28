import { describe, it, expect, vi, beforeEach } from "vitest";
import { fetchLibraryPageAction, fetchTimelineBucketsAction, searchMediaAction } from "../services/mediaSearch";
import { goFetch } from "@/lib/api";

vi.mock("@/lib/api", () => ({
  goFetch: vi.fn(),
}));

const mockedGoFetch = vi.mocked(goFetch);

beforeEach(() => { vi.clearAllMocks(); });

describe("fetchLibraryPageAction", () => {
  it("requests the dashboard endpoint with page and limit 200", async () => {
    mockedGoFetch.mockResolvedValueOnce({ items: [], total: 0 });
    const result = await fetchLibraryPageAction(null, false, null, 2);
    expect(result).toEqual({ success: true, items: [], total: 0, nextCursor: "" });
    expect(mockedGoFetch).toHaveBeenCalledWith("/api/v1/media/dashboard?page=2&limit=200",);
  });

  it("passes folder, favorite and smart params", async () => {
    mockedGoFetch.mockResolvedValueOnce({ items: [], total: 0 });
    await fetchLibraryPageAction(
      "folder-1",
      true,
      { categories: ["nature"], minScore: 0.5 },
      3,
    );
    const url = mockedGoFetch.mock.calls[0][0] as string;
    expect(url).toContain("folder_id=folder-1");
    expect(url).toContain("is_favorite=true");
    expect(url).toContain("smart=true");
    expect(url).toContain("categories=nature");
    expect(url).toContain("minScore=0.5");
    expect(url).toContain("page=3");
  });

  it("parses string metadata like the search action", async () => {
    mockedGoFetch.mockResolvedValueOnce({
      items: [{ id: "m1", metadata: '{"make":"Canon"}' }],
      total: 1,
    });
    const result = await fetchLibraryPageAction(null, false, null, 1);
    expect(result.success).toBe(true);
    if (result.success) {
      expect((result.items[0] as { metadata?: unknown }).metadata).toEqual({ make: "Canon" });
    }
  });

  it("requests timeline ordering and all folders when requested", async () => {
    mockedGoFetch.mockResolvedValueOnce({ items: [], total: 0 });
    await fetchLibraryPageAction("folder-1", false, null, 2, {
      timeline: true,
      allFolders: true,
    });
    const url = mockedGoFetch.mock.calls[0][0] as string;
    expect(url).toContain("page=2");
    expect(url).toContain("limit=200");
    expect(url).toContain("sort=timeline");
    expect(url).toContain("all_folders=true");
    expect(url).not.toContain("folder_id=");
  });

  it("returns error when the fetch fails", async () => {
    mockedGoFetch.mockRejectedValueOnce(new Error("boom"));
    const result = await fetchLibraryPageAction(null, false, null, 1);
    expect(result.success).toBe(false);
  });

  it("sends cursor and returns nextCursor for keyset paging", async () => {
    mockedGoFetch.mockResolvedValueOnce({ items: [], total: 10, nextCursor: "abc" });
    const result = await fetchLibraryPageAction(null, false, null, 2, { cursor: "prev" });
    expect(result).toEqual({ success: true, items: [], total: 10, nextCursor: "abc" });
    const url = mockedGoFetch.mock.calls[0][0] as string;
    expect(url).toContain("cursor=prev");
  });
});

describe("fetchTimelineBucketsAction", () => {
  it("requests the summary with the browser timezone and scope", async () => {
    mockedGoFetch.mockResolvedValueOnce({
      timeline: [{ year: 2024, month: 2, count: 3 }],
    });
    const result = await fetchTimelineBucketsAction(
      null,
      true,
      { categories: ["nature"], minScore: 0.5 },
      true,
      "Asia/Jakarta",
    );
    expect(result).toEqual({
      success: true,
      buckets: [{ year: 2024, month: 2, count: 3 }],
    });
    const url = mockedGoFetch.mock.calls[0][0] as string;
    expect(url).toContain("sort=timeline");
    expect(url).toContain("summary=true");
    expect(url).toContain("tz=Asia%2FJakarta");
    expect(url).toContain("all_folders=true");
    expect(url).toContain("is_favorite=true");
    expect(url).toContain("smart=true");
    expect(url).toContain("categories=nature");
    expect(url).toContain("minScore=0.5");
  });

  it("falls back to UTC for an invalid timezone value", async () => {
    mockedGoFetch.mockResolvedValueOnce({ timeline: null });
    const result = await fetchTimelineBucketsAction(null, false, null, false, "bad zone!");
    expect(result).toEqual({ success: true, buckets: [] });
    const url = mockedGoFetch.mock.calls[0][0] as string;
    expect(url).toContain("tz=UTC");
  });
});

describe("searchMediaAction", () => {
  it("still calls the search endpoint", async () => {
    mockedGoFetch.mockResolvedValueOnce({ items: [], total: 0 });
    const result = await searchMediaAction("cat", null);
    expect(result).toEqual({ success: true, items: [], total: 0, query: "cat", mode: "keyword" });
    expect(mockedGoFetch).toHaveBeenCalledWith("/api/v1/media/search?q=cat",);
  });

  it("sends mode=name when searching by file name", async () => {
    mockedGoFetch.mockResolvedValueOnce({ items: [], total: 0 });
    await searchMediaAction("cat", null, { mode: "name" });
    expect(mockedGoFetch).toHaveBeenCalledWith("/api/v1/media/search?q=cat&mode=name",);
  });

  it("sends date_field=uploaded only when requested", async () => {
    mockedGoFetch.mockResolvedValueOnce({ items: [], total: 0 });
    await searchMediaAction("cat", null, { dateField: "uploaded" });
    expect(mockedGoFetch).toHaveBeenCalledWith("/api/v1/media/search?q=cat&date_field=uploaded");

    mockedGoFetch.mockResolvedValueOnce({ items: [], total: 0 });
    await searchMediaAction("cat", null, { dateField: "captured" });
    expect(mockedGoFetch).toHaveBeenCalledWith("/api/v1/media/search?q=cat");
  });
});
