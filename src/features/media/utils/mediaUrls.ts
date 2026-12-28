// Single source for media/face URLs so query params (thumb=1, revision) do
// not drift between components.
export function fileUrl(filePath: string): string {
  return `/api/v1/media/files/${filePath}`;
}

export function thumbUrl(filePath: string, revision?: number): string {
  const base = `${fileUrl(filePath)}?thumb=1`;
  return revision ? `${base}&r=${revision}` : base;
}

export function faceCropUrl(faceId: string): string {
  return `/api/v1/people/faces/${encodeURIComponent(faceId)}/crop`;
}
