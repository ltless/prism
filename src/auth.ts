import { cache } from "react";
import { cookies } from "next/headers";
import { goFetch } from "@/lib/api";
import { meResponseSchema } from "@/lib/apiSchemas";

export interface AuthSession {
  user: {
    id: string;
    name: string;
    role: string;
    image: string | null;
    coverImage: string | null;
    hasCompletedSetup: boolean;
  };
}

/**
 * The current session, or null. Memoized per request so the dashboard layout
 * and the page inside it do not each pay for their own /auth/me round trip.
 */
export const auth = cache(async (): Promise<AuthSession | null> => {
  const cookieStore = await cookies();
  if (!cookieStore.get("auth_token")?.value) return null;

  try {
    const data = await goFetch("/api/v1/auth/me", {}, meResponseSchema);
    return {
      user: {
        id: data.id,
        name: data.username,
        role: data.role,
        image: data.image ?? null,
        coverImage: data.cover_image ?? null,
        hasCompletedSetup: data.has_completed_setup ?? false,
      },
    };
  } catch {
    return null;
  }
});
