import { PeopleView } from "@/features/media/components/PeopleView";
import { PEOPLE_PAGE_SIZE, type PersonDetail, type PersonSummary } from "@/features/media/types";
import { goFetch } from "@/lib/api";
import { peopleListSchema, personDetailSchema } from "@/lib/apiSchemas";
import { mapMedia, type GoMedia } from "@/types/goApi";
import { getDashboardFolders } from "../folders";

type PageProps = {
  searchParams: Promise<{ person?: string }>;
};

export default async function PeoplePage({ searchParams }: PageProps) {
  const sp = await searchParams;
  const personId = typeof sp.person === "string" ? sp.person.trim() : "";
  const [list, folders] = await Promise.all([
    goFetch(`/api/v1/people?page=1&limit=${PEOPLE_PAGE_SIZE}`, undefined, peopleListSchema),
    getDashboardFolders(),
  ]);

  const people = list.items as PersonSummary[];
  const peopleTotal = list.total;
  const peopleHasMore = list.hasMore ?? people.length < list.total;
  let detail: PersonDetail | null = null;
  let personNotFound = false;

  if (personId) {
    try {
      const res = await goFetch(
        `/api/v1/people/${encodeURIComponent(personId)}?page=1&limit=${PEOPLE_PAGE_SIZE}`,
        undefined,
        personDetailSchema,
      );
      detail = {
        id: res.id,
        name: res.name,
        faceCount: res.faceCount,
        photoCount: res.photoCount,
        coverFaceId: res.coverFaceId ?? null,
        items: res.items.map((item) => mapMedia(item as unknown as GoMedia)),
        total: res.total,
        page: res.page ?? 1,
        limit: res.limit ?? PEOPLE_PAGE_SIZE,
        hasMore: res.hasMore ?? false,
      };
    } catch {
      // Missing, merged, or locked-vault person all land on the friendly
      // not-found state instead of a server error page.
      personNotFound = true;
    }
  }

  return (
    <PeopleView
      key={personId || "list"}
      people={people}
      peopleTotal={peopleTotal}
      peopleHasMore={peopleHasMore}
      detail={detail}
      personNotFound={personNotFound}
      folders={folders}
    />
  );
}
