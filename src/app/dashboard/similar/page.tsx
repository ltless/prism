import { SimilarView } from "@/features/media/components/SimilarView";
import type { MediaItem } from "@/features/media/types";
import { goFetch } from "@/lib/api";
import { mediaItemSchema, similarResponseSchema } from "@/lib/apiSchemas";
import { mapMedia, type GoMedia } from "@/types/goApi";
import { getDashboardFolders } from "../folders";

type PageProps = {
  searchParams: Promise<{ id?: string }>;
};

export default async function SimilarPage({ searchParams }: PageProps) {
  const sp = await searchParams;
  const id = typeof sp.id === "string" ? sp.id.trim() : "";
  const folders = await getDashboardFolders();

  if (!id) {
    return <SimilarView source={null} items={[]} folders={folders} />;
  }

  const encoded = encodeURIComponent(id);
  let source: MediaItem | null = null;
  let items: MediaItem[] = [];
  let notFound = false;
  try {
    const [sourceRes, similarRes] = await Promise.all([
      goFetch(`/api/v1/media/${encoded}`, undefined, mediaItemSchema),
      goFetch(`/api/v1/media/${encoded}/similar?limit=40`, undefined, similarResponseSchema),
    ]);
    source = mapMedia(sourceRes as unknown as GoMedia);
    items = (similarRes.items ?? []).map((item) => mapMedia(item as unknown as GoMedia));
  } catch {
    // Missing source, locked vault item or similar lookup failure all land on
    // the same friendly empty state rather than a server error page.
    notFound = true;
  }

  if (!source) {
    return <SimilarView source={null} items={[]} folders={folders} notFound={notFound} />;
  }
  return <SimilarView key={source.id} source={source} items={items} folders={folders} />;
}
