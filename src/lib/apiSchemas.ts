import { z } from "zod";

/**
 * Runtime response schemas for the highest-value API boundaries (F10).
 *
 * goFetch/goFetchUpload cast `res.json() as Promise<T>` — a type-level
 * assertion with zero runtime guarantee. These schemas make drift fail loudly
 * at the boundary instead of as an `undefined` crash three components away.
 *
 * Schemas are deliberately loose (looseObject, nullable optionals): they
 * assert the fields the UI actually reads, not the full backend contract, so
 * additive backend changes don't break the client.
 *
 * Coverage spans auth session (/auth/me), media list/item/upload, folders,
 * users/profile, config/system settings and system stats/logs.
 */

export class ApiSchemaError extends Error {
  constructor(
    public readonly path: string,
    public readonly issues: z.ZodIssue[],
  ) {
    super(
      `Unexpected response shape from ${path}: ${issues
        .map((i) => `${i.path.join(".") || "(root)"}: ${i.message}`)
        .join("; ")}`,
    );
    this.name = "ApiSchemaError";
  }
}

/** Validate a parsed JSON body against a schema, or throw ApiSchemaError. */
export function validateApiResponse<T>(
  path: string,
  schema: z.ZodType<T>,
  data: unknown,
): T {
  const result = schema.safeParse(data);
  if (!result.success) {
    throw new ApiSchemaError(path, result.error.issues);
  }
  return result.data;
}

export const meResponseSchema = z.object({
  id: z.string(),
  username: z.string(),
  role: z.string(),
  image: z.string().nullable().optional(),
  cover_image: z.string().nullable().optional(),
  has_completed_setup: z.boolean().optional(),
});

export const mediaItemSchema = z.looseObject({
  id: z.string(),
  title: z.string(),
  filePath: z.string(),
  mimeType: z.string(),
  size: z.number(),
  width: z.number().nullable(),
  height: z.number().nullable(),
  hash: z.string(),
  isFavorite: z.boolean().optional(),
  isTrash: z.boolean().optional(),
  isVault: z.boolean().nullable().optional(),
  folderId: z.string().nullable().optional(),
  capturedAt: z.number().nullable().optional(),
  updatedAt: z.number().nullable().optional(),
  createdAt: z.number().nullable().optional(),
  duration: z.number().nullable().optional(),
  transcodeStatus: z.string().nullable().optional(),
  similarity: z.number().optional(),
});

export const mediaListSchema = z.object({
  // Go's nil slice encodes as null; normalize both to an empty array.
  items: z.array(mediaItemSchema).nullable().transform((items) => items ?? []),
  total: z.number(),
});

/** GET /api/v1/media/:id/similar — items carry `similarity` (0..1). */
export const similarResponseSchema = z.object({
  items: z.array(mediaItemSchema).nullable().transform((items) => items ?? []),
  total: z.number(),
});

export const personSchema = z.looseObject({
  id: z.string(),
  name: z.string(),
  faceCount: z.number(),
  photoCount: z.number(),
  coverFaceId: z.string().nullable().optional(),
});

export const peopleListSchema = z.object({
  items: z.array(personSchema).nullable().transform((items) => items ?? []),
  total: z.number(),
  page: z.number().optional(),
  limit: z.number().optional(),
  hasMore: z.boolean().optional(),
});

/** GET /api/v1/people/:id - person summary plus their media items. */
export const personDetailSchema = z.object({
  id: z.string(),
  name: z.string(),
  faceCount: z.number(),
  photoCount: z.number(),
  coverFaceId: z.string().nullable().optional(),
  items: z.array(mediaItemSchema).nullable().transform((items) => items ?? []),
  total: z.number(),
  page: z.number().optional(),
  limit: z.number().optional(),
  hasMore: z.boolean().optional(),
});

/** POST /api/v1/people/:id/split - new person id and whether the source vanished. */
export const personSplitResponseSchema = z.object({
  success: z.boolean(),
  personId: z.string(),
  sourceDeleted: z.boolean(),
});

/** POST /api/v1/people/:id/remove - whether the source person became empty. */
export const personRemoveResponseSchema = z.object({
  success: z.boolean(),
  sourceDeleted: z.boolean(),
});

/** GET /api/v1/people/:id/merge-candidates - similar people ranked by centroid. */
export const personMergeCandidatesSchema = z.object({
  items: z
    .array(
      personSchema.extend({
        similarity: z.number(),
        clusterMatch: z.boolean().optional(),
      }),
    )
    .nullable()
    .transform((items) => items ?? []),
});

/** POST /api/v1/people/:id/move-media - move a photo to another existing person. */
export const personMoveMediaResponseSchema = z.object({
  success: z.boolean(),
  sourceDeleted: z.boolean(),
  targetId: z.string(),
});

export const timelineBucketSchema = z.object({
  year: z.number().int(),
  month: z.number().int().min(1).max(12),
  count: z.number().int(),
});

export const timelineSummarySchema = z.object({
  timeline: z
    .array(timelineBucketSchema)
    .nullable()
    .optional()
    .transform((buckets) => buckets ?? []),
});

export const uploadResponseSchema = z.looseObject({
  success: z.boolean(),
  isDuplicate: z.boolean().optional(),
  mediaId: z.string().optional(),
  transcodeStatus: z.string().optional(),
});

/** Generic `{ success: boolean }` mutation acknowledgement. */
export const successResponseSchema = z.looseObject({
  success: z.boolean(),
});

export const folderItemSchema = z.looseObject({
  id: z.string(),
  name: z.string(),
  color: z.string(),
  folder_type: z.string(),
  parent_id: z.string().nullable(),
  filter_query: z.string().nullable().optional(),
  created_at: z.number(),
  updated_at: z.number().optional(),
});

export const folderListSchema = z.object({
  // Go's nil slice encodes as null; normalize both to an empty array.
  items: z.array(folderItemSchema).nullable().transform((items) => items ?? []),
});

export const userProfileSchema = z.looseObject({
  id: z.string(),
  username: z.string(),
  role: z.string(),
  image: z.string().nullable().optional(),
  cover_image: z.string().nullable().optional(),
  has_completed_setup: z.boolean().optional(),
  storage_limit: z.number().nullable(),
  preferences: z.string().nullable().optional(),
  created_at: z.string().optional(),
});

export const storageUsageSchema = z.looseObject({
  usage_bytes: z.number(),
  image_bytes: z.number(),
  video_bytes: z.number(),
});

export const storageDefaultSchema = z.looseObject({
  storage_default_bytes: z.number().nullable(),
});

export const profileImageResponseSchema = z.looseObject({
  path: z.string(),
});

export const vaultPinVerifySchema = z.looseObject({
  valid: z.boolean(),
});

export const vaultPinStatusSchema = z.looseObject({
  enabled: z.boolean(),
});

export const configSchema = z.looseObject({
  theme: z.string().optional(),
});

export const systemStatsSchema = z.looseObject({
  cpu: z.number(),
  ram: z.number(),
  ramText: z.string(),
});

export const logEntrySchema = z.looseObject({
  id: z.number(),
  level: z.string(),
  message: z.string(),
  meta: z.string().nullable().optional(),
  source: z.string().nullable().optional(),
  timestamp: z.string(),
});

export const logListSchema = z.object({
  items: z.array(logEntrySchema),
  total: z.number(),
});

export const createLogResponseSchema = z.looseObject({
  ok: z.boolean(),
});
