export interface MediaMetadata {
  // Visual
  palette?: string[];
  faceCount?: number;

  // EXIF (camera info)
  make?: string;
  model?: string;
  lens?: string;
  software?: string;
  exposure?: string;
  f_number?: number;
  iso?: number;
  focal_length?: number;
  flash?: number;
  white_balance?: number;
  metering_mode?: number;
  exposure_program?: number;
  color_space?: number;

  // EXIF location
  lat?: number;
  lng?: number;

  // Video
  codec?: string;

  // Internal timestamps
  updatedAt?: string;
}

export interface MediaTag {
  tag: string;
  score: number;
  category: string;
}

export interface MediaItem {
  id: string;
  title: string;
  filePath: string;
  mimeType: string;
  size: number;
  width: number | null;
  height: number | null;
  hash: string;
  isFavorite?: boolean;
  isTrash?: boolean;
  isVault?: boolean | null;
  folderId?: string | null;
  capturedAt?: Date | null;
  updatedAt?: Date | null;
  createdAt?: Date | null;
  metadata?: MediaMetadata;
  duration?: number | null;
  transcodeStatus?: string | null;
  tags?: MediaTag[];
  /** Cosine similarity vs. the source photo (only set on /similar results). */
  similarity?: number;
}

export interface PersonSummary {
  id: string;
  name: string;
  faceCount: number;
  photoCount: number;
  coverFaceId?: string | null;
}

export interface PersonMergeCandidate extends PersonSummary {
  similarity: number;
  clusterMatch?: boolean;
}

export interface PersonDetail extends PersonSummary {
  items: MediaItem[];
  total: number;
  page?: number;
  limit?: number;
  hasMore?: boolean;
}

export const PEOPLE_PAGE_SIZE = 60;

export type MediaSort = "timeline" | "newest" | "oldest" | "title" | "largest" | "smallest";

export interface SmartFolderFilter {
  categories: string[];
  minScore: number;
}

export interface Folder {
  id: string;
  name: string;
  color?: string | null;
  parentId?: string | null;
  createdAt?: Date | null;
  folderType?: "regular" | "smart";
  smartFilter?: SmartFolderFilter;
}
