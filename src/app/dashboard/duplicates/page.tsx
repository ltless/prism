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
      <div className="flex-1 overflow-y-auto pb-mobile-nav pt-20 md:pb-0 md:pt-24">
        <div className="mb-6 px-4 md:px-10">
          <h1 className="text-[2rem] font-medium leading-none tracking-[-0.045em] text-main-text">Duplicates</h1>
        </div>
        <DuplicateList groups={dupRes.groups ?? []} folderMap={folderMap} />
      </div>
    </main>
  );
}
