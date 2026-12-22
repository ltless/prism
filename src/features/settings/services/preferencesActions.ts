"use server";

import { auth } from "@/auth";
import { safeAction } from "@/core/utils/action";
import { goFetch } from "@/lib/api";
import { successResponseSchema, userProfileSchema } from "@/lib/apiSchemas";

export interface UserPreferences {
  theme?: "dark" | "light";
}

export async function updatePreferencesAction(preferences: UserPreferences) {
  const session = await auth();
  const userId = session?.user?.id;
  if (!userId) return { success: false, error: "Unauthorized" };

  return safeAction("updatePreferencesAction", async () => {
    const profile = await goFetch("/api/v1/users/me", undefined, userProfileSchema);
    const current = profile.preferences ? JSON.parse(profile.preferences) as Record<string, unknown> : {};

    const next: Record<string, unknown> = { ...current };
    if (preferences.theme !== undefined) {
      next.theme = preferences.theme || "dark";
    }

    await goFetch("/api/v1/users/me", {
      method: "PUT",
      body: { preferences: JSON.stringify(next) },
    }, successResponseSchema);

    return {};
  });
}
