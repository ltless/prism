import MediaLibraryClient from "@/features/media/components/MediaLibraryClient";
import { normalizeMediaSort } from "@/features/media/utils/sort";
import { auth } from "@/auth";
import { goFetch } from "@/lib/api";
import { mapMedia, type GoMedia } from "@/types/goApi";
import { getDashboardFolders } from "./folders";

type PageProps = {
  searchParams: Promise<{ f?: string; page?: string; v?: string; sort?: string }>;
};

type DashboardResponse = {
  items: GoMedia[];
  total: number;
  folderCounts: Record<string, number>;
  nextCursor?: string;
};

export default async function DashboardPage({ searchParams }: PageProps) {
  const session = await auth();
  if (!session?.user?.id) return null;

  const sp = await searchParams;
  const view = sp.v ?? null;
  const sort = normalizeMediaSort(sp.sort);
  const isFav = view === "favorite";
  const timelineView = view === "timeline";
  // Timeline is the whole library at root; a stray folder param must not scope it.
  const activeFolderId = timelineView ? null : sp.f ?? null;
  // Root Library spans every folder; folder/favorite views keep their scope.
  const allFoldersScope = timelineView || (!activeFolderId && !view);

  const params = new URLSearchParams({
    dedup: "true",
    page: "1",
    limit: "200",
    sort,
  });
  if (allFoldersScope) params.set("all_folders", "true");
  else if (activeFolderId) params.set("folder_id", activeFolderId);
  if (isFav) params.set("is_favorite", "true");

  const [dashRes, allFolders] = await Promise.all([
    goFetch<DashboardResponse>(`/api/v1/media/dashboard?${params}`),
    getDashboardFolders(),
  ]);

  const smartFilter = allFolders.find(f => f.id === activeFolderId)?.smartFilter;

  let itemsRes = dashRes;
  let smartFilterUsed: { categories: string[]; minScore: number } | null = null;
  if (smartFilter) {
    smartFilterUsed = smartFilter;
    const smartParams = new URLSearchParams({
      smart: "true",
      minScore: String(smartFilter.minScore),
      categories: smartFilter.categories.join(","),
      page: "1",
      limit: "200",
      sort,
    });
    itemsRes = await goFetch<DashboardResponse>(`/api/v1/media/dashboard?${smartParams}`);
  }

  return (
    <MediaLibraryClient
      initialItems={(itemsRes.items ?? []).map(mapMedia)}
      total={itemsRes.total ?? 0}
      initialCursor={itemsRes.nextCursor ?? ""}
      initialFolderId={timelineView ? null : activeFolderId}
      initialFavorite={isFav}
      initialSmartFilter={smartFilterUsed}
      folders={allFolders}
    />
  );
}
