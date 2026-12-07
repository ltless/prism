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

  it("library stays inactive inside a folder or a view", () => {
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