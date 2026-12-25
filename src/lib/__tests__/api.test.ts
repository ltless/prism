import { describe, it, expect, vi, beforeEach, afterEach } from "vitest";
import { z } from "zod";

const cookieSet = vi.fn();

vi.mock("next/headers", () => ({
  cookies: vi.fn(async () => ({ get: () => undefined, set: cookieSet, delete: vi.fn() })),
}));

import { goFetch, mirrorVaultCookie } from "@/lib/api";
import {
  ApiSchemaError,
  validateApiResponse,
  mediaListSchema,
  similarResponseSchema,
  meResponseSchema,
  folderListSchema,
  userProfileSchema,
  storageUsageSchema,
  storageDefaultSchema,
  configSchema,
  systemStatsSchema,
  logListSchema,
} from "@/lib/apiSchemas";

const realFetch = global.fetch;

beforeEach(() => {
  cookieSet.mockClear();
  vi.stubGlobal(
    "fetch",
    vi.fn(async () =>
      new Response(JSON.stringify({ foo: "bar" }), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      }),
    ),
  );
});

afterEach(() => {
  vi.stubGlobal("fetch", realFetch);
  vi.unstubAllGlobals();
});

describe("goFetch schema validation (F10)", () => {
  const listSchema = z.object({ items: z.array(z.object({ id: z.string() })), total: z.number() });

  it("returns the parsed body when it matches the schema", async () => {
    (global.fetch as ReturnType<typeof vi.fn>).mockResolvedValueOnce(
      new Response(JSON.stringify({ items: [{ id: "a" }], total: 1 }), { status: 200 }),
    );
    const res = await goFetch("/api/v1/media", undefined, listSchema);
    expect(res).toEqual({ items: [{ id: "a" }], total: 1 });
  });

  it("throws ApiSchemaError when the response shape drifts", async () => {
    // body has no items/total — e.g. Go returned an error object with 200
    await expect(goFetch("/api/v1/media", undefined, listSchema)).rejects.toThrow(ApiSchemaError);
  });

  it("keeps the old cast behavior when no schema is given", async () => {
    const res = await goFetch<{ foo: string }>("/api/v1/media");
    expect(res.foo).toBe("bar");
  });
});

describe("validateApiResponse", () => {
  it("reports the offending field in the error message", () => {
    expect(() =>
      validateApiResponse("/api/v1/auth/me", meResponseSchema, { id: 1, username: "u", role: "admin" }),
    ).toThrow(/id/);
  });

  it("accepts a well-formed media list", () => {
    const ok = validateApiResponse("/api/v1/media", mediaListSchema, {
      items: [{ id: "1", title: "t", filePath: "a.jpg", mimeType: "image/jpeg", size: 1, width: null, height: null, hash: "h" }],
      total: 1,
    });
    expect(ok.total).toBe(1);
  });

  it("validates similar responses and preserves similarity scores", () => {
    const ok = validateApiResponse("/api/v1/media/m1/similar", similarResponseSchema, {
      items: [{
        id: "2",
        title: "Related",
        filePath: "r.jpg",
        mimeType: "image/jpeg",
        size: 1,
        width: null,
        height: null,
        hash: "h",
        similarity: 0.87,
      }],
      total: 1,
    });
    expect(ok.total).toBe(1);
    expect(ok.items[0].similarity).toBe(0.87);
    // Go nil slices encode as null; schemas normalize them to [].
    expect(validateApiResponse("/api/v1/media/m1/similar", similarResponseSchema, { items: null, total: 0 })).toEqual({
      items: [],
      total: 0,
    });
    expect(() =>
      validateApiResponse("/api/v1/media/m1/similar", similarResponseSchema, { items: "nope", total: 0 }),
    ).toThrow(ApiSchemaError);
  });

  it("validates folder lists and rejects malformed items", () => {
    const ok = validateApiResponse("/api/v1/folders", folderListSchema, {
      items: [
        { id: "f1", name: "Photos", color: "zinc", folder_type: "regular", parent_id: null, created_at: 1 },
      ],
    });
    expect(ok.items[0].name).toBe("Photos");
    // Go nil slices encode as null; schemas normalize them to [].
    expect(validateApiResponse("/api/v1/folders", folderListSchema, { items: null })).toEqual({ items: [] });
    expect(() =>
      validateApiResponse("/api/v1/folders", folderListSchema, { items: [{ name: "missing id" }] }),
    ).toThrow(ApiSchemaError);
  });

  it("validates user profile, storage usage and config defaults", () => {
    const profile = validateApiResponse("/api/v1/users/me", userProfileSchema, {
      id: "u1",
      username: "alice",
      role: "user",
      image: null,
      cover_image: null,
      has_completed_setup: true,
      storage_limit: null,
      preferences: null,
      created_at: "2026-01-01T00:00:00Z",
    });
    expect(profile.username).toBe("alice");
    const usage = validateApiResponse("/api/v1/users/me/storage-usage", storageUsageSchema, {
      usage_bytes: 10,
      image_bytes: 4,
      video_bytes: 6,
    });
    expect(usage.usage_bytes).toBe(10);
    const def = validateApiResponse("/api/v1/config/storage-default", storageDefaultSchema, {
      storage_default_bytes: null,
    });
    expect(def.storage_default_bytes).toBeNull();
    expect(validateApiResponse("/api/v1/config", configSchema, {})).toEqual({});
  });

  it("validates system stats and logs", () => {
    const stats = validateApiResponse("/api/v1/system/stats", systemStatsSchema, {
      cpu: 12,
      ram: 34,
      ramText: "1.0/2.0GB",
    });
    expect(stats.cpu).toBe(12);
    const logs = validateApiResponse("/api/v1/system/logs", logListSchema, {
      items: [{ id: 1, level: "info", message: "hi", meta: null, source: null, timestamp: "2026-01-01T00:00:00Z" }],
      total: 1,
    });
    expect(logs.items[0].message).toBe("hi");
    expect(() =>
      validateApiResponse("/api/v1/system/stats", systemStatsSchema, { cpu: "bad", ram: 0, ramText: "" }),
    ).toThrow(ApiSchemaError);
  });
});

describe("mirrorVaultCookie", () => {
  const COOKIE = "vault_token=tok123; Path=/; HttpOnly; Max-Age=900";

  it("sets Secure in production", async () => {
    vi.stubEnv("NODE_ENV", "production");
    try {
      await mirrorVaultCookie(COOKIE);
    } finally {
      vi.unstubAllEnvs();
    }
    expect(cookieSet).toHaveBeenCalledWith(
      "vault_token",
      "tok123",
      expect.objectContaining({ httpOnly: true, secure: true, sameSite: "lax" }),
    );
  });

  it("omits Secure outside production (dev over http)", async () => {
    await mirrorVaultCookie(COOKIE);
    expect(cookieSet).toHaveBeenCalledWith(
      "vault_token",
      "tok123",
      expect.objectContaining({ httpOnly: true, secure: false }),
    );
  });
});
