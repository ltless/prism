import { DuplicateList, DuplicateGroup } from "../../../features/media/components/DuplicateList";
import { goFetch } from "@/lib/api";
import { getDashboardFolders } from "../folders";

type DuplicatesResponse = { groups: DuplicateGroup[] };

export default async function DuplicatesPage() {
  const [dupRes, folders] = await Promise.all([
    goFetch<DuplicatesResponse>("/api/v1/media/duplicates"),
    getDashboardFolders(),
  ]);

  const folderMap: Record<string, string> = {};
  for (const f of folders) {
    folderMap[f.id] = f.name;
  }

  return (
    <main className="flex-1 flex flex-col min-w-0 overflow-hidden">
      <div className="flex-1 overflow-y-auto pt-12 pb-mobile-nav md:pb-0">
        <div className="px-4 md:px-8 mb-6">
          <h1 className="text-xl font-semibold text-main-text">Duplicates</h1>
        </div>
        <DuplicateList groups={dupRes.groups ?? []} folderMap={folderMap} />
      </div>
    </main>
  );
}
