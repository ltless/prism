"use server";

import { revalidatePath } from "next/cache";
import { safeAction } from "@/core/utils/action";
import { goFetch } from "@/lib/api";
import {
  personRemoveResponseSchema,
  personSplitResponseSchema,
  successResponseSchema,
} from "@/lib/apiSchemas";

const MAX_PERSON_NAME_LENGTH = 80;

function revalidatePeople() {
  revalidatePath("/dashboard/people");
}

export async function renamePersonAction(id: string, name: string) {
  const trimmed = name.trim();
  if (trimmed.length > MAX_PERSON_NAME_LENGTH) {
    return { success: false as const, error: `Name must be ${MAX_PERSON_NAME_LENGTH} characters or fewer` };
  }
  return safeAction("renamePersonAction", async () => {
    await goFetch(`/api/v1/people/${encodeURIComponent(id)}`, {
      method: "PATCH",
      body: { name: trimmed },
    });
    revalidatePeople();
    return {};
  });
}

export async function mergePeopleAction(sourceId: string, targetId: string) {
  if (!sourceId || !targetId || sourceId === targetId) {
    return { success: false as const, error: "Choose a different person to merge into" };
  }
  return safeAction("mergePeopleAction", async () => {
    await goFetch("/api/v1/people/merge", {
      method: "POST",
      body: { source_id: sourceId, target_id: targetId },
    });
    revalidatePeople();
    return { targetId };
  });
}

export async function splitPersonMediaAction(personId: string, mediaId: string) {
  if (!personId || !mediaId) {
    return { success: false as const, error: "Choose a photo to split" };
  }
  return safeAction("splitPersonMediaAction", async () => {
    const res = await goFetch(
      `/api/v1/people/${encodeURIComponent(personId)}/split`,
      {
        method: "POST",
        body: { media_id: mediaId },
      },
      personSplitResponseSchema,
    );
    revalidatePeople();
    return { personId: res.personId, sourceDeleted: res.sourceDeleted };
  });
}

export async function removePersonMediaAction(personId: string, mediaId: string) {
  if (!personId || !mediaId) {
    return { success: false as const, error: "Choose a photo to remove" };
  }
  return safeAction("removePersonMediaAction", async () => {
    const res = await goFetch(
      `/api/v1/people/${encodeURIComponent(personId)}/remove`,
      {
        method: "POST",
        body: { media_id: mediaId },
      },
      personRemoveResponseSchema,
    );
    revalidatePeople();
    return { sourceDeleted: res.sourceDeleted };
  });
}

export async function reclusterPeopleAction() {
  return safeAction("reclusterPeopleAction", async () => {
    await goFetch(
      "/api/v1/people/recluster",
      { method: "POST" },
      successResponseSchema,
    );
    revalidatePeople();
    return {};
  });
}

export async function deletePersonAction(id: string) {
  return safeAction("deletePersonAction", async () => {
    await goFetch(`/api/v1/people/${encodeURIComponent(id)}`, {
      method: "DELETE",
    });
    revalidatePeople();
    return {};
  });
}
