import { describe, expect, it } from "vitest";
import { isNavActive } from "../navActive";

describe("isNavActive", () => {
  it("library is active only on plain /dashboard", () => {
    expect(isNavActive({
      itemPath: "/dashboard",
      pathname: "/dashboard",
      viewParam: null,
      activeFolderId: null,
    })).toBe(true);
  });

  it("library stays active for its in-page modes but not inside a folder", () => {
    expect(isNavActive({
      itemPath: "/dashboard",
      pathname: "/dashboard",
      viewParam: null,
      activeFolderId: "abc",
    })).toBe(false);
    expect(isNavActive({
      itemPath: "/dashboard",
      pathname: "/dashboard",
      viewParam: "recent",
      activeFolderId: null,
    })).toBe(true);
    expect(isNavActive({
      itemPath: "/dashboard",
      pathname: "/dashboard",
      viewParam: "timeline",
      activeFolderId: null,
    })).toBe(true);
    expect(isNavActive({
      itemPath: "/dashboard",
      pathname: "/dashboard",
      viewParam: "timeline",
      activeFolderId: "abc",
    })).toBe(false);
    expect(isNavActive({
      itemPath: "/dashboard",
      pathname: "/dashboard",
      viewParam: "unknown",
      activeFolderId: null,
    })).toBe(false);
  });

  it("recent matches only its query", () => {
    expect(isNavActive({
      itemPath: "/dashboard?v=recent",
      pathname: "/dashboard",
      viewParam: "recent",
      activeFolderId: null,
    })).toBe(true);
    expect(isNavActive({
      itemPath: "/dashboard?v=recent",
      pathname: "/dashboard",
      viewParam: "favorite",
      activeFolderId: null,
    })).toBe(false);
  });

  it("timeline query still matches generic query nav while keeping library active", () => {
    expect(isNavActive({
      itemPath: "/dashboard?v=timeline",
      pathname: "/dashboard",
      viewParam: "timeline",
      activeFolderId: null,
    })).toBe(true);
    expect(isNavActive({
      itemPath: "/dashboard?v=timeline",
      pathname: "/dashboard",
      viewParam: "recent",
      activeFolderId: null,
    })).toBe(false);
    expect(isNavActive({
      itemPath: "/dashboard",
      pathname: "/dashboard",
      viewParam: "timeline",
      activeFolderId: null,
    })).toBe(true);
  });

  it("non-query paths match only their own pathname", () => {
    expect(isNavActive({
      itemPath: "/dashboard/vault",
      pathname: "/dashboard/vault",
      viewParam: null,
      activeFolderId: null,
    })).toBe(true);
    expect(isNavActive({
      itemPath: "/dashboard/vault",
      pathname: "/dashboard",
      viewParam: null,
      activeFolderId: null,
    })).toBe(false);
  });
});