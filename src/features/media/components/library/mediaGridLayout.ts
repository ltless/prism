// 5 photos per row from lg up. Capped there on purpose — no 2xl bump to 6.
export const MEDIA_GRID_CLASS = "grid grid-cols-2 md:grid-cols-3 lg:grid-cols-5 gap-4";
export const MEDIA_GRID_GAP = 16;

// Must mirror MEDIA_GRID_CLASS — the virtualizer slices rows by this count,
// so a mismatch here stacks rows even though the CSS looks right.
export const COL_QUERIES: [string, number][] = [
  ["(min-width: 1024px)", 5],
  ["(min-width: 768px)", 3],
];

// Shared by the flat grid and the timeline grid so both virtualizers space
// rows identically. Mirrors the 4/5 card frame + p-1.5 shell in MediaCard.
export function getMediaRowHeight(containerWidth: number, cols: number): number {
  const w = containerWidth || 800;
  const cellSize = (w - MEDIA_GRID_GAP * (cols - 1)) / cols;
  const frame = (cellSize - 12) * 1.25 + 12;
  return frame + MEDIA_GRID_GAP;
}
