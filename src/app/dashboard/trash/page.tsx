import TrashLibrary from "@/features/media/components/TrashLibrary";
import type { MediaItem } from "@/features/media/types";
import { goFetch } from "@/lib/api";
import { mediaListSchema } from "@/lib/apiSchemas";
import { getDashboardFolders } from "../folders";

export default async function TrashPage() {
  const [res, folders] = await Promise.all([
    goFetch("/api/v1/media?trash=true&limit=200", undefined, mediaListSchema),
    getDashboardFolders(),
  ]);

  // Runtime-validated core fields; cast only narrows the zod passthrough type.
  return <TrashLibrary initialItems={(res.items ?? []) as MediaItem[]} folders={folders} />;
}