import type { MediaSort } from "../types";

export const MEDIA_SORT_OPTIONS: { value: MediaSort; label: string }[] = [
  { value: "timeline", label: "Capture date" },
  { value: "newest", label: "Newest first" },
  { value: "oldest", label: "Oldest first" },
  { value: "title", label: "Title A–Z" },
  { value: "largest", label: "Largest first" },
  { value: "smallest", label: "Smallest first" },
];

export function normalizeMediaSort(raw: string | null | undefined): MediaSort {
  switch (raw) {
    case "newest":
    case "oldest":
    case "title":
    case "largest":
    case "smallest":
    case "timeline":
      return raw;
    default:
      return "timeline";
  }
}
